// Copyright 1999 ImageMagick Studio LLC, a non-profit organization dedicated to making software imaging solutions freely
// available.
// Copyright 2026 The PictureMagic authors
//
// Licensed under the ImageMagick License (the "License"); you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	https://imagemagick.org/license/
//
// Unless required by applicable law or agreed to in writing, software distributed under the License is distributed on an
// "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied. See the License for the specific
// language governing permissions and limitations under the License.

// Changed: ported to Go from MagickCore/composite.c in ImageMagick 7.1.2-39.

// Package composite puts one image on another image. It has all methods of the option -compose of ImageMagick.
package composite

import (
	"errors"
	"slices"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/internal/rows"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// ErrMethod is the error for a method that the package does not have.
var ErrMethod = errors.New("the compose method is not available")

// Area tells which pixels of the canvas a method changes.
type Area uint8

// These are the values of [Area].
const (
	UsualArea  Area = iota // The rule of the method. Refer to [Method.ClipsToSource].
	SourceArea             // Only the pixels below the source.
	CanvasArea             // All pixels.
)

// Options has the settings of [Apply] and [Draw]. The zero value has the usual settings.
type Options struct {
	X, Y     int              // The position of the source on the canvas.
	Area     Area             // The pixels that change.
	Channels raster.Selection // The channels that change.
	Args     string           // The numbers for some methods, such as "30x70" for [Blend]. This is "compose:args" in ImageMagick.

	NoClamp  bool    // Permit samples outside of the usual range. This is "compose:clamp=off" in ImageMagick.
	Separate bool    // Calculate each channel without the alpha channel. This is "compose:sync=off" in ImageMagick.
	Fuzz     float64 // The distance between two colors that are the same for [ChangeMask], from 0 to [raster.Max].

	Space      raster.Colorspace // The color space for [Hue] and similar methods. SRGB is the same as HCL.
	Illuminant colors.Illuminant // The color of white in this color space.
	Luminance  float64           // The brightness of white for Jzazbz. The value 0 is the same as 10000.

	Virtual       transform.VirtualPixel  // The method for the positions outside of the images.
	Interpolation transform.Interpolation // The method for positions between the pixels.
	Filter        transform.FilterOptions // The settings of the filter for [Blur]. The function of the filter is always Gaussian.
}

// Apply puts an image on a canvas and returns the result.
//
// The samples of the source do not get the color space of the canvas. A gray canvas gets the samples of red.
//
// Parameters:
//   - canvas: the image below. It does not change.
//   - source: the image on top. It does not change.
//   - method: the calculation of the colors.
//   - o: the settings.
func Apply(canvas, source *raster.Image, method Method, o Options) (*raster.Image, error) {
	result, err := canvas.Direct(false, false)
	if err != nil {
		return nil, err
	}
	if result == canvas {
		result = canvas.Clone().SetMasks(canvas.ReadMask, canvas.WriteMask)
	}
	result.Type = canvas.Type
	return Draw(result, source, method, o)
}

// Draw is the same as [Apply], but it can write the result to the memory of the canvas. Do not use the canvas after the call.
func Draw(canvas, source *raster.Image, method Method, o Options) (*raster.Image, error) {
	if canvas.WriteMask == nil {
		return drawAny(canvas, source, method, o)
	}
	result, err := drawAny(canvas.Clone(), source, method, o)
	if err != nil {
		return nil, err
	}
	return result.Protect(canvas, o.Channels)
}

// drawAny does the work of [Draw] for a canvas without a write mask.
func drawAny(canvas, source *raster.Image, method Method, o Options) (*raster.Image, error) {
	kind := canvas.Type
	canvas, err := canvas.Direct(false, false)
	if err == nil && (method == CopyAlpha || method == ChangeMask) {
		canvas, err = canvas.Blended()
	}
	if err != nil {
		return nil, err
	}
	canvas.Type = kind
	// A position that is far away has the same effect as a position directly outside.
	o.X = min(max(o.X, -source.Width()), canvas.Width())
	o.Y = min(max(o.Y, -source.Height()), canvas.Height())
	if o.Space == raster.SRGB {
		o.Space = raster.HCL
	}
	inside := o.X >= 0 && o.Y >= 0 && source.Width() <= canvas.Width()-o.X && source.Height() <= canvas.Height()-o.Y
	switch {
	case method == Over || method == SrcOver:
		drawOver(canvas, source, &o)
		return canvas, nil
	case (method == Copy || method == Intensity) && inside:
		overwrite(canvas, source, method, &o)
		return canvas, nil
	case method == Blur || method == Displace || method == Distort:
		if source, err = warp(canvas, source, method, &o); err != nil {
			return nil, err
		}
	case method == SaliencyBlend || method == SeamlessBlend:
		if o.X >= canvas.Width() || o.Y >= canvas.Height() || o.X <= -source.Width() || o.Y <= -source.Height() {
			return canvas, nil
		}
		if source, err = relax(canvas, source, method, &o); err != nil {
			return nil, err
		}
		drawOver(canvas, source, &o)
		return canvas, nil
	}
	b, err := newBlend(canvas, source, method, &o)
	if err != nil {
		return nil, err
	}
	return canvas, draw(canvas, source, method, &b, &o)
}

// layout has the positions of the source and of its channels.
type layout struct {
	canvas, source *raster.Image
	x, y           int // The position of the source on the canvas.

	left, right int    // The columns of the canvas below the source.
	from        []int  // The position in a pixel of the source for each channel of the canvas. It is negative if there is none.
	selected    []bool // The channels of the canvas that change.
	colors      [4]int // The positions of red, green, blue and black in a pixel of the canvas, or a negative number.

	// The calculations of the brightness. Each image can have a different one.
	sourceIntensity, canvasIntensity func(red, green, blue float64) float64
}

// newLayout finds the positions.
//
// Parameters:
//   - canvas, source: the images.
//   - o: the settings with the position and the channels.
func newLayout(canvas, source *raster.Image, o *Options) *layout {
	l := &layout{canvas: canvas, source: source, x: o.X, y: o.Y}
	l.sourceIntensity = intensity(source, canvas.Space)
	l.canvasIntensity = intensity(canvas, canvas.Space)
	l.left, l.right = max(o.X, 0), min(o.X+source.Width(), canvas.Width())
	places := offsets(source)
	for _, c := range canvas.Channels() {
		l.from = append(l.from, places[c])
		l.selected = append(l.selected, canvas.Changes(o.Channels, c))
	}
	r, g, b := canvas.ColorOffsets()
	l.colors = [4]int{r, g, b, canvas.Offset(raster.Black)}
	return l
}

// intensity returns the function that calculates the brightness of a color. The brightness of a gray image without alpha is the sample
// itself.
//
// Parameters:
//   - m: the image that selects the calculation.
//   - space: the color space of the samples.
func intensity(m *raster.Image, space raster.Colorspace) func(red, green, blue float64) float64 {
	if len(space.Channels()) == 1 && !m.Has(raster.Alpha) {
		return func(red, _, _ float64) float64 { return red }
	}
	return colors.Intensity(m.Intensity, space)
}

// offsets returns the position of each channel in a pixel, or a negative number. Red, green and blue of a gray image have the same
// position.
func offsets(m *raster.Image) [raster.Index + 1]int {
	r, g, b := m.ColorOffsets()
	return [...]int{raster.Red: r, raster.Green: g, raster.Blue: b, raster.Black: m.Offset(raster.Black),
		raster.Alpha: m.Offset(raster.Alpha), raster.Index: -1}
}

// rows returns the rows of the canvas below the source.
func (l *layout) rows() (top, bottom int) {
	return max(l.y, 0), min(l.y+l.source.Height(), l.canvas.Height())
}

// row returns the pixels of the canvas below the source and the pixels of the source for one row.
//
// Parameters:
//   - y: the row of the canvas. It must be below the source.
func (l *layout) row(y int) (dst, src []float32) {
	n, size := len(l.canvas.Channels()), len(l.source.Channels())
	return l.canvas.Row(y)[l.left*n : max(l.right, l.left)*n], l.source.Row(y - l.y)[(l.left-l.x)*size:]
}

// values returns the color of a pixel of the source, with the channels that it has in the color space of the canvas.
//
// Parameters:
//   - src: the pixel.
func (l *layout) values(src []float32) (color transform.Values) {
	for i, place := range l.colors {
		if place >= 0 && l.from[place] >= 0 {
			color[i] = float64(src[l.from[place]])
		}
	}
	color[raster.Alpha] = raster.Max
	if alpha := l.source.Offset(raster.Alpha); alpha >= 0 {
		color[raster.Alpha] = float64(src[alpha])
	}
	return color
}

// store returns the function that changes a number to a sample.
//
// Parameters:
//   - free: permit samples outside of the usual range.
func store(free bool) func(v float64) float32 {
	if free {
		return func(v float64) float32 {
			if v != v {
				return 0
			}
			return float32(v)
		}
	}
	return clamp
}

// clamp returns the nearest sample in the usual range.
func clamp(v float64) float32 {
	switch {
	case v < 0:
		return 0
	case v >= raster.Max:
		return raster.Max
	}
	return float32(v)
}

// draw does a method with the general calculation.
//
// Parameters:
//   - canvas: the image that changes.
//   - source: the image on top.
//   - method, b: the method and its calculations.
//   - o: the settings.
func draw(canvas, source *raster.Image, method Method, b *blend, o *Options) error {
	l, sample := newLayout(canvas, source, o), store(o.NoClamp)
	around := o.Area == CanvasArea || o.Area == UsualArea && !method.ClipsToSource()
	if around {
		if _, err := transform.NewSampler(source, o.Virtual, transform.InterpolateInteger); err != nil {
			return err
		}
	}
	first, last := l.rows()
	from, to := first, last
	if around {
		from, to = 0, canvas.Height()
	}
	parallel.Rows(max(to-from, 0), func(row, end int) {
		var outside *transform.Sampler // Each goroutine must have its own sampler.
		if around {
			outside, _ = transform.NewSampler(source, o.Virtual, transform.InterpolateInteger)
		}
		p := pair{}
		for y := from + row; y < from+end; y++ {
			below := y >= first && y < last
			if around {
				left, right := canvas.Width(), canvas.Width()
				if below {
					left, right = l.left, max(l.right, l.left)
				}
				l.surround(b, outside, sample, y, 0, left)
				l.surround(b, outside, sample, y, right, canvas.Width())
			}
			if below {
				l.mix(b, &p, sample, y)
			}
		}
	})
	return nil
}

// mix calculates the pixels of a row where the canvas is below the source.
//
// Parameters:
//   - b: the calculations of the method.
//   - p: memory for the calculations.
//   - sample: the function from [store].
//   - y: the row of the canvas.
func (l *layout) mix(b *blend, p *pair, sample func(float64) float32, y int) {
	channels, n, size := l.canvas.Channels(), len(l.canvas.Channels()), len(l.source.Channels())
	sourceAlpha, alpha := l.source.Offset(raster.Alpha), l.canvas.Offset(raster.Alpha)
	for dst, src := l.row(y); len(dst) >= n; dst, src = dst[n:], src[size:] {
		p.sa, p.da, p.cover = 1, 1, 1
		if sourceAlpha >= 0 {
			p.sa = unit * float64(src[sourceAlpha])
		}
		if alpha >= 0 {
			p.da = unit * float64(dst[alpha])
		}
		if b.cover != nil {
			p.cover = b.cover(p.sa, p.da)
			p.gain = number.Reciprocal(p.cover)
		}
		if b.full {
			l.load(p, dst, src)
		}
		if b.prepare != nil {
			b.prepare(p)
		}
		for i, c := range channels {
			if !l.selected[i] {
				continue
			}
			if c == raster.Alpha {
				if b.alpha == nil {
					dst[i] = sample(raster.Max * p.cover)
				} else {
					dst[i] = sample(b.alpha(p))
				}
				continue
			}
			p.channel, p.sc, p.dc = c, 0, float64(dst[i])
			if l.from[i] >= 0 {
				p.sc = float64(src[l.from[i]])
			}
			p.sca, p.dca = unit*p.sa*p.sc, unit*p.da*p.dc
			dst[i] = sample(b.color(p))
		}
	}
}

// load sets the full colors and the brightness of two pixels.
//
// Parameters:
//   - p: the pair to change.
//   - dst, src: the pixels of the canvas and of the source.
func (l *layout) load(p *pair, dst, src []float32) {
	for i, place := range l.colors {
		if place < 0 {
			continue
		}
		p.canvas[i], p.source[i] = float64(dst[place]), 0
		if l.from[place] >= 0 {
			p.source[i] = float64(src[l.from[place]])
		}
	}
	p.si = l.sourceIntensity(p.source[0], p.source[1], p.source[2])
	p.di = l.canvasIntensity(p.canvas[0], p.canvas[1], p.canvas[2])
}

// surround calculates the pixels of a row that are not below the source. The selection of the channels has no effect here.
//
// Parameters:
//   - b: the calculations of the method.
//   - outside: gives the virtual pixels of the source.
//   - sample: the function from [store].
//   - y: the row of the canvas.
//   - from, to: the columns.
func (l *layout) surround(b *blend, outside *transform.Sampler, sample func(float64) float32, y, from, to int) {
	channels, n := l.canvas.Channels(), len(l.canvas.Channels())
	share := b.share
	if l.canvas.Space != raster.CMYK {
		share = 0 // ImageMagick reads the black channel as alpha here, and only CMYK has black. Thus the pixels are transparent.
	}
	for x := from; x < to; x++ {
		dst := l.canvas.Row(y)[x*n : (x+1)*n]
		var color transform.Values
		if b.around == surroundSource {
			color, _ = outside.At(float64(x-l.x), float64(y-l.y))
			color[raster.Alpha] *= share
		}
		for i, c := range channels {
			if c == raster.Alpha && !l.source.Has(raster.Alpha) {
				continue
			}
			v := color[c]
			if b.around == surroundUnchanged || b.around == surroundHidden && c != raster.Alpha {
				v = float64(dst[i])
			}
			dst[i] = sample(v)
		}
	}
}

// overwrite does the methods [Copy] and [Intensity] if the source is fully on the canvas. The rules are then different: the colors do
// not become darker with the alpha value, and [Intensity] changes only the alpha channel.
//
// Parameters:
//   - canvas: the image that changes.
//   - source, method, o: refer to [draw].
func overwrite(canvas, source *raster.Image, method Method, o *Options) {
	l := newLayout(canvas, source, o)
	alpha, n, size := canvas.Offset(raster.Alpha), len(canvas.Channels()), len(source.Channels())
	top, bottom := l.rows()
	sample := store(o.NoClamp)
	if method == Intensity && alpha < 0 {
		return
	}
	parallel.Rows(bottom-top, func(row, end int) {
		p := pair{}
		for y := top + row; y < top+end; y++ {
			pixel := (y-l.y)*source.Width() - 1 // The number of the pixel in the source. The source is fully on the canvas.
			for dst, src := l.row(y); len(dst) >= n; dst, src = dst[n:], src[size:] {
				if pixel++; !source.Readable(pixel) {
					continue
				}
				if method == Intensity {
					l.load(&p, dst, src)
					dst[alpha] = sample(p.si)
					continue
				}
				for i, place := range l.from {
					switch {
					case !l.selected[i]:
					case place >= 0:
						dst[i] = src[place]
					case i == alpha:
						dst[i] = raster.Max
					default:
						dst[i] = 0
					}
				}
			}
		}
	})
}

// fastOver returns the function for [Over] that calculates full rows, or nil if the images need the general calculation.
//
// Parameters:
//   - o: the settings.
func (l *layout) fastOver(o *Options) func(canvas, top []float32) {
	colors := func(m *raster.Image) bool { return len(m.Space.Channels()) == 3 }
	if o.NoClamp || slices.Contains(l.selected, false) || !colors(l.canvas) || !colors(l.source) || len(l.source.Channels()) != 4 || l.source.Offset(raster.Alpha) != 3 {
		return nil
	}
	switch n := len(l.canvas.Channels()); {
	case n == 4 && l.canvas.Offset(raster.Alpha) == 3 && slices.Equal(l.from, []int{0, 1, 2, 3}):
		return rows.Over.Best
	case n == 3 && slices.Equal(l.from, []int{0, 1, 2}):
		return rows.OverSolid.Best
	}
	return nil
}

// drawOver does the method [Over]. This is the most frequent method, thus it has a separate loop.
//
// Parameters:
//   - canvas: the image that changes.
//   - source, o: refer to [draw].
func drawOver(canvas, source *raster.Image, o *Options) {
	l, sample := newLayout(canvas, source, o), store(o.NoClamp)
	alpha, n, size := canvas.Offset(raster.Alpha), len(canvas.Channels()), len(source.Channels())
	sourceAlpha := source.Offset(raster.Alpha)
	top, bottom := l.rows()
	fast := l.fastOver(o)
	parallel.Rows(max(bottom-top, 0), func(row, end int) {
		for y := top + row; y < top+end; y++ {
			if fast != nil {
				dst, src := l.row(y)
				fast(dst, src[:len(dst)/n*size])
				continue
			}
			for dst, src := l.row(y); len(dst) >= n; dst, src = dst[n:], src[size:] {
				sa, da := 1.0, 1.0
				if sourceAlpha >= 0 {
					sa = float64(unit * float64(src[sourceAlpha])) // The conversions prevent fused operations.
				}
				if alpha >= 0 {
					da = float64(unit * float64(dst[alpha]))
				}
				cover := sa + da - float64(sa*da)
				gain := raster.Max * number.Reciprocal(cover)
				front, back, visible := unit*sa, unit*da, 1-sa
				for i, place := range l.from {
					switch {
					case !l.selected[i]:
					case i == alpha:
						dst[i] = sample(raster.Max * cover)
					case place >= 0:
						dst[i] = sample(gain * (float64(front*float64(src[place])) + float64(back*float64(dst[i])*visible)))
					default:
						dst[i] = sample(gain * (back * float64(dst[i]) * visible))
					}
				}
			}
		}
	})
}

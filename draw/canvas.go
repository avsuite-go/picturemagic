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

// Changed: ported to Go from MagickCore/draw-private.h, composite-private.h, cache.c and draw.c in ImageMagick 7.1.2-39.

package draw

import (
	"math"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/gradient"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
)

// tint is a color with its alpha value. The index is a [raster.Channel], from [raster.Red] to [raster.Alpha].
type tint [raster.Alpha + 1]float64

// newTint returns the tint for a color.
func newTint(c raster.Color) tint {
	return tint{
		raster.Red: float64(c.Red), raster.Green: float64(c.Green), raster.Blue: float64(c.Blue), raster.Black: float64(c.Black),
		raster.Alpha: float64(c.Alpha),
	}
}

// color returns the same color with less precision.
func (t *tint) color() raster.Color {
	return raster.Color{
		Red: float32(t[raster.Red]), Green: float32(t[raster.Green]), Blue: float32(t[raster.Blue]), Black: float32(t[raster.Black]),
		Alpha: float32(t[raster.Alpha]),
	}
}

// isGray tells if red, green and blue are equal.
func (t *tint) isGray() bool {
	return math.Abs(t[raster.Red]-t[raster.Green]) < epsilon && math.Abs(t[raster.Green]-t[raster.Blue]) < epsilon
}

// layout has the positions of the channels in a pixel, or a negative number for a channel that is not there.
type layout [raster.Alpha + 1]int

// newLayout returns the layout of an image.
func newLayout(m *raster.Image) layout {
	r, g, b := m.ColorOffsets()
	return layout{raster.Red: r, raster.Green: g, raster.Blue: b, raster.Black: m.Offset(raster.Black), raster.Alpha: m.Offset(raster.Alpha)}
}

// read returns the color of a pixel. A pixel without alpha is opaque.
func (l *layout) read(p []float32) tint {
	t := tint{raster.Alpha: raster.Max}
	for c, i := range l {
		if i >= 0 {
			t[c] = float64(p[i])
		}
	}
	return t
}

// write replaces the color of a pixel.
func (l *layout) write(p []float32, t *tint) {
	for c, i := range l { // As in the C program, a gray image gets the blue component.
		if i >= 0 {
			p[i] = sample(t[c])
		}
	}
}

// sample changes a number to a sample.
func sample(v float64) float32 {
	if v != v {
		return 0
	}
	return float32(v)
}

// ink gives the colors for an area or a line.
type ink struct {
	color   tint
	pattern *raster.Image // A tile that replaces the color, or nil.
	layout  layout        // The layout of the pattern.
	alpha   float64       // The alpha value for all colors of the pattern.
}

// newInk makes an [ink].
func newInk(color raster.Color, pattern *raster.Image) ink {
	i := ink{color: newTint(color), alpha: raster.Max}
	i.setPattern(pattern)
	return i
}

// setPattern replaces the pattern.
func (i *ink) setPattern(m *raster.Image) {
	if i.pattern = m; m != nil {
		i.layout = newLayout(m)
	}
}

// isClear tells if the ink has no visible color.
func (i *ink) isClear() bool { return i.pattern == nil && i.color[raster.Alpha] == 0 }

// at returns the color for a pixel.
//
// Parameters:
//   - x, y: the position in the area. The tiles start at (0,0).
func (i *ink) at(x, y int) tint {
	if i.pattern == nil {
		return i.color
	}
	w, h := i.pattern.Width(), i.pattern.Height()
	x, y = (x%w+w)%w, (y%h+h)%h
	n := len(i.pattern.Channels())
	t := i.layout.read(i.pattern.Row(y)[x*n:])
	if i.alpha >= epsilon {
		t[raster.Alpha] *= unit * i.alpha
	}
	return t
}

// definition is a pattern or a gradient in the text of the commands.
type definition struct {
	commands      string
	width, height int
	gradient      string // The type of a gradient, or empty for a pattern.
}

// canvas is the image that the commands change.
type canvas struct {
	*raster.Image
	layout layout
	n      int // The number of samples of a pixel.

	// The masks have one number for each pixel. They have an effect only if masked is true.
	clip, mask []float32
	masked     bool

	definitions map[string]definition
}

// newCanvas makes a canvas with a copy of an image.
//
// Parameters:
//   - m: the image. It does not change.
func newCanvas(m *raster.Image) (*canvas, error) {
	c := &canvas{definitions: map[string]definition{}}
	return c, c.load(m, true)
}

// load gives the canvas a copy of an image and its write mask.
//
// Parameters:
//   - m: the image. It does not change.
//   - alpha: the canvas must have an alpha channel.
func (c *canvas) load(m *raster.Image, alpha bool) (err error) {
	direct := m
	if alpha && !m.Has(raster.Alpha) {
		direct, err = m.Blended()
	} else {
		direct, err = m.Direct(false, false)
	}
	if err != nil {
		return err
	}
	if direct == m {
		direct = m.Clone().SetMasks(m.ReadMask, m.WriteMask)
	}
	c.set(direct)
	c.clip, c.masked = m.WriteMask, m.WriteMask != nil
	return nil
}

// newLayer makes an empty canvas with an alpha channel.
//
// Parameters:
//   - width, height: the size in pixels.
func newLayer(width, height int) (*canvas, error) {
	m, err := raster.New(width, height, raster.SRGB, raster.Alpha)
	if err != nil {
		return nil, err
	}
	c := &canvas{definitions: map[string]definition{}}
	c.set(m)
	return c, nil
}

// set replaces the image of the canvas.
func (c *canvas) set(m *raster.Image) { c.Image, c.layout, c.n = m, newLayout(m), len(m.Channels()) }

// colored gives a gray canvas three color channels.
func (c *canvas) colored() error {
	if !c.Space.IsGray() {
		return nil
	}
	m, err := colors.Relabel(c.Image, raster.SRGB, c.Channels()[1:]...)
	if err == nil {
		c.set(m.SetMasks(c.ReadMask, c.WriteMask))
	}
	return err
}

// isGray tells if the canvas has only one channel for colors.
func (c *canvas) isGray() bool { return c.layout[raster.Green] == c.layout[raster.Red] }

// faint is a limit for the alpha value. Below it, the C program makes the colors of a pixel darker, although the new color is transparent.
const faint = 1e-6

// over puts a color on a pixel.
//
// Parameters:
//   - p: the samples of the pixel.
//   - t: the color.
//   - alpha: the alpha value that replaces the one of the color.
func (c *canvas) over(p []float32, t *tint, alpha float64) {
	source, below := unit*alpha, float64(raster.Max)
	a := c.layout[raster.Alpha]
	if a >= 0 {
		below = float64(p[a])
	}
	if below > faint && below <= raster.Max { // These two conditions give the same results as [gradient.Over] in less time.
		if source == 0 {
			return
		}
		if source == 1 {
			if !c.isGray() {
				p[c.layout[raster.Green]], p[c.layout[raster.Blue]] = sample(t[raster.Green]), sample(t[raster.Blue])
			}
			p[c.layout[raster.Red]] = sample(t[raster.Red])
			if black := c.layout[raster.Black]; black >= 0 {
				p[black] = sample(t[raster.Black])
			}
			if a >= 0 {
				p[a] = raster.Max
			}
			return
		}
	}
	gradient.Over(p, c.Channels(), (*gradient.Color)(t), alpha, below)
}

// setClip selects the pixels that do not change.
//
// Parameters:
//   - clip: one number for each pixel, or nil to remove all masks. The value [raster.Max] prevents a change.
func (c *canvas) setClip(clip []float32) {
	c.clip, c.masked = clip, clip != nil
	if clip == nil {
		c.mask = nil
		c.Image = c.Image.SetMasks(c.ReadMask, nil) // In the C program, this is the same mask.
	}
}

// setMask selects the pixels where the old and the new colors become a mixture. In the C program, a call without a mask also stops the
// effect of the clip, and this function does the same.
//
// Parameters:
//   - mask: one number for each pixel, or nil to remove the mask.
func (c *canvas) setMask(mask []float32) { c.mask, c.masked = mask, mask != nil }

// change calls a function that changes a part of a row, and then applies the masks.
//
// Parameters:
//   - y: the row.
//   - from, to: the first column, and the column after the last one.
//   - f: the function. It gets the samples.
func (c *canvas) change(y, from, to int, f func(row []float32)) {
	row := c.Row(y)[from*c.n : to*c.n]
	if !c.masked {
		f(row)
		return
	}
	fresh := append(make([]float32, 0, len(row)), row...)
	f(fresh)
	first, a := y*c.Width()+from, c.layout[raster.Alpha]
	if c.clip != nil {
		for i := range to - from {
			mask := float64(c.clip[first+i])
			if math.Abs(mask) < epsilon {
				continue
			}
			p, q := row[i*c.n:][:c.n], fresh[i*c.n:][:c.n]
			opacity, below := float64(raster.Max), 1.0
			if a >= 0 {
				opacity, below = float64(p[a]), unit*float64(q[a])
			}
			source := unit * (unit * mask * opacity)
			for j := range q {
				if j != a {
					q[j] = sample(float64(source*float64(p[j])) + float64(below*float64(q[j])*(1-source)))
				}
			}
			if a >= 0 {
				q[a] = p[a]
			}
		}
	}
	if c.mask != nil {
		for i := range to - from {
			mask := float64(c.mask[first+i])
			p, q := row[i*c.n:][:c.n], fresh[i*c.n:][:c.n]
			if math.Abs(mask) < epsilon { // The opaque area of the mask prevents a change.
				copy(q, p)
				continue
			}
			source, below := unit*mask, unit*float64(p[a])
			inverse := number.Reciprocal(source + below - float64(unit*unit*mask*float64(p[a])))
			for j := range q {
				q[j] = sample(inverse * (float64(source*float64(q[j])) + float64(below*float64(p[j])*(1-source))))
			}
		}
	}
	copy(row, fresh)
}

// toMask returns the inverse of the alpha channel, with one number for each pixel.
func (c *canvas) toMask() []float32 {
	mask := make([]float32, c.Width()*c.Height())
	for i := range mask {
		mask[i] = raster.Max - c.Pix[i*c.n+c.layout[raster.Alpha]]
	}
	return mask
}

// brush has the values for one shape.
type brush struct {
	fill, stroke ink
	width        float64 // The width of the line around the shape in pixels.
	rule         Rule
	jagged       bool
}

// paint puts a shape on the canvas.
//
// Parameters:
//   - s: the shape.
//   - b: the colors.
func (c *canvas) paint(s *shape, b *brush) {
	if len(s.parts) == 0 || s.parts[0].points <= 1 {
		return
	}
	edges := s.edges()
	if len(edges) == 0 {
		return
	}
	half := b.width / 2
	left, right, top, bottom := math.Inf(1), math.Inf(-1), math.Inf(1), math.Inf(-1)
	for i := range edges {
		e := &edges[i]
		left, right, top, bottom = min(left, e.left), max(right, e.right), min(top, e.top()), max(bottom, e.bottom())
	}
	left, right, top, bottom = left-half-1, right+half+1, top-half-1, bottom+half+1
	if !(left < float64(c.Width()) && top < float64(c.Height()) && right > 0 && bottom > 0) {
		return
	}
	limit := func(v float64, size int) float64 { return max(0, min(v, float64(size-1))) }
	x1, x2 := ceil(limit(left, c.Width())-0.5), floor(limit(right, c.Width())+0.5)
	y1, y2 := ceil(limit(top, c.Height())-0.5), floor(limit(bottom, c.Height())+0.5)
	x2, y2 = min(x2, c.Width()-1), min(y2, c.Height()-1)

	// A transparent color only changes the color of transparent pixels.
	fills, strokes := s.filled > 0, !b.stroke.isClear()
	work := func(from, to int) {
		size := x2 - x1 + 1
		scan := scanner{edges: edges, half: half, rule: b.rule, fill: fills, line: strokes, left: x1, right: x2}
		scan.inside, scan.stroke, scan.winding = make([]float64, size), make([]float64, size), make([]int32, size)
		for y := from; y < to; y++ {
			scan.row(y1 + y)
			if b.jagged {
				harden(scan.inside)
				harden(scan.stroke)
			}
			c.change(y1+y, x1, x2+1, func(row []float32) {
				for x := range size {
					p := row[x*c.n : (x+1)*c.n]
					c.lay(p, &b.fill, x, y, scan.inside[x])
					c.lay(p, &b.stroke, x, y, scan.stroke[x])
				}
			})
		}
	}
	rows := y2 - y1 + 1
	if rows*(x2-x1+1) < 1<<14 { // The start of goroutines takes more time than a small shape.
		work(0, rows)
		return
	}
	parallel.Rows(rows, work)
}

// lay puts the color of an ink on a pixel.
//
// Parameters:
//   - p: the samples of the pixel.
//   - i: the ink.
//   - x, y: the position in the ink.
//   - part: the part of the pixel that gets the color, from 0 to 1.
func (c *canvas) lay(p []float32, i *ink, x, y int, part float64) {
	if part == 0 && p[c.layout[raster.Alpha]] > faint && p[c.layout[raster.Alpha]] <= raster.Max {
		return
	}
	if i.pattern == nil {
		c.over(p, &i.color, part*i.color[raster.Alpha])
		return
	}
	t := i.at(x, y)
	c.over(p, &t, part*t[raster.Alpha])
}

// harden removes the values between 0 and 1.
func harden(values []float64) {
	for i, v := range values {
		if v >= 1.0/3.0 {
			values[i] = 1
		} else {
			values[i] = 0
		}
	}
}

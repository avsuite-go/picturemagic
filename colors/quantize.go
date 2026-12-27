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

// Changed: ported to Go from MagickCore/quantize.c in ImageMagick 7.1.2-39.

package colors

import (
	"math/bits"

	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
)

// MaxColors is the largest number of colors in a palette.
const MaxColors = 65536

// Dither is a method that gives the difference between a pixel and its palette color to the pixels near it.
type Dither uint8

// These are the values of [Dither].
const (
	Riemersma      Dither = iota // Goes through the image along a Hilbert curve.
	FloydSteinberg               // Goes through the rows.
	NoDither
)

// ReduceOptions has the settings of the functions that decrease the number of colors. The zero value makes a palette with the
// largest number of colors, and uses [Riemersma].
type ReduceOptions struct {
	Colors    int                // The largest number of colors. The value 0 selects [MaxColors].
	TreeDepth int                // The number of levels in the color tree, from 2 to 8. The value 0 selects a good number.
	Dither    Dither             // The method for the differences.
	Diffusion float64            // The part of the difference that the pixels get, from 0 to 1. The value 0 selects 1.
	Space     *raster.Colorspace // The color space for the calculations and the result. The value nil keeps the space.
	Convert   Options            // The settings for changes of the color space.
}

// limit returns the largest number of colors.
func (o *ReduceOptions) limit() int {
	if o.Colors <= 0 {
		return MaxColors
	}
	return min(o.Colors, MaxColors)
}

// Reduce returns the image with a palette. The result has the channel [raster.Index].
//
// Parameters:
//   - m: the image. It does not change.
//   - o: the settings.
func Reduce(m *raster.Image, o ReduceOptions) (*raster.Image, error) {
	kind := m.GrayType()
	if kind.IsGray() {
		gray := *m // The type of the parameter must not change.
		if m = &gray; m.Type != raster.Grayscale && m.Space != raster.GRAY {
			converted, err := Convert(m, raster.GRAY, o.Convert)
			if err != nil {
				return nil, err
			}
			m = converted
		}
		if m.Type = raster.Grayscale; kind == raster.Bilevel {
			m.Type = raster.Bilevel
		}
	}
	depth := o.TreeDepth
	if depth == 0 {
		depth = treeDepth(&o)
		if m.Has(raster.Alpha) && depth > 5 {
			depth--
		}
		if kind.IsGray() {
			depth = maxDepth
		}
	}
	t := newTree(&o, depth, o.limit(), m.Has(raster.Alpha))
	m, err := t.classify(m)
	if err != nil {
		return nil, err
	}
	t.reduce()
	return t.assign(m)
}

// ReduceAll returns the images with one palette for all of them.
//
// Parameters:
//   - images: the images. They do not change.
//   - o: the settings.
func ReduceAll(images []*raster.Image, o ReduceOptions) ([]*raster.Image, error) {
	if len(images) == 1 {
		m, err := Reduce(images[0], o)
		return []*raster.Image{m}, err
	}
	depth := o.TreeDepth
	if depth == 0 {
		depth = treeDepth(&o)
	}
	alpha := false
	for _, m := range images {
		alpha = alpha || m.Has(raster.Alpha)
	}
	t := newTree(&o, depth, o.limit(), alpha)
	results := make([]*raster.Image, len(images))
	var err error
	for i, m := range images {
		if results[i], err = t.classify(m); err != nil {
			return nil, err
		}
	}
	t.reduce()
	return t.assignAll(results)
}

// Remap returns the images with the colors of a different image.
//
// Parameters:
//   - images: the images. They do not change.
//   - colors: the image with the colors.
//   - o: the settings. The function uses only the dither method, the diffusion and the settings for color spaces.
func Remap(images []*raster.Image, colors *raster.Image, o ReduceOptions) ([]*raster.Image, error) {
	o.Space, o.Colors = &colors.Space, 0
	t := newTree(&o, maxDepth, MaxColors, colors.Has(raster.Alpha))
	if _, err := t.classify(colors); err != nil {
		return nil, err
	}
	o.Colors = t.colors
	t.reduce()
	return t.assignAll(images)
}

// treeDepth returns the usual number of levels for a color tree.
func treeDepth(o *ReduceOptions) int {
	depth := 1 + (bits.Len(uint(o.limit()))+1)/2
	if o.Dither != NoDither && depth > 2 {
		depth--
	}
	return depth
}

// shade is a color for the calculations of the palette. With an alpha channel, the colors are multiplied with alpha.
type shade struct{ red, green, blue, alpha float64 }

// add adds a color.
//
// Parameters:
//   - factor: the factor for the other color.
//   - other: the other color.
func (s *shade) add(factor float64, other *shade) {
	s.red += float64(factor * other.red)
	s.green += float64(factor * other.green)
	s.blue += float64(factor * other.blue)
	s.alpha += float64(factor * other.alpha)
}

// limited returns the color with all components in the usual range. It rounds them in the same way as samples.
func (s *shade) limited() shade {
	return shade{limited(s.red), limited(s.green), limited(s.blue), limited(s.alpha)}
}

// limited limits a number to the usual range, and rounds it in the same way as a sample.
func limited(v float64) float64 {
	switch {
	case v < 0:
		return 0
	case v >= raster.Max:
		return raster.Max
	default:
		return float64(float32(v))
	}
}

// integers returns the components as integers with 8 bits.
func (s *shade) integers() (red, green, blue, alpha uint8) {
	convert := func(v float64) uint8 { return raster.To8(float32(limited(v))) }
	return convert(s.red), convert(s.green), convert(s.blue), convert(s.alpha)
}

// pixels reads the colors of an image.
type pixels struct {
	red, green, blue, black, alpha int // The positions in a pixel, or a negative number.
	size                           int // The number of channels.
	associate                      bool
}

// newPixels returns a reader.
//
// Parameters:
//   - m: the image.
//   - associate: tells to use the alpha channel.
func newPixels(m *raster.Image, associate bool) pixels {
	r, g, b := m.ColorOffsets()
	return pixels{r, g, b, m.Offset(raster.Black), m.Offset(raster.Alpha), len(m.Channels()), associate}
}

// at returns the color of the first pixel in a row.
func (x *pixels) at(row []float32) shade {
	s := shade{float64(row[x.red]), float64(row[x.green]), float64(row[x.blue]), raster.Max}
	if x.alpha >= 0 {
		s.alpha = float64(row[x.alpha])
	}
	return x.weighted(s)
}

// weighted multiplies the components with alpha, if the calculation uses alpha.
func (x *pixels) weighted(s shade) shade {
	if x.associate && s.alpha != raster.Max {
		f := scale * s.alpha
		s.red, s.green, s.blue = f*s.red, f*s.green, f*s.blue
	}
	return s
}

// run returns the number of equal pixels at the start of a row. All pixels without opacity are equal.
func (x *pixels) run(row []float32) int {
	first, n := row[:x.size], 1
	for rest := row[x.size:]; len(rest) >= x.size && x.equal(first, rest[:x.size]); rest = rest[x.size:] {
		n++
	}
	return n
}

// equal compares two pixels.
func (x *pixels) equal(p, q []float32) bool {
	same := func(i int) bool { return p[i] == q[i] || isZero(float64(p[i])-float64(q[i])) }
	if x.alpha >= 0 {
		if !same(x.alpha) {
			return false
		}
		if isZero(float64(p[x.alpha])) {
			return true
		}
	}
	return same(x.red) && same(x.green) && same(x.blue) && (x.black < 0 || same(x.black))
}

// assignAll gives a palette to all images.
func (t *tree) assignAll(images []*raster.Image) ([]*raster.Image, error) {
	results := make([]*raster.Image, len(images))
	for i, m := range images {
		var err error
		if results[i], err = t.assign(m); err != nil {
			return nil, err
		}
	}
	return results, nil
}

// assign gives the palette of the tree to an image.
func (t *tree) assign(m *raster.Image) (*raster.Image, error) {
	before := m.Space
	if t.options.Space != nil && before != *t.options.Space {
		converted, err := Convert(m, *t.options.Space, t.options.Convert)
		if err != nil {
			return nil, err
		}
		m = converted
	}
	result, err := m.NewSpace(m.Space, raster.Index)
	if err != nil {
		return nil, err
	}
	palette := t.palette()
	t.dither(result, m)
	if t.options.Colors == 2 && t.options.Space != nil && t.options.Space.IsGray() {
		blackAndWhite(palette, m.Space)
	}
	result.Palette = palette
	applyPalette(result)
	if t.options.Space != nil && !before.IsSRGBCompatible() && before != m.Space {
		return Convert(result, before, t.options.Convert)
	}
	return result, nil
}

// blackAndWhite makes one color of a palette black and the other color white.
//
// Parameters:
//   - palette: the palette with one or two colors.
//   - space: the color space of the palette.
func blackAndWhite(palette []raster.Color, space raster.Colorspace) {
	light := func(c raster.Color) float64 {
		v := raster.Luma(c.Red, c.Green, c.Blue)
		if isScreen(space) {
			return v
		}
		return Encode(v)
	}
	first := float32(raster.Max)
	switch {
	case len(palette) == 1 && light(palette[0]) < raster.Max/2.0, len(palette) > 1 && light(palette[0]) <= light(palette[1]):
		first = 0
	}
	for i, v := range []float32{first, raster.Max - first}[:min(len(palette), 2)] {
		palette[i].Red, palette[i].Green, palette[i].Blue = v, v, v
	}
}

// applyPalette sets all channels from the palette and the channel [raster.Index].
func applyPalette(m *raster.Image) {
	x, index := newPixels(m, false), m.Offset(raster.Index)
	parallel.Rows(m.Height(), func(y, end int) {
		for ; y < end; y++ {
			for row := m.Row(y); len(row) >= x.size; row = row[x.size:] {
				c := &m.Palette[int(row[index])]
				row[x.red], row[x.green], row[x.blue] = c.Red, c.Green, c.Blue
				if x.black >= 0 {
					row[x.black] = c.Black
				}
				if x.alpha >= 0 {
					row[x.alpha] = c.Alpha
				}
			}
		}
	})
}

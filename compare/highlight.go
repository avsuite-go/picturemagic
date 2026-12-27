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

// Changed: ported to Go from CompareImages in MagickCore/compare.c and from MagickCore/pixel.c in ImageMagick 7.1.2-39.

package compare

import (
	"github.com/avsuite-go/picturemagic/composite"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// The usual colors for [Style].
var (
	Red   = raster.Color{Red: 0xf1 * 257, Blue: 0x1e * 257, Alpha: 0xcc * 257}
	White = raster.Color{Red: raster.Max, Green: raster.Max, Blue: raster.Max, Alpha: 0xcc * 257}
	Gray  = raster.Color{Red: 0x88 * 257, Green: 0x88 * 257, Blue: 0x88 * 257, Alpha: 0xcc * 257}
)

// Style tells how [Highlight] shows the differences.
type Style struct {
	Different raster.Color      // The color of the pixels that are different.
	Equal     raster.Color      // The color of the pixels that are equal.
	Hidden    raster.Color      // The color of the pixels that a read mask does not accept.
	Method    composite.Method  // The method to put the colors on the image.
	Compose   composite.Options // The settings of the method.
}

// Highlight shows the pixels that are different. The result is the first image with one of two colors on each pixel.
//
// Parameters:
//   - first, second: the images. They do not change.
//   - s: the colors.
//   - o: the settings of the comparison.
func Highlight(first, second Side, s Style, o Options) (*raster.Image, error) {
	p, err := newPair(first, second, o)
	if err != nil {
		return nil, err
	}
	m := first.SetMasks(nil, first.WriteMask)
	canvas, err := transform.NewCanvas(m, p.width, p.height, m.Background)
	if err != nil {
		return nil, err
	}
	s.Compose.X, s.Compose.Y, s.Compose.Area = 0, 0, composite.SourceArea
	if canvas, err = composite.Draw(canvas, m, s.Method, s.Compose); err != nil {
		return nil, err
	}
	canvas.Page = raster.Page{}
	if canvas, err = opaque(canvas); err != nil {
		return nil, err
	}
	var more []raster.Channel
	if m.Has(raster.Alpha) || s.Different.Alpha != raster.Max || s.Equal.Alpha != raster.Max || s.Hidden.Alpha != raster.Max {
		more = append(more, raster.Alpha)
	}
	colors, err := raster.New(p.width, p.height, m.Space, more...)
	if err != nil {
		return nil, err
	}
	p.paint(colors, s)
	return composite.Draw(canvas, colors, s.Method, s.Compose)
}

// opaque adds an alpha channel. All pixels of the result are opaque.
func opaque(m *raster.Image) (*raster.Image, error) {
	m, err := m.Direct(true, false)
	if err != nil {
		return nil, err
	}
	m.Map(raster.Select(raster.Alpha), func(float32) float32 { return raster.Max })
	return m, nil
}

// paint gives each pixel the color for different pixels, for equal pixels or for hidden pixels.
//
// Parameters:
//   - m: the image to paint.
//   - s: the colors.
func (p *pair) paint(m *raster.Image, s Style) {
	different, equal, hidden := pixelOf(m, s.Different), pixelOf(m, s.Equal), pixelOf(m, s.Hidden)
	n, channels := len(p.channels), len(different)
	parallel.Rows(p.height, func(y, end int) {
		var r row
		for ; y < end; y++ {
			p.read(&r, 0, y, p.width)
			target := m.Row(y)
			for x := range p.width {
				color := equal
				if !p.accepts(x, y) {
					color = hidden
				} else if p.differs(r.a[x*n:(x+1)*n], r.b[x*n:(x+1)*n]) {
					color = different
				}
				copy(target[x*channels:], color)
			}
		}
	})
}

// differs tells if two pixels are different.
//
// Parameters:
//   - a, b: the samples of the pixels.
func (p *pair) differs(a, b []float64) bool {
	for c := range a {
		if d := a[c] - b[c]; !(float64(d*d) <= p.limit) {
			return true
		}
	}
	return false
}

// pixelOf returns the samples of a color for an image, without a conversion. As in ImageMagick, a gray image gets the sample of blue.
//
// Parameters:
//   - m: the image.
//   - color: the color.
func pixelOf(m *raster.Image, color raster.Color) []float32 {
	samples := make([]float32, len(m.Channels()))
	r, g, b := m.ColorOffsets()
	samples[r] = color.Red
	samples[g] = color.Green
	samples[b] = color.Blue
	for channel, v := range map[raster.Channel]float32{raster.Black: color.Black, raster.Alpha: color.Alpha} {
		if m.Has(channel) {
			samples[m.Offset(channel)] = v
		}
	}
	return samples
}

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

// Changed: ported to Go from FloodfillPaintImage in MagickCore/paint.c, and DrawPrimitive in MagickCore/draw.c in ImageMagick 7.1.2-39.

package draw

import (
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
)

// FloodOptions has the settings for [Floodfill].
type FloodOptions struct {
	Color    raster.Color  // The new color.
	Pattern  *raster.Image // A tile that replaces the color, or nil.
	Opaque   bool          // The color has no alpha value. If the image has no alpha channel, the result also has none.
	Border   bool          // The target is the color of the border of the area, and not the color of the area.
	Fuzz     float64       // The distance between two colors that are the same, from 0 to [raster.Max].
	Channels raster.Selection
}

// Floodfill gives a new color to the adjacent pixels that have almost the same color. The result has three color channels, or four for
// CMYK. If the position is outside of the image, the result is the image itself.
//
// Parameters:
//   - m: the image. It does not change.
//   - x, y: the start position.
//   - target: the color of the area, in the color space of the image. If the first pixel has a different color, no pixel changes.
//   - o: the settings.
func Floodfill(m *raster.Image, x, y int, target raster.Color, o FloodOptions) (*raster.Image, error) {
	if x < 0 || x >= m.Width() || y < 0 || y >= m.Height() {
		return m, nil
	}
	c := &canvas{}
	if err := c.load(m, !o.Opaque); err != nil {
		return nil, err
	}
	fill := newInk(o.Color, o.Pattern)
	if err := c.flood(x, y, target, 0, &fill, o); err != nil {
		return nil, err
	}
	return c.Image, nil
}

// flood does the work of [Floodfill].
//
// Parameters:
//   - x, y, target, o: refer to [Floodfill].
//   - targetFuzz: refer to [raster.NewMatcher].
//   - fill: the new color. It replaces the color in o.
func (c *canvas) flood(x, y int, target raster.Color, targetFuzz float64, fill *ink, o FloodOptions) error {
	if x < 0 || x >= c.Width() || y < 0 || y >= c.Height() {
		return nil
	}
	if err := c.colored(); err != nil {
		return err
	}
	matcher := raster.NewMatcher(c.Image, target, o.Fuzz, targetFuzz)
	area := c.area(x, y, func(p []float32) bool { return matcher.Match(p) != o.Border })
	channels := c.Offsets(o.Channels)
	c.recolor(func(i int, _ []float32) bool { return area[i] }, fill, channels)
	return nil
}

// recolor gives a new color to some pixels.
//
// Parameters:
//   - selected: tells if a pixel gets the color. Its parameters are the number of the pixel and the samples.
//   - fill: the color.
//   - channels: the positions of the samples that change.
func (c *canvas) recolor(selected func(i int, p []float32) bool, fill *ink, channels []int) {
	parallel.Rows(c.Height(), func(y, end int) {
		color := make([]float32, c.n)
		for ; y < end; y++ {
			c.change(y, 0, c.Width(), func(row []float32) {
				for x := range c.Width() {
					p := row[x*c.n : (x+1)*c.n]
					if !selected(y*c.Width()+x, p) {
						continue
					}
					t := fill.at(x, y)
					c.layout.write(color, &t)
					for _, i := range channels {
						p[i] = color[i]
					}
				}
			})
		}
	})
}

// area finds the pixels that have a connection to a position. The result has one value for each pixel.
//
// Parameters:
//   - x, y: the position.
//   - inside: tells if a pixel can belong to the area.
func (c *canvas) area(x, y int, inside func(p []float32) bool) []bool {
	width, height := c.Width(), c.Height()
	found := make([]bool, width*height)
	for i, mask := range c.WriteMask { // As in the C program, the area stops at a protected pixel if this pixel has red in it.
		found[i] = mask != 0 && c.Pix[i*c.n] != 0
	}
	free := func(x, y int) bool { return !found[y*width+x] && inside(c.Row(y)[x*c.n:(x+1)*c.n]) }
	type position struct{ x, y int }
	var open []position
	for i := y; i < min(y+2, height); i++ { // As in the C program, the area can also start in the pixel below.
		if free(x, i) {
			open = append(open, position{x, i})
		}
	}
	for len(open) > 0 {
		p := open[len(open)-1]
		open = open[:len(open)-1]
		if found[p.y*width+p.x] {
			continue
		}
		// Find the full run of pixels in the row, and then the starts of the runs above and below it.
		left, right := p.x, p.x+1
		for left > 0 && free(left-1, p.y) {
			left--
		}
		for right < width && free(right, p.y) {
			right++
		}
		row := found[p.y*width:][:width]
		for i := left; i < right; i++ {
			row[i] = true
		}
		for _, y := range [...]int{p.y - 1, p.y + 1} {
			if y < 0 || y >= height {
				continue
			}
			before := false
			for x := left; x < right; x++ {
				now := free(x, y)
				if now && !before {
					open = append(open, position{x, y})
				}
				before = now
			}
		}
	}
	return found
}

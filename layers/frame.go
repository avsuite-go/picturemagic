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

// Changed: ported to Go from MagickCore/decorate.c in ImageMagick 7.1.2-39.

package layers

import (
	"errors"

	"github.com/avsuite-go/picturemagic/composite"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
)

// ErrFrame is the error for a frame that is too small for its edges.
var ErrFrame = errors.New("the frame is less than the image size")

// Frame has the sizes and the colors for [AddFrame].
//
// The light comes from the top left. The outer edge is above the frame, and the inner edge goes down to the image.
type Frame struct {
	Width, Height int          // The width of the frame at the sides, and its height at the top and at the bottom.
	Right, Bottom int          // More pixels for the frame at the right and at the bottom. The numbers can be negative.
	Outer, Inner  int          // The width of the outer edge and of the inner edge. They are parts of the frame.
	Color         raster.Color // The color of the frame. The edges have brighter and darker colors.
	Inside        raster.Color // The color behind the image.
}

// These are the changes of the frame color for its edges, from 0 to [raster.Max].
const (
	accentuation = 80 * 257
	highlight    = 125 * 257
	shadow       = 135 * 257
	trough       = 110 * 257
)

// AddBorder puts an area with one color around an image. The color is also behind the image.
//
// Parameters:
//   - m: the image. It does not change.
//   - width: the width of the border at the sides.
//   - height: the height of the border at the top and at the bottom.
//   - color, method, o: refer to [AddFrame].
func AddBorder(m *raster.Image, width, height int, color raster.Color, method composite.Method, o composite.Options) (*raster.Image, error) {
	return AddFrame(m, Frame{Width: width, Height: height, Color: color, Inside: color}, method, o)
}

// AddFrame puts a frame around an image. The colors of the frame do not change to the color space of the image.
//
// Parameters:
//   - m: the image. It does not change.
//   - f: the frame. If a color is not opaque, only an image with alpha shows this.
//   - method: the method that puts the image on the area in the frame.
//   - o: the settings for the method. The function sets the position and the area.
func AddFrame(m *raster.Image, f Frame, method composite.Method, o composite.Options) (*raster.Image, error) {
	if f.Outer < 0 || f.Inner < 0 || f.Width-f.Outer < f.Inner || f.Height-f.Outer < f.Inner ||
		f.Width+f.Right-f.Outer < f.Inner || f.Height+f.Bottom-f.Outer < f.Inner {
		return nil, ErrFrame
	}
	width, height := m.Width()+2*f.Width+f.Right, m.Height()+2*f.Height+f.Bottom
	if width < m.Width() || height < m.Height() {
		return nil, raster.ErrSize
	}
	space := m.Space
	if space.IsGray() && !f.Inside.IsGray() {
		space = raster.SRGB
	}
	var more []raster.Channel
	if m.Has(raster.Alpha) || f.Color.Alpha != raster.Max {
		more = []raster.Channel{raster.Alpha}
	}
	result, err := raster.New(width, height, space, more...)
	if err != nil {
		return nil, err
	}
	result.Depth, result.Metadata = m.Depth, m.Metadata.Clone()
	if m.Page.Width != 0 && m.Page.Height != 0 {
		result.Page.Width += width - m.Width()
		result.Page.Height += height - m.Height()
	}

	image := geometry.Rect{Width: m.Width(), Height: m.Height(), X: f.Width, Y: f.Height}
	edge := grow(image, f.Inner)
	fill(result, geometry.Rect{Width: width, Height: height}, f.Color)
	bright, light := brighter(f.Color, highlight), brighter(f.Color, accentuation)
	dark, deep := darker(f.Color, shadow), darker(f.Color, trough)
	bevel(result, geometry.Rect{Width: width, Height: height}, f.Outer, sides{left: bright, top: light, right: dark, bottom: deep})
	bevel(result, edge, f.Inner, sides{left: dark, top: deep, right: bright, bottom: light})
	fill(result, image, f.Inside)

	o.X, o.Y, o.Area = f.Width, f.Height, composite.SourceArea
	return composite.Draw(result, m, method, o)
}

// grow returns a rectangle that is larger at each side.
func grow(r geometry.Rect, size int) geometry.Rect {
	return geometry.Rect{Width: r.Width + 2*size, Height: r.Height + 2*size, X: r.X - size, Y: r.Y - size}
}

// each returns a color with a function of each sample. The alpha value does not change.
func each(c raster.Color, f func(float64) float64) raster.Color {
	one := func(v float32) float32 { return float32(f(float64(v))) }
	return raster.Color{Red: one(c.Red), Green: one(c.Green), Blue: one(c.Blue), Black: one(c.Black), Alpha: c.Alpha}
}

// brighter returns a color that is nearer to white.
//
// Parameters:
//   - c: the color.
//   - change: one of the constants above.
func brighter(c raster.Color, change float64) raster.Color {
	return each(c, func(v float64) float64 {
		return 1.0 / raster.Max * (float64((raster.Max-change)*v) + raster.Max*change)
	})
}

// darker returns a color that is nearer to black. A smaller change gives a darker color.
//
// Parameters:
//   - c: the color.
//   - change: one of the constants above.
func darker(c raster.Color, change float64) raster.Color {
	return each(c, func(v float64) float64 { return 1.0 / raster.Max * v * change })
}

// pixel returns the samples of a color for one pixel of an image. A gray image gets the sample of blue, as in ImageMagick.
func pixel(m *raster.Image, c raster.Color) []float32 {
	values := [...]float32{raster.Red: c.Red, raster.Green: c.Green, raster.Blue: c.Blue, raster.Black: c.Black, raster.Alpha: c.Alpha}
	if !m.Has(raster.Green) {
		values[raster.Red] = c.Blue
	}
	p := make([]float32, len(m.Channels()))
	for i, channel := range m.Channels() {
		p[i] = values[channel]
	}
	return p
}

// fill gives one color to an area.
//
// Parameters:
//   - m: the image that changes.
//   - r: the area. It must be in the image.
//   - c: the color.
func fill(m *raster.Image, r geometry.Rect, c raster.Color) {
	p := pixel(m, c)
	parallel.Rows(r.Height, func(y, end int) {
		for ; y < end; y++ {
			paint(m.Row(r.Y+y), r.X, r.X+r.Width, p)
		}
	})
}

// paint gives one color to a part of a row.
//
// Parameters:
//   - row: the samples of the row.
//   - from, to: the first pixel, and the pixel after the last one.
//   - p: the samples of the color.
func paint(row []float32, from, to int, p []float32) {
	for x := from; x < to; x++ {
		copy(row[x*len(p):], p)
	}
}

// sides has the colors for the four sides of an edge.
type sides struct{ left, top, right, bottom raster.Color }

// bevel draws an edge in an area. In the corners, the sides meet on a diagonal line.
//
// Parameters:
//   - m: the image that changes.
//   - r: the area. The edge is inside of it.
//   - size: the width of the edge.
//   - c: the colors.
func bevel(m *raster.Image, r geometry.Rect, size int, c sides) {
	left, top, right, bottom := pixel(m, c.left), pixel(m, c.top), pixel(m, c.right), pixel(m, c.bottom)
	for y := range r.Height {
		row, end := m.Row(r.Y+y), r.X+r.Width
		middle, depth := top, y // The depth is the distance from the top or from the bottom.
		if y >= r.Height-size {
			middle, depth = bottom, r.Height-1-y
		}
		width := min(depth, size)
		paint(row, r.X, r.X+width, left)
		paint(row, end-width, end, right)
		if depth < size {
			paint(row, r.X+width, end-width, middle)
		}
	}
}

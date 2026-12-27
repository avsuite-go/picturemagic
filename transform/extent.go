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

// Changed: ported to Go from MagickCore/transform.c and MagickCore/composite.c in ImageMagick 7.1.2-39.

package transform

import (
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/metadata"
	"github.com/avsuite-go/picturemagic/raster"
)

// Extent changes the size of the area around an image. New areas get a color, which is also behind transparent pixels of the image.
//
// Parameters:
//   - width, height: the size of the result.
//   - x, y: the position of the result in the image. A negative number adds an area at the left or at the top.
//   - background: the color, in the color space [raster.SRGB].
func Extent(m *raster.Image, width, height, x, y int, background raster.Color) (*raster.Image, error) {
	result, err := NewCanvas(m, width, height, background)
	if err != nil {
		return nil, err
	}
	hasAlpha := m.Has(raster.Alpha)
	if m, err = direct(m, result.Has(raster.Alpha), result.Has(raster.Green)); err != nil {
		return nil, err
	}
	draw(result, m, limit(x), limit(y), hasAlpha)
	metadata.MovePaths(&result.Metadata, m.Width(), m.Height(), geometry.Rect{Width: width, Height: height, X: x, Y: y})
	return result, nil
}

// NewCanvas makes an image with one color and with the metadata of a different image. The page gets the proportions of the new size. A
// gray image becomes a color image if the color is not gray.
//
// Parameters:
//   - m: the image that gives the channels and the metadata.
//   - width, height: the size in pixels.
//   - background: the color, in the color space [raster.SRGB].
func NewCanvas(m *raster.Image, width, height int, background raster.Color) (*raster.Image, error) {
	result, err := NewFilled(m, width, height, background)
	if err == nil {
		result.Page = ScalePage(m, width, height)
	}
	return result, err
}

// draw puts an image in front of a different image with the same channels.
//
// Parameters:
//   - result: the image that changes.
//   - m: the image at the front.
//   - x, y: the position of the result in the image at the front.
//   - mix: mix the pixels with the alpha channel. If it is false, the pixels replace the pixels of the result.
func draw(result, m *raster.Image, x, y int, mix bool) {
	n := len(m.Channels())
	left, right := max(x, 0), min(result.Width()+x, m.Width()) // The columns of the image that are in the result.
	if left >= right {
		return
	}
	for row := max(y, 0); row < min(result.Height()+y, m.Height()); row++ {
		target, source := result.Row(row - y)[(left-x)*n:], m.Row(row)[left*n:right*n]
		if mix {
			over(target, source, n)
		} else {
			copy(target, source)
		}
	}
}

// over puts pixels in front of other pixels. The last channel is alpha.
//
// Parameters:
//   - target: the pixels at the back. They get the result. The slice can be longer than source.
//   - source: the pixels at the front.
//   - n: the number of channels.
func over(target, source []float32, n int) {
	for ; len(source) >= n; target, source = target[n:], source[n:] {
		front, back := unit*float64(source[n-1]), unit*float64(target[n-1])
		alpha := front + back - float64(front*back)
		scale := number.Reciprocal(alpha)
		for i := range n - 1 {
			color := unit*front*float64(source[i]) + float64(unit*back*float64(target[i])*(1-front))
			target[i] = float32(raster.Max * scale * color)
		}
		target[n-1] = float32(raster.Max * alpha)
	}
}

// Splice puts empty columns and rows into an image, and moves the other parts away.
//
// Parameters:
//   - width, height: the number of new columns and rows.
//   - x, y: the position of the first new column and the first new row.
//   - background: the color of the new pixels, in the color space [raster.SRGB].
func Splice(m *raster.Image, width, height, x, y int, background raster.Color) (*raster.Image, error) {
	width, height = limit(width), limit(height)
	if width < 0 || height < 0 {
		return nil, raster.ErrSize
	}
	result, err := NewFilled(m, m.Width()+width, m.Height()+height, background)
	if err != nil {
		return nil, err
	}
	result.Page = ScalePage(m, result.Width(), result.Height())
	if m, err = direct(m, result.Has(raster.Alpha), result.Has(raster.Green)); err != nil {
		return nil, err
	}
	n := len(m.Channels())
	x, y = min(max(x, -width), result.Width()), min(max(y, -height), result.Height())
	// If the new part starts before the image, ImageMagick keeps all columns, but it moves the rows by the full height.
	columns := spliceSide(m.Width(), width, x, width+min(x, 0))
	rows := spliceSide(m.Height(), height, y, height)
	for row, from := range rows {
		if from < 0 {
			continue
		}
		target, source := result.Row(row), m.Row(from)
		for column, from := range columns {
			if from >= 0 {
				copy(target[column*n:column*n+n], source[from*n:])
			}
		}
	}
	return result, nil
}

// spliceSide returns the column or the row of the image for each position in the result of [Splice]. A new position has the
// value -1. The first or the last column or row of the image fills the positions that are outside of the image.
//
// Parameters:
//   - size: the size of the image.
//   - count: the number of new columns or rows.
//   - start: the first new column or row. It can be negative.
//   - shift: the distance from the old to the new position for the part after the new columns or rows.
func spliceSide(size, count, start, shift int) []int {
	sources := make([]int, size+count)
	for i := range sources {
		switch {
		case i < start:
			sources[i] = min(i, size-1)
		case i < start+count:
			sources[i] = -1
		default:
			sources[i] = min(max(i-shift, 0), size-1)
		}
	}
	return sources
}

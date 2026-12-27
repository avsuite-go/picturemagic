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

package effects

import (
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/transform"
)

// plane has one number for each pixel of an image, such as the brightness, and for a border around the image.
type plane[T any] struct {
	left, top int // The size of the border.
	width     int // The length of a row with its border.
	values    []T
}

// newPlane calculates the numbers of a plane.
//
// Parameters:
//   - view: the image.
//   - left, top: the size of the border at the left and at the top. It is the same at the right and at the bottom.
//   - meter: the function calculates a number from the first pixel in a row.
//   - convert: the function changes the number to the type of the plane.
func newPlane[T any](view *transform.View, left, top int, meter func(p []float32) float64, convert func(float64) T) *plane[T] {
	m := view.Image()
	n, height := len(m.Channels()), m.Height()+2*top
	a := &plane[T]{left: left, top: top, width: m.Width() + 2*left}
	a.values = make([]T, a.width*height)
	parallel.Rows(height, func(y, end int) {
		pixels := make([]float32, a.width*n)
		for ; y < end; y++ {
			view.Read(pixels, -left, y-top)
			for x, row := 0, a.row(y-top); x < len(row); x++ {
				row[x] = convert(meter(pixels[x*n:]))
			}
		}
	})
	return a
}

// row returns the numbers of a row. The first number is for the position -left.
//
// Parameters:
//   - y: the row. It can be in the border.
func (a *plane[T]) row(y int) []T {
	first := (y + a.top) * a.width
	return a.values[first : first+a.width]
}

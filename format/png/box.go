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

package png

import (
	"slices"

	"github.com/avsuite-go/picturemagic/raster"
)

// box is an area of the animation. The right and the bottom side are not a part of it.
type box struct{ left, right, top, bottom int }

func (b box) width() int  { return max(0, b.right-b.left) }
func (b box) height() int { return max(0, b.bottom-b.top) }

// intersect returns the area that is in both boxes.
func (b box) intersect(o box) box {
	return box{max(b.left, o.left), min(b.right, o.right), max(b.top, o.top), min(b.bottom, o.bottom)}
}

// changed returns the smallest area that has all different pixels of two images. It has one pixel if the images are equal, because
// a frame must have an area.
//
// Parameters:
//   - before, after: the images. They have the same size and the same channels.
func changed(before, after *raster.Image) box {
	b := box{right: after.Width(), bottom: after.Height()}
	same := func(y int) bool { return slices.Equal(before.Row(y), after.Row(y)) }
	for b.top < b.bottom && same(b.top) {
		b.top++
	}
	if b.top == b.bottom {
		return box{right: 1, bottom: 1}
	}
	for same(b.bottom - 1) {
		b.bottom--
	}
	size := len(after.Channels())
	left, right := b.right, 0
	for y := b.top; y < b.bottom; y++ {
		old, row := before.Row(y), after.Row(y)
		for x := range left {
			if !slices.Equal(old[x*size:(x+1)*size], row[x*size:(x+1)*size]) {
				left = x
				break
			}
		}
		for x := b.right; x > right; x-- {
			if !slices.Equal(old[(x-1)*size:x*size], row[(x-1)*size:x*size]) {
				right = x
				break
			}
		}
	}
	b.left, b.right = left, right
	return b
}

// cut returns a copy of an area.
//
// Parameters:
//   - m: the image. It contains the area.
func (b box) cut(m *raster.Image) (*raster.Image, error) {
	result, err := m.NewLike(b.right-b.left, b.bottom-b.top)
	if err != nil {
		return nil, err
	}
	size := len(m.Channels())
	for y := range result.Height() {
		copy(result.Row(y), m.Row(b.top + y)[b.left*size:])
	}
	return result, nil
}

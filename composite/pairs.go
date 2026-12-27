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

// Changed: ported to Go from MagickCore/visual-effects.c in ImageMagick 7.1.2-39.

package composite

import (
	"errors"

	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// ErrSize is the error for two images that must have the same size.
var ErrSize = errors.New("left and right image sizes differ")

// Anaglyph joins two images for glasses with one red and one cyan side. The result has the red samples of the left image, and the green and
// blue samples of the right image.
//
// Parameters:
//   - left, right: the images. They must have the same size.
//   - x, y: the distance that the left image moves.
//   - virtual: the method for the positions outside of the left image.
func Anaglyph(left, right *raster.Image, x, y int, virtual transform.VirtualPixel) (*raster.Image, error) {
	if left.Width() != right.Width() || left.Height() != right.Height() {
		return nil, ErrSize
	}
	view, err := transform.NewView(left, virtual)
	if err != nil {
		return nil, err
	}
	result, err := left.NewSpace(raster.SRGB)
	if err != nil {
		return nil, err
	}
	result.Type = raster.TypeUnknown
	from, step := view.Image(), len(view.Image().Channels())
	red, _, _ := from.ColorOffsets()
	_, green, blue := right.ColorOffsets()
	n, k := len(result.Channels()), len(right.Channels())
	row := make([]float32, left.Width()*step)
	for j := range left.Height() {
		view.Read(row, -x, j-y)
		target, source := result.Row(j), right.Row(j)
		for i := range left.Width() {
			t, p, q := target[i*n:], row[i*step:], source[i*k:]
			t[0], t[1], t[2] = p[red], q[green], q[blue]
			if left.Has(raster.Alpha) {
				alpha := float32(raster.Max)
				if right.Has(raster.Alpha) {
					alpha = q[right.Offset(raster.Alpha)]
				}
				t[3] = (p[from.Offset(raster.Alpha)] + alpha) / 2
			}
		}
	}
	return result, nil
}

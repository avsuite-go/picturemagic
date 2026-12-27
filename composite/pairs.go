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

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// ErrSize is the error for two images that must have the same size.
var ErrSize = errors.New("left and right image sizes differ")

// hiddenBits is the number of bits of a sample that [Hide] uses.
const hiddenBits = 16

// Hide puts a watermark in the low bits of the samples of an image. The watermark is not visible. The samples of the result are integers
// with 16 bits.
//
// Parameters:
//   - m, watermark: the images. They do not change.
//   - offset: the number of the first pixel that the function changes. A reader needs this number to find the watermark.
func Hide(m, watermark *raster.Image, offset int) (*raster.Image, error) {
	result, err := m.Direct(false, false)
	if err != nil {
		return nil, err
	}
	if result == m {
		result = m.Clone()
	}
	result.Depth = hiddenBits
	bright := colors.Intensity(m.Intensity, watermark.Space)
	pixels, step, width := watermark.Pix, len(watermark.Channels()), len(result.Channels())
	red, green, blue := watermark.ColorOffsets()
	var targets [3]int
	targets[0], targets[1], targets[2] = result.ColorOffsets()
	position, target, color := offset, 0, 0
	for bit := hiddenBits - 1; bit >= 0; bit-- {
		for i := 0; i < len(pixels); i += step {
			// ImageMagick uses the width two times, and thus an image that is higher than its width does not use its last rows.
			if target >= hiddenBits || position < 0 || position >= m.Width()*m.Height() {
				return result, nil
			}
			p := pixels[i : i+step]
			value := integer(bright(float64(p[red]), float64(p[green]), float64(p[blue])))
			sample := &result.Pix[position*width+targets[color]]
			*sample = float32(integer(float64(*sample))&^(1<<target) | value>>bit&1<<target)
			color = (color + 1) % len(targets)
			if position++; position == m.Width()*m.Width() {
				position = 0
			}
			if position == offset {
				target++
			}
		}
	}
	return result, nil
}

// integer removes the fraction of a sample. A negative sample becomes 0.
func integer(v float64) uint64 { return uint64(max(v, 0)) }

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

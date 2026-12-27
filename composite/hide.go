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

// Changed: ported to Go from SteganoImage in MagickCore/visual-effects.c and from coders/stegano.c in ImageMagick 7.1.2-39.

package composite

import (
	"errors"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/raster"
)

// hiddenBits is the number of bits of a sample that [Hide] uses.
const hiddenBits = 16

// place is the position of one bit of the hidden image, and the position where it is hidden.
type place struct {
	x, y   int  // The pixel of the hidden image.
	bit    uint // The bit of its brightness.
	pixel  int  // The number of the pixel that has the hidden bit.
	color  int  // The color that has the hidden bit: 0 for red, 1 for green, and 2 for blue.
	lowBit uint // The bit of this color.
}

// eachPlace goes through the bits of a hidden image, and starts with the highest bit of all pixels.
//
// Parameters:
//   - width, height: the size of the hidden image.
//   - offset: the number of the first pixel that has a hidden bit.
//   - limit: the number of the pixel where the function continues with pixel 0.
//   - visit: the function for each place. It returns false to stop.
func eachPlace(width, height, offset, limit int, visit func(p place) bool) {
	p := place{pixel: offset}
	for bit := hiddenBits - 1; bit >= 0; bit-- {
		p.bit = uint(bit)
		for p.y = range height {
			for p.x = range width {
				if p.lowBit == hiddenBits || !visit(p) {
					return
				}
				p.color = (p.color + 1) % 3
				if p.pixel++; p.pixel == limit {
					p.pixel = 0
				}
				if p.pixel == offset { // All pixels have a bit now.
					p.lowBit++
				}
			}
		}
	}
}

// ErrOffset is the error for an offset that is not in the image.
var ErrOffset = errors.New("the offset is not in the image")

// Hide puts a small image in the lowest bits of an image. The eye does not see the difference. Refer to [Reveal].
//
// The two images must be in a format with 16 bits and without loss, because other formats remove the lowest bits.
//
// Parameters:
//   - m: the image. It does not change.
//   - hidden: the image to hide. Only its brightness is important. If m does not have sufficient pixels, some bits are lost.
//   - offset: the number of the first pixel that changes.
func Hide(m, hidden *raster.Image, offset int) (*raster.Image, error) {
	m, err := m.Direct(false, false)
	if err != nil {
		return nil, err
	}
	result := m.Clone()
	result.Depth = hiddenBits
	if offset < 0 {
		return result, nil
	}
	bright := colors.Intensity(m.Intensity, hidden.Space) // The method of the large image, as in the C program.
	step, n := len(hidden.Channels()), len(m.Channels())
	r, g, b := hidden.ColorOffsets()
	red, green, blue := m.ColorOffsets()
	// The C program uses the square of the width, and not the number of pixels.
	limit := m.Width() * m.Width()
	eachPlace(hidden.Width(), hidden.Height(), offset, limit, func(p place) bool {
		if p.pixel >= m.Width()*m.Height() {
			return false
		}
		sample := &result.Pix[p.pixel*n+[...]int{red, green, blue}[p.color]]
		value := integer(float64(*sample)) &^ (1 << p.lowBit)
		mark := hidden.Row(p.y)[p.x*step:]
		value |= integer(bright(float64(mark[r]), float64(mark[g]), float64(mark[b]))) >> p.bit & 1 << p.lowBit
		*sample = float32(value)
		return true
	})
	return result, nil
}

// Reveal returns the image that [Hide] put in an image.
//
// Parameters:
//   - m: the image. It does not change.
//   - width, height: the size of the hidden image.
//   - offset: the offset from the call of [Hide]. It must be less than the number of pixels.
func Reveal(m *raster.Image, width, height, offset int) (*raster.Image, error) {
	area := m.Width() * m.Height()
	if offset < 0 || offset >= area {
		return nil, ErrOffset
	}
	result, err := raster.New(width, height, raster.SRGB, raster.Index)
	if err != nil {
		return nil, err
	}
	n := len(m.Channels())
	red, green, blue := m.ColorOffsets()
	values := make([]int, width*height)
	eachPlace(width, height, offset, area, func(p place) bool {
		sample := m.Pix[p.pixel*n+[...]int{red, green, blue}[p.color]]
		values[p.y*width+p.x] |= int(integer(float64(sample)) >> p.lowBit & 1 << p.bit)
		return true
	})
	result.Palette = make([]raster.Color, 1<<hiddenBits)
	for i := range result.Palette {
		v := float32(i)
		result.Palette[i] = raster.Color{Red: v, Green: v, Blue: v, Alpha: raster.Max}
	}
	colors.SetIndexes(result, values)
	return result, nil
}

// integer returns a sample without the part after the decimal point. A negative sample or NaN gives 0.
func integer(v float64) uint64 {
	if !(v > 0) {
		return 0
	}
	return uint64(min(v, 1<<62))
}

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

// Changed: ported to Go from coders/psd.c in ImageMagick 7.1.2-39.

package psd

import (
	"encoding/binary"
	"slices"
	"sync/atomic"

	"github.com/avsuite-go/picturemagic/format/internal/indexed"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
)

// target is a channel of a file with its place in the pixels of an image.
type target struct {
	*plane
	offset int
}

// sampleBits returns the number of bits of a sample in the file. The numbers of a palette with more than 256 colors have 16 bits.
//
// Parameters:
//   - m: the image with the palette.
func (d *document) sampleBits(m *raster.Image) int {
	if len(m.Palette) > 256 {
		return max(d.depth, 16)
	}
	return d.depth
}

// offset returns the place of a channel in the pixels of an image. It is negative if the image has no such channel. The images of
// this port do not have the additional channels of a file.
//
// Parameters:
//   - m: the image.
//   - id: the number of the channel in the file.
func (d *document) offset(m *raster.Image, id int) int {
	alpha := 3
	switch d.mode {
	case modeBitmap, modeGray, modeDuotone, modeIndexed:
		alpha = 1
	case modeCMYK:
		alpha = 4
	}
	switch {
	case id == alphaID || id == alpha:
		return m.Offset(raster.Alpha)
	case id < 0 || id >= d.colors:
		return -1
	case m.Has(raster.Index):
		return m.Offset(raster.Index)
	case m.Space.IsGray(): // A file with two inks. As in ImageMagick, the last one becomes the gray image.
		return 0
	}
	return id
}

// store writes the samples of the channels into an image. It returns an error if the samples are damaged.
//
// Parameters:
//   - m: the image. If it has a palette, the function also writes the colors.
//   - planes: the channels.
func (d *document) store(m *raster.Image, planes []target) error {
	// The colors of a palette also have an alpha value. Thus the channel for the numbers, which is the last one, must be the first.
	slices.SortStableFunc(planes, func(a, b target) int { return b.offset - a.offset })
	bits, n, width, index := d.sampleBits(m), len(m.Channels()), m.Width(), m.Offset(raster.Index)
	unpack := newUnpacker(width, bits)
	var paint func(row []float32, src []byte) bool
	if index >= 0 {
		paint = newPainter(m, bits)
	}
	var problem atomic.Pointer[string]
	report := func(text string) { problem.CompareAndSwap(nil, &text) }
	parallel.Rows(m.Height(), func(y, end int) {
		buffer, values := make([]byte, rowSize(width, bits)), make([]float32, width)
		for ; y < end; y++ {
			row := m.Row(y)
			for _, p := range planes {
				data, ok := p.row(y, buffer)
				if !ok {
					report("the samples")
					return
				}
				if p.offset == index {
					if !paint(row, data) {
						report("the number of a color")
					}
					continue
				}
				unpack(values, data)
				for x, v := range values {
					row[x*n+p.offset] = v
				}
			}
		}
	})
	if text := problem.Load(); text != nil {
		return corrupt(*text)
	}
	return nil
}

// newPainter returns the function that writes the colors for a row of palette numbers. The function returns false if a number is not
// correct.
//
// Parameters:
//   - m: the image with the palette.
//   - bits: the number of bits of a number.
func newPainter(m *raster.Image, bits int) func(row []float32, src []byte) bool {
	painter := indexed.NewPainter(m, m.Palette)
	switch bits {
	case 1:
		return func(row []float32, src []byte) bool {
			numbers := make([]byte, m.Width())
			expandBits(numbers, src)
			return indexed.Paint(painter, row, numbers)
		}
	case 8:
		return func(row []float32, src []byte) bool { return indexed.Paint(painter, row, src) }
	}
	return func(row []float32, src []byte) bool {
		numbers := make([]uint16, m.Width())
		for x := range numbers {
			numbers[x] = binary.BigEndian.Uint16(src[2*x:])
		}
		return indexed.Paint(painter, row, numbers)
	}
}

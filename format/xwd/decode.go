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

// Changed: ported to Go from coders/xwd.c in ImageMagick 7.1.2-39.

package xwd

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"math/bits"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/indexed"
	"github.com/avsuite-go/picturemagic/raster"
)

// check finds errors in the numbers.
func (h *header) check() error {
	// isUnit tells if a number of bits is a group of bytes that the format permits.
	isUnit := func(v uint32) bool { return v == 8 || v == 16 || v == 32 }
	correct := h.Version == version && h.Size >= headerSize && h.Size <= math.MaxInt32 && h.Stride <= math.MaxInt32 &&
		h.Width > 0 && h.Width <= maxPixelsOfRow && h.Height > 0 && h.Height <= maxPixelsOfRow &&
		h.Offset < h.Width && h.ByteOrder <= msbFirst && h.BitOrder <= msbFirst && isUnit(h.Unit) &&
		(h.Format == formatBitmap && h.Depth == 1 && (isUnit(h.Pad) || h.Pad == 24) ||
			(h.Format == formatPlanes || h.Format == formatPixels) && h.Depth >= 1 && h.Depth <= 32 && isUnit(h.Pad))
	switch {
	case h.Class <= classGray:
		correct = correct && h.Bits == 1
	case h.Class <= classPalette:
		correct = correct && h.Bits >= 1 && h.Bits <= 15 && h.PaletteSize > 0
	case h.Class <= classDirect:
		correct = correct && (h.Bits == 16 || h.Bits == 24 || h.Bits == 32)
	default:
		correct = false
	}
	if !correct {
		return invalid("header")
	}
	// The smallest number of bytes of a row.
	size := h.Width * h.Bits
	if h.Format != formatPixels {
		size = h.Width + h.Offset
		if groups := (size + h.Unit - 1) / h.Unit * h.Unit / 8; h.Stride != 0 && h.Stride < groups {
			return invalid("size of a row")
		}
	}
	if size = (size + h.Pad - 1) / h.Pad * h.Pad / 8; h.Stride == 0 {
		h.Stride = size
	} else if h.Stride < size {
		return invalid("size of a row")
	}
	return nil
}

// decode reads the image. It is the function [format.Format.Decode].
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	var h header
	start := s.Next(headerSize)
	if start == nil {
		return nil, invalid("header")
	}
	if _, err := binary.Decode(start, binary.BigEndian, &h); err != nil {
		return nil, err
	}
	if err := h.check(); err != nil {
		return nil, err
	}
	comment := s.Next(int(h.Size - headerSize))
	palette, found, err := h.palette(s)
	if err != nil {
		return nil, err
	}
	size := int(h.Stride) * int(h.Height)
	if h.Format != formatPixels {
		size *= int(h.Depth)
	}
	data := s.Next(size)
	if s.Short() {
		return nil, invalid("pixels")
	}
	read, err := h.reader(data)
	if err != nil {
		return nil, err
	}
	var m *raster.Image
	if len(palette) == 0 || h.Masks != [3]uint32{} {
		if !found {
			palette = nil
		}
		m, err = h.components(o, palette, read)
	} else {
		m, err = h.numbers(o, palette, read)
	}
	if err != nil {
		return nil, err
	}
	m.Depth = 8
	comment, _, _ = bytes.Cut(comment, []byte{0})
	m.Properties.Set("comment", string(comment))
	return []*raster.Image{m}, nil
}

// palette reads the colors. The second result tells if one of the colors has a component that the file defines.
func (h *header) palette(s *format.Source) (palette []raster.Color, found bool, err error) {
	if h.Colors == 0 {
		return nil, false, nil
	}
	if h.Colors > indexed.MaxColors {
		return nil, false, format.ErrLimit
	}
	data := s.Next(colorSize * int(h.Colors))
	if s.Short() {
		return nil, false, invalid("palette")
	}
	palette = make([]raster.Color, h.Colors)
	for i := range palette {
		var c color
		if _, err := binary.Decode(data[colorSize*i:], binary.BigEndian, &c); err != nil {
			return nil, false, err
		}
		found = found || c.Flags != 0
		palette[i] = raster.Color{Red: raster.From16(c.Red), Green: raster.From16(c.Green), Blue: raster.From16(c.Blue), Alpha: raster.Max}
	}
	return palette, found, nil
}

// reader returns the function that reads the values of a pixel. It does the same as the function XGetPixel of the X Window System.
// The parameters of the result are the values and the number of the row.
//
// Parameters:
//   - data: the bytes of all rows.
func (h *header) reader(data []byte) (func(dst []uint32, y int) bool, error) {
	mask := uint32(math.MaxUint32)
	if h.Bits != h.Depth {
		mask >>= 32 - h.Depth
	}
	stride := int(h.Stride)
	switch {
	case h.Format == formatPlanes || h.Depth == 1 && h.Bits == 1:
		return func(dst []uint32, y int) bool { return h.readPlanes(dst, data, y) }, nil
	case h.Format == formatBitmap, h.Bits == 1:
		// The library of the X Window System gives values without a meaning.
	case h.Bits == 4:
		return func(dst []uint32, y int) bool {
			for x := range dst {
				isHigh := x%2 == 1
				if h.ByteOrder == msbFirst {
					isHigh = !isHigh
				}
				if dst[x] = uint32(data[y*stride+x/2]); isHigh {
					dst[x] >>= 4
				}
				dst[x] &= 15 & mask
			}
			return true
		}, nil
	case h.Bits%8 == 0:
		size := int(h.Bits / 8)
		return func(dst []uint32, y int) bool {
			for x := range dst {
				value, src := uint32(0), data[y*stride+x*size:][:size]
				for i, b := range src {
					if h.ByteOrder == msbFirst {
						value = value<<8 | uint32(b)
					} else {
						value |= uint32(b) << (8 * i)
					}
				}
				dst[x] = value & mask
			}
			return true
		}, nil
	}
	return nil, fmt.Errorf("%d bits and the depth %d: %w", h.Bits, h.Depth, format.ErrUnsupported)
}

// readPlanes reads the values of a row that has its bits in different planes. The result is false if the data are not sufficient.
//
// Parameters:
//   - dst: receives the values.
//   - data: the bytes of all planes.
//   - y: the number of the row.
func (h *header) readPlanes(dst []uint32, data []byte, y int) bool {
	clear(dst)
	group := int(h.Unit / 8)
	for plane := range int(h.Depth) {
		row := data[(plane*int(h.Height)+y)*int(h.Stride):]
		for x := range dst {
			at := x + int(h.Offset)
			position, bit := at/8, at%8
			if h.ByteOrder != h.BitOrder { // The bytes in a group have the opposite order.
				position = position/group*group + group - 1 - position%group
			}
			if h.BitOrder == msbFirst {
				bit = 7 - bit
			}
			if position >= len(row) {
				return false
			}
			dst[x] = dst[x]<<1 | uint32(row[position]>>bit&1)
		}
	}
	return true
}

// components reads an image without a palette. The masks select the bits of the components.
//
// Parameters:
//   - o: the options.
//   - palette: the values of the components select samples in this list. If it is nil, the components are samples.
//   - read: reads the values of a row.
func (h *header) components(o *format.DecodeOptions, palette []raster.Color, read func(dst []uint32, y int) bool) (*raster.Image, error) {
	m, err := o.NewImage(int(h.Width), int(h.Height), raster.SRGB)
	if err != nil {
		return nil, err
	}
	values := make([]uint32, m.Width())
	for y := range m.Height() {
		if !read(values, y) {
			return nil, invalid("pixels")
		}
		row := m.Row(y)
		for i, mask := range h.Masks {
			shift := bits.TrailingZeros32(mask) % 32
			limit := mask >> shift
			for x, value := range values {
				value = value >> shift & limit
				if palette == nil {
					row[3*x+i] = raster.From16(uint16(uint64(value) * math.MaxUint16 / uint64(max(limit, 1))))
					continue
				}
				if int64(value) >= int64(len(palette)) {
					return nil, invalid("number of a color")
				}
				c := &palette[value]
				row[3*x+i] = [3]float32{c.Red, c.Green, c.Blue}[i]
			}
		}
	}
	return m, nil
}

// numbers reads an image with a palette.
//
// Parameters:
//   - o: the options.
//   - palette: the colors.
//   - read: reads the color numbers of a row.
func (h *header) numbers(o *format.DecodeOptions, palette []raster.Color, read func(dst []uint32, y int) bool) (*raster.Image, error) {
	m, painter, err := indexed.NewImage(o, int(h.Width), int(h.Height), palette)
	if err != nil {
		return nil, err
	}
	values, numbers := make([]uint32, m.Width()), make([]uint16, m.Width())
	for y := range m.Height() {
		if !read(values, y) {
			return nil, invalid("pixels")
		}
		for x, value := range values {
			if value > math.MaxUint16 {
				return nil, invalid("number of a color")
			}
			numbers[x] = uint16(value)
		}
		if !indexed.Paint(painter, m.Row(y), numbers) {
			return nil, invalid("number of a color")
		}
	}
	return m, nil
}

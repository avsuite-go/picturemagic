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

// Changed: ported to Go from coders/palm.c in ImageMagick 7.1.2-39.

package palm

import (
	"encoding/binary"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/indexed"
	"github.com/avsuite-go/picturemagic/raster"
)

// decode reads all images. It is the function [format.Format.Decode].
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	var images []*raster.Image
	for position := 0; ; {
		m, next, err := decodeImage(s, o)
		if err != nil {
			return nil, err
		}
		images = append(images, m)
		if next == 0 {
			return images, nil
		}
		if position += 4 * next; position >= s.Size() || !s.Seek(position) {
			return nil, invalid("position of the next image")
		}
	}
}

// check finds errors in the numbers.
//
// Parameters:
//   - left: the number of bytes after the header.
func (h *header) check(left int) error {
	switch {
	case h.Width == 0, h.Height == 0, h.Version > 2,
		h.Bits != 1 && h.Bits != 2 && h.Bits != 4 && h.Bits != 8 && h.Bits != 16,
		h.Method > methodRuns && h.Method != methodNone,
		h.Flags&flagCompressed != 0 && h.Method == methodNone,
		int(h.Stride)*8 < int(h.Width)*int(h.Bits):
		return invalid("header")
	}
	size := int(h.Stride) * int(h.Height)
	if h.Flags&flagCompressed != 0 {
		size /= 128 // A run has not more than 255 bytes in 2 bytes of the file.
	}
	if size > left {
		return invalid("size")
	}
	return nil
}

// decodeImage reads an image. The second result is the distance to the next image, in units of 4 bytes.
func decodeImage(s *format.Source, o *format.DecodeOptions) (*raster.Image, int, error) {
	var h header
	start := s.Next(headerSize)
	if start == nil {
		return nil, 0, invalid("header")
	}
	if _, err := binary.Decode(start, binary.BigEndian, &h); err != nil {
		return nil, 0, err
	}
	if err := h.check(s.Left()); err != nil {
		return nil, 0, err
	}
	var m *raster.Image
	var transparent raster.Color
	var paint func(y int, src []byte)
	var err error
	if h.Bits == 16 {
		m, transparent, paint, err = h.components(s, o)
	} else {
		m, transparent, paint, err = h.numbers(s, o)
	}
	if err != nil {
		return nil, 0, err
	}
	if m.Compression = raster.CompressionNone; h.Flags&flagCompressed != 0 {
		s.Big16() // This is the number of compressed bytes.
		if m.Compression = raster.CompressionRLE; h.Method == methodRows {
			m.Compression = raster.CompressionFax
		}
	}
	row := make([]byte, h.Stride)
	for y := range m.Height() {
		h.row(row, s, y == 0)
		if s.Short() {
			return nil, 0, invalid("pixels")
		}
		paint(y, row)
	}
	if h.Flags&flagTransparent != 0 {
		if m, err = colors.Hide(m, transparent, colors.MatchOptions{}); err != nil {
			return nil, 0, err
		}
	}
	return m, int(h.Next), nil
}

// components makes an image without a palette. The results are the image, its transparent color and the function that paints a row.
func (h *header) components(s *format.Source, o *format.DecodeOptions) (*raster.Image, raster.Color, func(int, []byte), error) {
	info := s.Next(colorSize)
	if info == nil {
		return nil, raster.Color{}, nil, invalid("header")
	}
	m, err := o.NewImage(int(h.Width), int(h.Height), raster.SRGB)
	// The precision of the calculation is 32 bits, as in ImageMagick.
	sample := func(v uint16, limit float32) float32 { return float32(raster.Max*float32(v)) / limit }
	transparent := raster.Color{Red: sample(uint16(info[5]), limitRed), Green: sample(uint16(info[6]), limitGreen),
		Blue: sample(uint16(info[7]), limitBlue), Alpha: raster.Max}
	return m, transparent, func(y int, src []byte) {
		for row := m.Row(y); len(row) > 0; row, src = row[3:], src[2:] {
			v := binary.BigEndian.Uint16(src)
			row[0], row[1], row[2] = sample(v>>11, limitRed), sample(v>>5&limitGreen, limitGreen), sample(v&limitBlue, limitBlue)
		}
	}, err
}

// numbers makes an image with a palette. The results are the image, its transparent color and the function that paints a row.
func (h *header) numbers(s *format.Source, o *format.DecodeOptions) (*raster.Image, raster.Color, func(int, []byte), error) {
	// fail returns the results for an error.
	fail := func(err error) (*raster.Image, raster.Color, func(int, []byte), error) {
		return nil, raster.Color{}, nil, err
	}
	palette, bits := indexed.Ramp(1<<h.Bits), int(h.Bits)
	last := len(palette) - 1 // The numbers in the file go from the last color to the first one.
	switch {
	case h.Bits == 8 && h.Flags&flagPalette != 0:
		count := int(s.Big16())
		data := s.Next(4 * count)
		if s.Short() || count > len(palette) {
			return fail(invalid("palette"))
		}
		for i := range count { // The first byte is the number of the color, and it has no function.
			c := &palette[last-i]
			c.Red, c.Green, c.Blue = raster.From8(data[4*i+1]), raster.From8(data[4*i+2]), raster.From8(data[4*i+3])
		}
	case h.Bits == 8:
		for i, c := range system {
			palette[last-i] = c
		}
	}
	if h.Flags&flagTransparent == 0 {
		h.Transparent = 0
	} else if int(h.Transparent) > last {
		return fail(invalid("number of the transparent color"))
	}
	m, painter, err := indexed.NewImage(o, int(h.Width), int(h.Height), palette)
	if err != nil {
		return fail(err)
	}
	m.Depth = 8
	numbers := make([]byte, m.Width())
	return m, palette[last-int(h.Transparent)], func(y int, src []byte) {
		indexed.Unpack(numbers, src, bits)
		for x := range numbers {
			numbers[x] = byte(last) - numbers[x]
		}
		indexed.Paint(painter, m.Row(y), numbers)
	}, nil
}

// row reads the bytes of a row.
//
// Parameters:
//   - dst: receives the bytes. Before the call, it has the bytes of the row before.
//   - s: the file. After the function, it tells if there are not sufficient data.
//   - isFirst: this is the first row.
func (h *header) row(dst []byte, s *format.Source, isFirst bool) {
	switch {
	case h.Flags&flagCompressed == 0:
		copy(dst, s.Next(len(dst)))
	case h.Method == methodRuns:
		for len(dst) > 0 && !s.Short() {
			count, _ := s.Byte()
			value, _ := s.Byte()
			run := dst[:min(int(count), len(dst))]
			for i := range run {
				run[i] = value
			}
			dst = dst[len(run):]
		}
	default:
		changed := byte(0)
		for i := range dst {
			if i%8 == 0 { // Each bit tells if the file has the next byte. The first row always has all bytes.
				changed, _ = s.Byte()
			}
			if isFirst || changed&(0x80>>(i%8)) != 0 {
				dst[i], _ = s.Byte()
			}
		}
	}
}

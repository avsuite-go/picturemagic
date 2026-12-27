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

// Changed: ported to Go from coders/pcx.c in ImageMagick 7.1.2-39.

package pcx

import (
	"encoding/binary"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/indexed"
	"github.com/avsuite-go/picturemagic/format/internal/rows"
	"github.com/avsuite-go/picturemagic/raster"
)

// decode reads the image of a PCX file. It is the function [format.Format.Decode].
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	m, err := decodeImage(s, o)
	if err != nil {
		return nil, err
	}
	return []*raster.Image{m}, nil
}

// decodeList reads all images of a DCX file. It is the function [format.Format.Decode].
func decodeList(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	if s.Little32() != listMark {
		return nil, invalid("header")
	}
	var positions []uint32
	for range maxImages {
		position := s.Little32()
		if position == 0 {
			break
		}
		positions = append(positions, position)
	}
	if s.Short() || len(positions) == 0 {
		return nil, invalid("positions of the images")
	}
	var images []*raster.Image
	for _, position := range positions[:min(len(positions), maxImages-1)] {
		if uint64(position) > uint64(s.Size()) || !s.Seek(int(position)) {
			return nil, invalid("position of an image")
		}
		m, err := decodeImage(s, o)
		if err != nil {
			return nil, err
		}
		images = append(images, m)
	}
	return images, nil
}

// check finds errors in the numbers.
//
// Parameters:
//   - size: the number of bytes in the file.
func (h *header) check(size int) error {
	switch {
	case h.Mark != mark, h.Right < h.Left, h.Bottom < h.Top,
		h.Bits != 1 && h.Bits != 2 && h.Bits != 4 && h.Bits != 8,
		h.Planes < 1, h.Planes > 6, h.Bits == 8 && (h.Planes == 2 || h.Planes > 4),
		int(h.Stride) < (h.width()*int(h.Bits)+7)/8:
		return invalid("header")
	case h.width()*h.height()/255 > size, h.size()/32+headerSize > size:
		return invalid("size")
	}
	return nil
}

// size returns the number of bytes of all rows and planes.
func (h *header) size() int { return h.height() * int(h.Stride) * int(h.Planes) }

// decodeImage reads one image. The source is at the start of its header.
func decodeImage(s *format.Source, o *format.DecodeOptions) (*raster.Image, error) {
	var h header
	start := s.Next(headerSize)
	if start == nil {
		return nil, invalid("header")
	}
	if _, err := binary.Decode(start, binary.LittleEndian, &h); err != nil {
		return nil, err
	}
	if err := h.check(s.Size()); err != nil {
		return nil, err
	}
	data := s.Next(s.Left())
	pixels, rest := data, []byte(nil)
	if h.Compressed != 0 {
		pixels, rest = expand(data, h.size())
	} else if len(data) >= h.size() {
		pixels, rest = data[:h.size()], data[h.size():]
	}
	if len(pixels) < h.size() {
		return nil, invalid("pixels")
	}
	var m *raster.Image
	var err error
	if h.Bits == 8 && h.Planes > 1 {
		m, err = h.components(o, pixels)
	} else {
		m, err = h.numbers(o, pixels, rest)
	}
	if err != nil {
		return nil, err
	}
	m.Depth = int(h.Bits)
	m.Page.X, m.Page.Y = int(h.Left), int(h.Top)
	m.Resolution = raster.Resolution{X: float64(h.ResolutionX), Y: float64(h.ResolutionY), Unit: raster.PixelsPerInch}
	return m, nil
}

// expand decompresses pixels. A byte with [runMark] tells how many times the next byte occurs. The results are the pixels and the
// data after them.
//
// Parameters:
//   - src: the compressed data. If they are not sufficient, the first result is too short.
//   - size: the necessary number of bytes.
func expand(src []byte, size int) (pixels, rest []byte) {
	dst := make([]byte, 0, size)
	for len(dst) < size && len(src) > 0 {
		value, count := src[0], 1
		src = src[1:]
		if value&runMark == runMark {
			if len(src) == 0 {
				break
			}
			value, count, src = src[0], int(value&^runMark), src[1:]
		}
		for range min(count, size-len(dst)) {
			dst = append(dst, value)
		}
	}
	return dst, src
}

// components reads an image with a plane for each component.
func (h *header) components(o *format.DecodeOptions, pixels []byte) (*raster.Image, error) {
	more := []raster.Channel{raster.Alpha}[:h.Planes-3]
	m, err := o.NewImage(h.width(), h.height(), raster.SRGB, more...)
	if err != nil {
		return nil, err
	}
	for y := range m.Height() {
		for plane := range int(h.Planes) {
			rows.ReadPlane(m, y, plane, pixels)
			pixels = pixels[h.Stride:]
		}
	}
	return m, nil
}

// numbers reads an image with color numbers.
//
// Parameters:
//   - o: the options.
//   - pixels: the bytes of the rows.
//   - rest: the data after the pixels. They can have a palette.
func (h *header) numbers(o *format.DecodeOptions, pixels, rest []byte) (*raster.Image, error) {
	palette, err := h.palette(rest)
	if err != nil {
		return nil, err
	}
	m, painter, err := indexed.NewImage(o, h.width(), h.height(), palette)
	if err != nil {
		return nil, err
	}
	numbers := make([]byte, m.Width())
	stride := int(h.Stride)
	for y := range m.Height() {
		if h.Planes == 1 {
			indexed.Unpack(numbers, pixels, int(h.Bits))
			if h.Bits == 1 { // As in ImageMagick, a pixel with the bit 1 is black, but only if there is one plane.
				for x := range numbers {
					numbers[x] ^= 1
				}
			}
			pixels = pixels[stride:]
		} else {
			// Each plane has one bit of the number. As in ImageMagick, the field for the number of bits has no function.
			clear(numbers)
			for plane := range int(h.Planes) {
				for x := range numbers {
					numbers[x] |= pixels[x/8] >> (7 - x%8) & 1 << plane
				}
				pixels = pixels[stride:]
			}
		}
		if !indexed.Paint(painter, m.Row(y), numbers) {
			return nil, invalid("number of a color")
		}
	}
	return m, nil
}

// palette returns the colors of an image with color numbers.
//
// Parameters:
//   - rest: the data after the pixels. The first byte is a mark, and then the colors follow.
func (h *header) palette(rest []byte) ([]raster.Color, error) {
	bits := int(h.Bits) * int(h.Planes)
	if bits == 1 {
		return indexed.Ramp(2), nil
	}
	count := oldPalette
	if h.Version == 3 || h.Version == newest {
		count = 1 << min(bits, 8)
	}
	if h.Version != newest || count <= oldPalette {
		return indexed.Bytes(h.Palette[:], count), nil
	}
	if len(rest) < 1+3*count {
		return nil, invalid("palette")
	}
	return indexed.Bytes(rest[1:], count), nil
}

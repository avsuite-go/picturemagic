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

// Changed: ported to Go from coders/tim2.c in ImageMagick 7.1.2-39.

// Package tim2 reads the images of games for the PlayStation 2.
//
// As in ImageMagick, a file must have only one image without smaller copies.
package tim2

import (
	"fmt"
	"slices"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/indexed"
	"github.com/avsuite-go/picturemagic/raster"
)

func init() {
	format.Register(&format.Format{Name: "TM2", Module: "TIM2", Description: "PS2 TIM2", Decode: decode})
}

const (
	signature  = "TIM2"
	version    = 4
	headerSize = 48 // The number of bytes of the header of an image.
	block      = 8  // The number of colors in a block of the palette.
)

// These tables have the number of bits of a color in the palette and of a pixel, for each type. The value 0 is not correct.
var (
	paletteBits = [16]int{1: 16, 2: 24, 3: 32}
	pixelBits   = [256]int{1: 16, 2: 24, 3: 32, 4: 4, 5: 8}
)

// corrupt returns the error for a file with incorrect data.
func corrupt(text string) error { return fmt.Errorf("%s: %w", text, format.ErrCorrupt) }

// unsupported returns the error for a file that ImageMagick also does not read.
func unsupported(text string) error { return fmt.Errorf("%s: %w", text, format.ErrUnsupported) }

// header describes an image.
type header struct {
	paletteSize   int  // The number of bytes of the palette.
	colors        int  // The number of colors in the palette.
	paletteBits   int  // The number of bits of a color in the palette, or 0 if there is no palette.
	bits          int  // The number of bits of a pixel.
	mode          byte // The high four bits of the type of the palette.
	width, height int
}

// decode reads the image. It is the function [format.Format.Decode].
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	if string(s.Next(len(signature))) != signature {
		return nil, corrupt("the signature")
	}
	if v, _ := s.Byte(); v != version {
		return nil, unsupported("the version")
	}
	kind, _ := s.Byte()
	count := s.Little16()
	s.Next(8)
	if kind > 0 {
		s.Next(112)
	}
	if s.Short() {
		return nil, corrupt("the end of the file is missing")
	}
	if count != 1 {
		return nil, unsupported("the number of images")
	}
	h, err := readHeader(s)
	if err != nil {
		return nil, err
	}
	m, err := h.image(s, o)
	if err != nil {
		return nil, err
	}
	return []*raster.Image{m}, nil
}

// readHeader reads the header of the image.
func readHeader(s *format.Source) (*header, error) {
	h := &header{}
	s.Next(4)
	paletteSize, imageSize := s.Little32(), s.Little32()
	size := int(s.Little16())
	h.paletteSize, h.colors = int(paletteSize), max(int(s.Little16()), 1)
	s.Next(1)
	mipmaps, _ := s.Byte()
	palette, _ := s.Byte()
	pixel, _ := s.Byte()
	h.width, h.height = int(s.Little16()), int(s.Little16())
	s.Next(24) // The registers of the graphics processor.
	h.paletteBits, h.bits, h.mode = paletteBits[palette&15], pixelBits[pixel], palette>>4
	switch {
	case mipmaps != 1:
		return nil, unsupported("the number of images")
	case size < headerSize || h.bits == 0 || palette != 0 && h.paletteBits == 0:
		return nil, corrupt("the header")
	case int64(paletteSize) > int64(s.Size()) || int64(imageSize) > int64(s.Size()):
		return nil, corrupt("the end of the file is missing")
	case (h.paletteBits != 0) != (h.bits <= 8):
		return nil, corrupt("the type of the pixels")
	}
	s.Next(size - headerSize) // The data of the user.
	if s.Short() {
		return nil, corrupt("the end of the file is missing")
	}
	return h, nil
}

// image reads the pixels.
//
// Parameters:
//   - s: the file, after the header.
//   - o: the options.
func (h *header) image(s *format.Source, o *format.DecodeOptions) (*raster.Image, error) {
	stride := (h.width*h.bits + 7) / 8
	data := s.Next(stride * h.height)
	if data == nil {
		return nil, corrupt("the end of the file is missing")
	}
	depth := h.bits
	var more []raster.Channel
	if h.paletteBits != 0 {
		depth = h.paletteBits
		more = append(more, raster.Index)
	}
	if depth != 24 {
		more = append([]raster.Channel{raster.Alpha}, more...)
	}
	m, err := o.NewImage(h.width, h.height, raster.SRGB, more...)
	if err != nil {
		return nil, err
	}
	m.Depth = depth
	if h.paletteBits != 0 {
		return m, h.paint(m, s, data, stride)
	}
	for y := range h.height {
		row, line := m.Row(y), data[y*stride:]
		for n := len(m.Channels()); len(row) > 0; row, line = row[n:], line[depth/8:] {
			c := color(line, depth)
			row[0], row[1], row[2] = c.Red, c.Green, c.Blue
			if n > 3 {
				row[3] = c.Alpha
			}
		}
	}
	return m, nil
}

// paint reads the palette, and writes the pixels of an image with color numbers.
//
// Parameters:
//   - m: the image.
//   - s: the file, after the pixels.
//   - data: the pixels.
//   - stride: the number of bytes of a row.
func (h *header) paint(m *raster.Image, s *format.Source, data []byte, stride int) error {
	size := h.paletteBits / 8
	colors := s.Next(max(h.paletteSize, size*h.colors))
	if colors == nil {
		return corrupt("the end of the file is missing")
	}
	if h.mode > 1 {
		return corrupt("the type of the palette")
	}
	m.Palette = make([]raster.Color, h.colors)
	for i := range m.Palette {
		m.Palette[i] = color(colors[i*size:], h.paletteBits)
	}
	if h.mode == 0 { // The second and the third block of each four blocks are exchanged.
		for page := m.Palette; len(page) >= 4*block; page = page[4*block:] {
			second := slices.Clone(page[block : 2*block])
			copy(page[block:], page[2*block:3*block])
			copy(page[2*block:], second)
		}
	}
	painter, numbers := indexed.NewPainter(m, m.Palette), make([]byte, h.width)
	for y := range h.height {
		line := data[y*stride:]
		if h.bits == 8 {
			copy(numbers, line)
		} else {
			for i := range numbers {
				numbers[i] = line[i/2] >> (i % 2 * 4) & 15
			}
		}
		indexed.Paint(painter, m.Row(y), numbers)
	}
	return nil
}

// color reads a color.
//
// Parameters:
//   - data: the bytes. The first byte has the low bits.
//   - bits: the number of bits: 16, 24 or 32.
func color(data []byte, bits int) raster.Color {
	if bits == 16 {
		v := uint16(data[0]) | uint16(data[1])<<8
		scale := func(shift int) float32 { return raster.From8(uint8(v >> shift & 31 << 3)) }
		return raster.Color{Red: scale(0), Green: scale(5), Blue: scale(10), Alpha: float32(v>>15) * raster.Max}
	}
	c := raster.Color{Red: raster.From8(data[0]), Green: raster.From8(data[1]), Blue: raster.From8(data[2]), Alpha: raster.Max}
	if bits == 32 {
		c.Alpha = raster.From8(uint8(min(2*int(data[3]), 255))) // The value 128 is for an opaque pixel.
	}
	return c
}

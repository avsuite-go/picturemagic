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

// Changed: ported to Go from coders/icon.c in ImageMagick 7.1.2-39.

package ico

import (
	"cmp"
	"encoding/binary"
	"math"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/dib"
	"github.com/avsuite-go/picturemagic/format/internal/indexed"
	"github.com/avsuite-go/picturemagic/raster"
)

// entry is the information about an image in the list at the start of a file.
type entry struct {
	width, height int // The value 0 is for 256 or more pixels.
	size, offset  int // The place of the image in the file.
}

// decode reads all images of a file. It is the function [format.Format.Decode].
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	data := s.Next(s.Left())
	s = format.NewSource(data)
	reserved := s.Little16()
	switch reserved {
	case 0x0001, 0x0101, 0x0201:
		return decodeOld(s, o)
	}
	kind, count := s.Little16(), int(s.Little16())
	if reserved != 0 || kind != 1 && kind != 2 || count == 0 || count > maxImages {
		return nil, invalid("start of the file")
	}
	entries := make([]entry, count)
	for i := range entries {
		b := s.Next(entrySize)
		if b == nil {
			return nil, invalid("list of the images")
		}
		size, offset := binary.LittleEndian.Uint32(b[8:]), binary.LittleEndian.Uint32(b[12:])
		entries[i] = entry{int(b[0]), int(b[1]), int(size), int(offset)}
		if entries[i].size > len(data) {
			return nil, invalid("size of an image")
		}
	}
	var images []*raster.Image
	for _, e := range entries {
		found, err := e.image(data[min(e.offset, len(data)):], o)
		if err != nil {
			return nil, err
		}
		images = append(images, found...)
	}
	return images, nil
}

// image reads one image. The result can have more than one image only if the image is a PNG file.
//
// Parameters:
//   - data: the file from the start of the image. It can contain other images after this image.
//   - o: the options.
func (e *entry) image(data []byte, o *format.DecodeOptions) ([]*raster.Image, error) {
	if len(data) < directorySize+10 {
		return nil, invalid("header of an image")
	}
	// ImageMagick looks for the name of the first PNG chunk, thus it accepts a damaged PNG signature.
	if string(data[12:16]) == "IHDR" || string(data[:4]) == "\x89PNG" {
		if e.size < 16 || e.size > len(data) {
			return nil, invalid("size of an image")
		}
		f, err := png("PNG")
		if err != nil {
			return nil, err
		}
		return f.Read(append([]byte("\x89PNG\r\n\x1a\n\x00\x00\x00\x0d"), data[12:e.size]...), o)
	}
	m, err := e.bitmap(format.NewSource(data), o)
	return []*raster.Image{m}, err
}

// bitmap reads an image that is a bitmap with a transparency mask.
//
// Parameters:
//   - s: the source at the start of the header.
//   - o: the options.
func (e *entry) bitmap(s *format.Source, o *format.DecodeOptions) (*raster.Image, error) {
	s.Next(4)
	// The height includes the mask.
	width, height := int(int32(s.Little32())), int(int32(s.Little32()))/2
	s.Next(2)
	bits := int(s.Little16())
	s.Next(16)
	colors := int(s.Little32())
	s.Next(4)
	switch bits {
	case 1, 4, 8, 16, 24, 32:
	default:
		return nil, invalid("number of bits")
	}
	width, height = cmp.Or(width, e.width, 256), cmp.Or(height, e.height, 256)
	if s.Short() || width < 0 || height < 0 {
		return nil, invalid("size of an image")
	}
	if bits <= 16 && (colors == 0 || colors > 256) {
		colors = 1 << bits
	}
	table := s.Next(4 * colors)
	stride, maskStride := dib.Stride(width, bits), dib.Stride(width, 1)
	if bits == 32 {
		maskStride = 0 // The alpha channel replaces the mask.
	}
	if table == nil && colors != 0 || height > s.Left()/(stride+maskStride) {
		return nil, invalid("some pixels are missing")
	}
	m, err := o.NewImage(width, height, raster.SRGB, raster.Alpha)
	if err != nil {
		return nil, err
	}
	if m.Depth = bits; bits > 16 {
		m.Depth = 8
	}
	read := reader(m, table, bits)
	for y := range height {
		read(height-1-y, s.Next(stride))
	}
	if bits != 32 {
		for y := range height {
			dib.ReadMask(m, height-1-y, s.Next(maskStride))
		}
	}
	return m, nil
}

// reader returns a function that reads one row. ImageMagick accepts color numbers that are too high, and uses the color 0 for them.
//
// Parameters:
//   - m: the image that receives the samples.
//   - table: the bytes of the palette. An image with 24 or 32 bits does not use them.
//   - bits: the number of bits of a pixel.
func reader(m *raster.Image, table []byte, bits int) func(y int, src []byte) {
	if bits > 16 {
		return func(y int, src []byte) { dib.ReadColors(m, y, src, bits/8) }
	}
	painter := indexed.NewPainter(m, dib.Palette(table, 4))
	if bits == 16 {
		numbers := make([]uint16, m.Width())
		return func(y int, src []byte) {
			for x := range numbers {
				numbers[x] = binary.LittleEndian.Uint16(src[2*x:])
			}
			indexed.Paint(painter, m.Row(y), numbers)
		}
	}
	numbers := make([]byte, m.Width())
	return func(y int, src []byte) {
		indexed.Unpack(numbers, src, bits)
		indexed.Paint(painter, m.Row(y), numbers)
	}
}

// decodeOld reads an icon of Windows 1. It has two masks: the first one makes pixels transparent, and the second one makes the
// other pixels white.
//
// Parameters:
//   - s: the source after the first two bytes.
//   - o: the options.
func decodeOld(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	s.Next(4)
	width, height := int(s.Little16()), int(s.Little16())
	s.Next(4)
	if width != 32 && width != 64 || height != 32 && height != 64 {
		return nil, invalid("size of the image")
	}
	transparent := s.Next(width / 8 * height)
	white := s.Next(width / 8 * height)
	if white == nil {
		return nil, invalid("some pixels are missing")
	}
	m, err := o.NewImage(width, height, raster.SRGB, raster.Alpha, raster.Index)
	if err != nil {
		return nil, err
	}
	const half = math.MaxUint16 / 2.0
	m.Palette = []raster.Color{{Alpha: raster.Max}, {Red: half, Green: half, Blue: half}, raster.White}
	painter, numbers := indexed.NewPainter(m, m.Palette), make([]byte, width)
	for y := range height {
		for x := range numbers {
			i, shift := (y*width+x)/8, 7-x%8
			numbers[x] = white[i] >> shift & 1 * 2
			if transparent[i]>>shift&1 != 0 {
				numbers[x] = 1
			}
		}
		indexed.Paint(painter, m.Row(y), numbers)
	}
	return []*raster.Image{m}, nil
}

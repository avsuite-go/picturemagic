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

// Changed: ported to Go from coders/sun.c in ImageMagick 7.1.2-39.

// Package sun reads and writes the raster files of the computers of Sun. A file can have several images, one after the other.
package sun

import (
	"encoding/binary"
	"fmt"
	"io"
	"math"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/indexed"
	"github.com/avsuite-go/picturemagic/format/internal/rows"
	"github.com/avsuite-go/picturemagic/raster"
)

// init registers the names. Only one of them can recognize a file, as in ImageMagick.
func init() {
	ras := format.Format{Name: "RAS", Module: "SUN", Description: "SUN Rasterfile", Decode: decode, Encode: encode}
	sun := ras
	sun.Name, ras.Detect = "SUN", isSun
	format.Register(&ras, &sun)
}

// mark is the first number of each image in a file.
const mark = 0x59a66a95

// headerSize is the number of bytes before the palette.
const headerSize = 32

// These are the types of files.
const (
	typeStandard = 1
	typeRuns     = 2 // The pixels are compressed.
	typeRGB      = 3 // The first component of a pixel is red, and not blue.
)

// These are the types of palettes.
const (
	mapNone   = 0
	mapPlanes = 1 // First the red bytes of all colors, then the green bytes, then the blue bytes.
	mapRaw    = 2 // The data have no meaning for this format.
)

// escape is the byte before the length of a run.
const escape = 0x80

// isSun tells if a file has this format.
func isSun(start []byte) bool { return len(start) >= 4 && binary.BigEndian.Uint32(start) == mark }

// invalid returns the error for a damaged part of a file.
func invalid(part string) error { return fmt.Errorf("%s: %w", part, format.ErrCorrupt) }

// header has the numbers at the start of an image.
type header struct{ Mark, Width, Height, Depth, Length, Type, MapType, MapLength uint32 }

// stride returns the number of bytes of a row, without the byte that makes the number even.
func (h *header) stride() int { return (int(h.Width)*int(h.Depth) + 7) / 8 }

// check finds errors in the numbers.
//
// Parameters:
//   - size: the number of bytes in the file.
func (h *header) check(size int) error {
	switch {
	case h.Mark != mark, h.Width == 0, h.Height == 0, h.Length == 0, int64(h.Length) > int64(size),
		h.Type < typeStandard, h.Type > typeRGB,
		h.Depth != 1 && h.Depth != 8 && h.Depth != 24 && h.Depth != 32,
		h.MapType > mapRaw, (h.MapType == mapNone) != (h.MapLength == 0), h.MapType == mapPlanes && h.Depth >= 24:
		return invalid("header")
	}
	bits := uint64(h.Width) * uint64(h.Height)
	if bits > math.MaxInt64/64 {
		return invalid("size")
	}
	bits *= uint64(h.Depth)
	// A run has not more than 256 bytes in 3 bytes of the file.
	if h.Type != typeRuns && bits > 8*uint64(h.Length) || h.Type == typeRuns && bits/8 > 128*uint64(h.Length) {
		return invalid("size")
	}
	return nil
}

// decode reads all images. It is the function [format.Format.Decode].
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	var images []*raster.Image
	for start := s.Next(headerSize); ; start = s.Next(headerSize) {
		// Other bytes after an image are the end.
		if start == nil || len(images) > 0 && !isSun(start) {
			break
		}
		var h header
		if _, err := binary.Decode(start, binary.BigEndian, &h); err != nil {
			return nil, err
		}
		if err := h.check(s.Size()); err != nil {
			return nil, err
		}
		m, err := h.image(s, o)
		if err != nil {
			return nil, err
		}
		images = append(images, m)
	}
	if len(images) == 0 {
		return nil, invalid("header")
	}
	return images, nil
}

// palette reads the colors of an image. The result is empty if the pixels have components and not color numbers.
func (h *header) palette(s *format.Source) ([]raster.Color, error) {
	data := s.Next(int(h.MapLength))
	if s.Short() {
		return nil, invalid("palette")
	}
	if h.Depth >= 24 {
		return nil, nil
	}
	count := 1 << h.Depth
	switch h.MapType {
	case mapPlanes:
		count = len(data) / 3
	case mapRaw:
		count = len(data)
	}
	if count == 0 || count > indexed.MaxColors {
		return nil, invalid("palette")
	}
	palette := indexed.Ramp(count)
	if h.MapType == mapPlanes {
		for i := range palette {
			palette[i].Red = raster.From8(data[i])
			palette[i].Green = raster.From8(data[count+i])
			palette[i].Blue = raster.From8(data[2*count+i])
		}
	}
	return palette, nil
}

// pixels reads the bytes of all rows. The result has the necessary number of bytes. If the file has fewer, the others are 0.
func (h *header) pixels(s *format.Source) ([]byte, error) {
	data := s.Next(int(h.Length))
	if data == nil {
		return nil, invalid("pixels")
	}
	size := int(h.Height) * h.stride()
	if h.Depth == 1 {
		size = int(h.Height) * ((int(h.Width) + 15) / 8)
	}
	full := size + int(h.Height)
	if h.Type == typeRuns {
		data = expand(data, size, full)
	}
	if data == nil || len(data) > full {
		return nil, invalid("pixels")
	}
	if len(data) < full {
		data = append(data, make([]byte, full-len(data))...)
	}
	return data, nil
}

// expand decompresses pixels. The byte [escape] is before the length of a run and its value. The result is nil if there are not
// sufficient data.
//
// Parameters:
//   - src: the compressed bytes.
//   - size: the necessary number of bytes. The function ignores the data after them.
//   - capacity: the capacity of the result.
func expand(src []byte, size, capacity int) []byte {
	dst := make([]byte, 0, capacity)
	for len(dst) < size {
		if len(src) == 0 {
			return nil
		}
		value, count := src[0], 1
		src = src[1:]
		if value == escape {
			if len(src) == 0 {
				return nil
			}
			// The length 0 is the byte itself. In other cases, the length is one less than the number of bytes.
			count, src = int(src[0])+1, src[1:]
			if count > 1 {
				if len(src) == 0 {
					return nil
				}
				value, src = src[0], src[1:]
			}
		}
		for range min(count, size-len(dst)) {
			dst = append(dst, value)
		}
	}
	return dst
}

// image reads the palette and the pixels of an image.
func (h *header) image(s *format.Source, o *format.DecodeOptions) (*raster.Image, error) {
	palette, err := h.palette(s)
	if err != nil {
		return nil, err
	}
	data, err := h.pixels(s)
	if err != nil {
		return nil, err
	}
	stride := h.stride() + h.stride()%2
	// row returns the bytes of a row. In a damaged file, the data can be too short for the last rows.
	row := func(y int) []byte { return data[y*stride:] }
	if int(h.Height)*stride > len(data) {
		return nil, invalid("size")
	}
	if palette != nil {
		return h.numbers(o, palette, row)
	}
	order := rows.BGR
	if h.Type == typeRGB {
		order = rows.RGB
	}
	var more []raster.Channel
	if h.Depth == 32 {
		order, more = "A"+order, []raster.Channel{raster.Alpha}
	}
	m, err := o.NewImage(int(h.Width), int(h.Height), raster.SRGB, more...)
	if err != nil {
		return nil, err
	}
	m.Depth = 16
	for y := range m.Height() {
		order.Read(m, y, row(y))
	}
	return m, nil
}

// numbers reads an image with color numbers.
//
// Parameters:
//   - o: the options.
//   - palette: the colors.
//   - row: returns the bytes of a row.
func (h *header) numbers(o *format.DecodeOptions, palette []raster.Color, row func(y int) []byte) (*raster.Image, error) {
	m, painter, err := indexed.NewImage(o, int(h.Width), int(h.Height), palette)
	if err != nil {
		return nil, err
	}
	m.Depth = int(h.Depth)
	numbers := make([]byte, m.Width())
	for y := range m.Height() {
		indexed.Unpack(numbers, row(y), m.Depth)
		if m.Depth == 1 {
			for x := range numbers {
				numbers[x] ^= 1 // The bit 1 is the color 0.
			}
		}
		if !indexed.Paint(painter, m.Row(y), numbers) {
			return nil, invalid("number of a color")
		}
	}
	return m, nil
}

// encode writes all images to one file. It is the function [format.Format.Encode].
func encode(w io.Writer, images []*raster.Image, _ *format.EncodeOptions) error {
	for _, m := range images {
		m, err := rows.Color(m)
		if err != nil {
			return err
		}
		if int64(m.Width()) > math.MaxUint32/4/int64(m.Height()+1) {
			return format.ErrLimit
		}
		if err := encodeImage(w, m); err != nil {
			return err
		}
	}
	return nil
}

// encodeImage writes one image. The function selects the smallest type that has all colors.
func encodeImage(w io.Writer, m *raster.Image) error {
	h := header{Mark: mark, Width: uint32(m.Width()), Height: uint32(m.Height()), Type: typeStandard, Depth: 8}
	pack := func(row []byte, y int) { indexed.Numbers(row[:m.Width()], m, y) }
	var palette []byte
	switch {
	case m.Has(raster.Alpha):
		h.Type, h.Depth = typeRGB, 32
		pack = func(row []byte, y int) { rows.ARGB.Write(row, m, y) }
	case !indexed.Has(m, 256):
		h.Type, h.Depth = typeRGB, 24
		pack = func(row []byte, y int) { rows.RGB.Write(row, m, y) }
	case rows.IsBlackWhite(m):
		h.Depth = 1
		pack = func(row []byte, y int) { rows.Bits(row, m, y, true) }
	default:
		count := len(m.Palette)
		palette = make([]byte, 3*count)
		for i, c := range m.Palette {
			palette[i], palette[count+i], palette[2*count+i] = raster.To8(c.Red), raster.To8(c.Green), raster.To8(c.Blue)
		}
		h.MapType, h.MapLength = mapPlanes, uint32(len(palette))
	}
	stride := h.stride()
	h.Length = uint32(m.Height() * stride)
	// ImageMagick examines the number of all bytes, and not that of a row, before it adds the additional byte of each row.
	if h.Depth >= 24 && h.Length%2 != 0 || h.Depth < 24 && stride%2 != 0 {
		h.Length += h.Height
	}
	row := make([]byte, stride+stride%2)
	start, err := binary.Append(make([]byte, 0, headerSize+len(palette)), binary.BigEndian, h)
	if err != nil {
		return err
	}
	if _, err := w.Write(append(start, palette...)); err != nil {
		return err
	}
	for y := range m.Height() {
		pack(row, y)
		if _, err := w.Write(row); err != nil {
			return err
		}
	}
	return nil
}

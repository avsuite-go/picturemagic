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

// Changed: ported to Go from coders/tga.c in ImageMagick 7.1.2-39.

package tga

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"slices"
	"strings"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/indexed"
	"github.com/avsuite-go/picturemagic/format/internal/rows"
	"github.com/avsuite-go/picturemagic/raster"
)

// check finds errors in the numbers.
func (h *header) check() error {
	switch {
	case h.kind() < typeNumbers, h.kind() > typeGray, h.Width == 0, h.Height == 0,
		h.kind() == typeNumbers && (h.HasPalette == 0 || h.PaletteCount == 0),
		h.Bits == 0, h.Bits > 16 && h.Bits != 24 && h.Bits != 32:
		return invalid("header")
	case h.kind() == typeNumbers && h.Bits > 16:
		return fmt.Errorf("a palette with %d bits: %w", h.Bits, format.ErrUnsupported)
	}
	return nil
}

// bytesPerPixel returns the number of bytes of a pixel. In an image with 1 bit, it is the number of bytes after [reader.row].
func (h *header) bytesPerPixel() int { return bytesOf(h.Bits) }

// bytesOf returns the number of bytes of a color. An unusual number of bits is the same as 8 bits.
func bytesOf(bits uint8) int {
	switch bits {
	case 15, 16:
		return 2
	case 24:
		return 3
	case 32:
		return 4
	}
	return 1
}

// decode reads the image. It is the function [format.Format.Decode].
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	var h header
	start := s.Next(headerSize)
	if start == nil {
		return nil, invalid("header")
	}
	if _, err := binary.Decode(start, binary.LittleEndian, &h); err != nil {
		return nil, err
	}
	if err := h.check(); err != nil {
		return nil, err
	}
	comment := s.Next(int(h.Comment))
	count, size := int(h.Width)*int(h.Height), 0
	switch {
	case h.Type&typeRuns != 0:
		size = count / 128
	case h.Bits == 1:
		size = int(h.Height) * ((int(h.Width) + 7) / 8)
	default:
		size = count * h.bytesPerPixel()
	}
	if s.Short() || size > s.Left() {
		return nil, invalid("size")
	}
	// The end of the file can tell that the image has no alpha.
	var properties raster.Properties
	if h.Comment > 0 {
		properties.Set("comment", text(comment))
	}
	alpha := h.kind() != typeGray && (h.Attributes&bitsAlpha != 0 || h.Bits == 32 || h.PaletteBits == 32)
	if !readExtension(*s, &properties) {
		alpha = false
	}
	m, paint, err := h.newImage(s, o, alpha)
	if err != nil {
		return nil, err
	}
	m.Properties = properties
	if err := h.pixels(s, m, paint, format.Enabled(&o.Defines, "tga:preserve-orientation")); err != nil {
		return nil, err
	}
	return []*raster.Image{m}, nil
}

// text returns the bytes before the first byte 0.
func text(data []byte) string {
	data, _, _ = bytes.Cut(data, []byte{0})
	return string(data)
}

// readExtension reads the additional data that some files have. The result is false if they tell that the image has no alpha.
//
// Parameters:
//   - s: a copy of the source. The function goes to other positions.
//   - properties: receives the texts.
func readExtension(s format.Source, properties *raster.Properties) bool {
	if s.Size() < footerSize+headerSize || !s.Seek(s.Size()-footerSize) {
		return true
	}
	position := s.Little32()
	s.Little32()
	name := string(s.Next(len(footer)))
	if zero, _ := s.Byte(); zero != 0 || !strings.EqualFold(name, footer) || position <= 3 || int64(position) > int64(s.Size()) {
		return true
	}
	s.Seek(int(position))
	if s.Little16() != extension {
		return true
	}
	for _, part := range []struct {
		name       string
		size, skip int // The number of bytes of the text, and of the numbers after it.
	}{{"tga:author", 41, 0}, {"tga:comment", 324, 59}, {"tga:software", 41, 27}} {
		if data := s.Next(part.size); data != nil {
			properties.Set(part.name, text(data))
		}
		s.Next(part.skip)
	}
	alpha, found := s.Byte()
	return !found || alpha == 3
}

// newImage reads the palette, makes the image and returns the function that paints the bytes of a row.
//
// Parameters:
//   - s: the source at the start of the palette.
//   - o: the options.
//   - alpha: the image has an alpha channel.
func (h *header) newImage(s *format.Source, o *format.DecodeOptions, alpha bool) (*raster.Image, func(y int, src []byte), error) {
	width, height := int(h.Width), int(h.Height)
	var more []raster.Channel
	if alpha {
		more = []raster.Channel{raster.Alpha}
	}
	space, depthBits := raster.SRGB, h.Bits
	if h.kind() == typeGray {
		space = raster.GRAY
	}
	var palette []raster.Color
	switch {
	case h.kind() == typeNumbers:
		depthBits = h.PaletteBits
		var err error
		if palette, err = h.palette(s); err != nil {
			return nil, nil, err
		}
	case h.HasPalette != 0: // ImageMagick ignores a palette that has no function.
		s.Next(int(h.PaletteCount) * ((int(h.PaletteBits) + 7) / 8))
		if s.Short() {
			return nil, nil, invalid("palette")
		}
	}
	if h.kind() == typeNumbers {
		more = append(more, raster.Index)
	}
	m, err := o.NewImage(width, height, space, more...)
	if err != nil {
		return nil, nil, err
	}
	m.Palette = palette
	m.Depth, m.Compression = 8, raster.CompressionNone
	if depthBits > 8 && depthBits <= 16 {
		m.Depth = 5
	}
	if h.Type&typeRuns != 0 {
		m.Compression = raster.CompressionRLE
	}
	m.Page.X, m.Page.Y = int(h.X), int(h.Y)
	return m, h.painter(m), nil
}

// palette reads the colors. The colors before the first color of the file are black.
func (h *header) palette(s *format.Source) ([]raster.Color, error) {
	size := bytesOf(h.PaletteBits)
	data := s.Next(int(h.PaletteCount) * size)
	if data == nil {
		return nil, invalid("palette")
	}
	palette := make([]raster.Color, int(h.PaletteStart)+int(h.PaletteCount))
	for i := range palette {
		palette[i].Alpha = raster.Max
	}
	if len(palette) > indexed.MaxColors {
		return nil, format.ErrLimit
	}
	for i := range palette[h.PaletteStart:] {
		c, src := &palette[int(h.PaletteStart)+i], data[i*size:][:size]
		switch size {
		case 1:
			c.Red = raster.From8(src[0])
			c.Green, c.Blue = c.Red, c.Red
			continue
		case 2:
			c.Red, c.Green, c.Blue = color5(binary.LittleEndian.Uint16(src))
			continue
		case 4:
			c.Alpha = raster.From8(src[3])
		}
		c.Blue, c.Green, c.Red = raster.From8(src[0]), raster.From8(src[1]), raster.From8(src[2])
	}
	return palette, nil
}

// painter returns the function that changes the bytes of a row to samples. Numbers that are too high select the color 0.
func (h *header) painter(m *raster.Image) func(y int, src []byte) {
	size := h.bytesPerPixel()
	palette := m.Palette
	if h.kind() != typeNumbers {
		if size == 2 {
			return func(y int, src []byte) { paint5(m, y, src) }
		}
		if size > 2 {
			return func(y int, src []byte) { rows.Order("BGRA"[:size]).Read(m, y, src) }
		}
		if palette = indexed.Ramp(256); h.Bits == 1 {
			palette = indexed.Ramp(2)
		}
	}
	painter := indexed.NewPainter(m, palette)
	if size == 1 {
		return func(y int, src []byte) { indexed.Paint(painter, m.Row(y), src) }
	}
	numbers := make([]uint16, m.Width())
	return func(y int, src []byte) {
		for x := range numbers {
			numbers[x] = binary.LittleEndian.Uint16(src[2*x:])
		}
		indexed.Paint(painter, m.Row(y), numbers)
	}
}

// paint5 changes the pixels of a row from 15 or 16 bits to samples.
func paint5(m *raster.Image, y int, src []byte) {
	row, n := m.Row(y), len(m.Channels())
	r, g, b := m.ColorOffsets()
	alpha := m.Offset(raster.Alpha)
	for ; len(row) >= n; row, src = row[n:], src[2:] {
		v := binary.LittleEndian.Uint16(src)
		row[r], row[g], row[b] = color5(v)
		if m.Space.IsGray() {
			row[b] = raster.FromRange(uint64(v&limit5), limit5) // As in ImageMagick, blue is the gray value.
		}
		if alpha >= 0 {
			row[alpha] = 0
			if v&0x8000 != 0 {
				row[alpha] = raster.Max
			}
		}
	}
}

// pixels reads all rows and puts them in the usual order.
//
// Parameters:
//   - s: the source at the first pixel.
//   - m: the image.
//   - paint: changes the bytes of a row to samples.
//   - keep: do not change the order. Then the field [raster.Metadata.Orientation] tells the order.
func (h *header) pixels(s *format.Source, m *raster.Image, paint func(y int, src []byte), keep bool) error {
	orientation := orientations[h.Attributes>>4&3]
	right, bottom := h.Attributes&bitRight != 0, h.Attributes&bitTop == 0
	m.Orientation = raster.TopLeft
	if keep {
		m.Orientation, right, bottom = orientation, false, false
	}
	step := 1
	if h.Attributes&bitsInterlace == interlace {
		step = 2
	}
	size := h.bytesPerPixel()
	r := reader{data: s.Next(s.Left()), size: size, bits: h.Bits == 1, compressed: h.Type&typeRuns != 0}
	row := make([]byte, size*m.Width())
	n := len(m.Channels())
	for first := range step {
		for y := first; y < m.Height(); y += step {
			if !r.row(row) {
				return invalid("pixels")
			}
			at := y
			if bottom {
				at = m.Height() - 1 - y
			}
			paint(at, row)
			if right {
				samples := m.Row(at)
				slices.Reverse(samples) // This also changes the order of the samples in each pixel.
				for ; len(samples) > 0; samples = samples[n:] {
					slices.Reverse(samples[:n])
				}
			}
		}
	}
	return nil
}

// reader reads the bytes of the pixels.
type reader struct {
	data       []byte // The data that the reader did not read.
	size       int    // The number of bytes of a pixel.
	bits       bool   // A pixel has 1 bit in the file. Then the function row gives a byte for each pixel.
	compressed bool

	left   int     // The number of pixels in the current part of the compressed data. It can continue in the next row.
	repeat bool    // The current part has only one pixel in the data.
	value  [4]byte // The bytes of this pixel.
	last   byte    // The last byte with bits. The highest bit is for the last pixel.
}

// row reads the pixels of a row. The result is false if there are not sufficient data.
func (r *reader) row(dst []byte) bool {
	width := len(dst) / r.size
	for x := 0; x < width; {
		count := width - x
		isFirst := false
		if r.compressed {
			if r.left == 0 {
				if len(r.data) == 0 {
					return false
				}
				r.left, r.repeat, isFirst = int(r.data[0]&0x7f)+1, r.data[0]&0x80 != 0, true
				r.data = r.data[1:]
			}
			count = min(count, r.left)
			r.left -= count
		}
		part := dst[x*r.size:][:count*r.size]
		if !r.repeat {
			if !r.read(part, x) {
				return false
			}
		} else {
			if isFirst && !r.read(r.value[:r.size], x) {
				return false
			}
			for i := 0; i < len(part); i += r.size {
				copy(part[i:], r.value[:r.size])
			}
		}
		x += count
	}
	return true
}

// read reads adjacent pixels from the data. The result is false if there are not sufficient data.
//
// Parameters:
//   - dst: receives the bytes of the pixels.
//   - x: the position of the first pixel in the row. A pixel with 1 bit starts a new byte if the position is a multiple of 8.
func (r *reader) read(dst []byte, x int) bool {
	if !r.bits {
		if len(r.data) < len(dst) {
			return false
		}
		r.data = r.data[copy(dst, r.data):]
		return true
	}
	for i := range dst {
		if (x+i)%8 == 0 {
			if len(r.data) == 0 {
				return false
			}
			r.last, r.data = r.data[0], r.data[1:]
		} else {
			r.last <<= 1
		}
		dst[i] = r.last >> 7
	}
	return true
}

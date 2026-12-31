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

// Changed: ported to Go from coders/art.c, coders/mac.c, coders/otb.c and coders/rgf.c in ImageMagick 7.1.2-39.

// Package bilevel has small formats with one bit for each pixel.
//
//	ART  the pictures of the program 1st Publisher
//	MAC  the pages of the program MacPaint
//	OTB  the pictures that old mobile telephones received as messages
//	RGF  the pictures of the robots of LEGO Mindstorms EV3
package bilevel

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"math/bits"
	"slices"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/indexed"
	"github.com/avsuite-go/picturemagic/format/internal/rows"
	"github.com/avsuite-go/picturemagic/internal/samples"
	"github.com/avsuite-go/picturemagic/raster"
)

// init registers the names.
func init() {
	format.Register(
		&format.Format{Name: "ART", Description: "PFS: 1st Publisher Clip Art", Single: true, Decode: decodeART, Encode: encodeART},
		&format.Format{Name: "MAC", Description: "MAC Paint", Decode: decodeMAC},
		&format.Format{Name: "OTB", Description: "On-the-air bitmap", Single: true, Decode: decodeOTB, Encode: encodeOTB},
		&format.Format{Name: "RGF", Description: "LEGO Mindstorms EV3 Robot Graphic Format (black and white)", Single: true,
			Decode: decodeRGF, Encode: encodeRGF},
	)
}

// invalid returns the error for a damaged part of a file.
func invalid(part string) error { return fmt.Errorf("%s: %w", part, format.ErrCorrupt) }

// stride returns the number of bytes of a row.
func stride(width int) int { return (width + 7) / 8 }

// newImage makes an image from its bits. The first pixel is in the highest bit of a byte.
//
// Parameters:
//   - o: the options of the reader.
//   - width, height: the size in pixels.
//   - data: the bytes of all rows.
//   - palette: the color of the bit 0, and the color of the bit 1.
func newImage(o *format.DecodeOptions, width, height int, data []byte, palette []raster.Color) ([]*raster.Image, error) {
	if width == 0 || height == 0 {
		return nil, invalid("size")
	}
	if len(data) < stride(width)*height {
		return nil, invalid("pixels")
	}
	m, painter, err := indexed.NewImage(o, width, height, palette)
	if err != nil {
		return nil, err
	}
	numbers := make([]byte, width)
	for y := range height {
		indexed.Unpack(numbers, data[y*stride(width):], 1)
		indexed.Paint(painter, m.Row(y), numbers)
	}
	return []*raster.Image{m}, nil
}

// dark returns the palette for files in which the bit 1 is black.
func dark() []raster.Color {
	palette := indexed.Ramp(2)
	palette[0], palette[1] = palette[1], palette[0]
	return palette
}

// decodeART reads an ART file. Each row has an even number of bytes. It is the function [format.Format.Decode].
func decodeART(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	header := s.Next(8)
	if header == nil {
		return nil, invalid("header")
	}
	width, height := int(binary.LittleEndian.Uint16(header[2:])), int(binary.LittleEndian.Uint16(header[6:]))
	size := stride(width)
	if width == 0 || height == 0 {
		return nil, invalid("size")
	}
	if s.Left() < (size+size%2)*height {
		return nil, invalid("pixels")
	}
	m, err := o.NewImage(width, height, raster.GRAY)
	if err != nil {
		return nil, err
	}
	m.Depth = 1
	data := make([]byte, 0, size*height)
	for range height {
		data = append(data, s.Next(size + size%2)[:size]...)
	}
	encoding := samples.Encoding{Layout: samples.Layout{Depth: 1}}
	encoding.ReadRows(m, data, samples.Gray)
	return []*raster.Image{m}, nil
}

// encodeART writes the first image. It is the function [format.Format.Encode].
func encodeART(w io.Writer, images []*raster.Image, _ *format.EncodeOptions) error {
	width, height := images[0].Width(), images[0].Height()
	if max(width, height) > math.MaxUint16 {
		return format.ErrLimit
	}
	data, err := pack(images[0], false)
	if err != nil {
		return err
	}
	out := binary.LittleEndian.AppendUint16([]byte{0, 0}, uint16(width))
	out = binary.LittleEndian.AppendUint16(append(out, 0, 0), uint16(height))
	for row := range slices.Chunk(data, stride(width)) {
		out = append(out, row...)
		if len(row)%2 != 0 {
			out = append(out, 0)
		}
	}
	_, err = w.Write(out)
	return err
}

// These are the size of all pages of MacPaint, the sizes of the two types of headers, and the largest number of bytes from one
// instruction.
const (
	pageWidth   = 576
	pageHeight  = 720
	shortHeader = 512
	longHeader  = 640 // There are 128 more bytes from a program that sends the file to a different computer.
	longest     = 129
)

// decodeMAC reads a page of MacPaint. Rows that are not complete in the file are black. It is the function [format.Format.Decode].
func decodeMAC(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	kind := s.Little16()
	size := shortHeader
	if kind != 0 {
		size = longHeader
	}
	if s.Short() || kind&0xff != 0 || !s.Seek(size) {
		return nil, invalid("header")
	}
	data := make([]byte, 0, stride(pageWidth)*pageHeight+longest)
	for len(data) < stride(pageWidth)*pageHeight {
		count, found := s.Byte()
		if !found {
			break
		}
		if count == 0 || count >= 128 { // The next byte repeats. In this format, a bit with the value 1 is black.
			b, _ := s.Byte()
			times := 1 // This is the number for the value 0.
			if count > 0 {
				times = 257 - int(count)
			}
			data = append(data, bytes.Repeat([]byte{^b}, times)...)
			continue
		}
		for range int(count) + 1 {
			b, found := s.Byte()
			if !found {
				b = 0xff
			}
			data = append(data, ^b)
		}
	}
	data = data[:len(data)-len(data)%stride(pageWidth)] // Only full rows are correct.
	data = append(data, make([]byte, max(0, stride(pageWidth)*pageHeight-len(data)))...)
	images, err := newImage(o, pageWidth, pageHeight, data, indexed.Ramp(2))
	if err == nil {
		images[0].Depth = 1
	}
	return images, err
}

// largeSize is the bit in the first byte of an OTB file that tells that the width and the height have two bytes.
const largeSize = 0x10

// decodeOTB reads an OTB file. It is the function [format.Format.Decode].
func decodeOTB(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	var width, height int
	if info, _ := s.Byte(); info&largeSize != 0 {
		width, height = int(s.Big16()), int(s.Big16())
	} else if size := s.Next(2); size != nil {
		width, height = int(size[0]), int(size[1])
	}
	if depth, _ := s.Byte(); depth != 1 {
		return nil, invalid("header")
	}
	return newImage(o, width, height, s.Next(s.Left()), dark())
}

// encodeOTB writes the first image. It is the function [format.Format.Encode].
func encodeOTB(w io.Writer, images []*raster.Image, _ *format.EncodeOptions) error {
	width, height := images[0].Width(), images[0].Height()
	if max(width, height) > math.MaxUint16 {
		return format.ErrLimit
	}
	header := []byte{0, byte(width), byte(height)}
	if max(width, height) > math.MaxUint8 {
		header = binary.BigEndian.AppendUint16(binary.BigEndian.AppendUint16([]byte{largeSize}, uint16(width)), uint16(height))
	}
	data, err := pack(images[0], true)
	if err != nil {
		return err
	}
	_, err = w.Write(append(append(header, 1), data...))
	return err
}

// pack changes an image to black and white, and returns its bits.
//
// Parameters:
//   - m: the image.
//   - dark: tells that a dark pixel has the value 1, and not a bright pixel.
func pack(m *raster.Image, dark bool) ([]byte, error) {
	m, err := rows.Color(m)
	if err != nil {
		return nil, err
	}
	if m, err = colors.SetType(m, raster.Bilevel, colors.Riemersma); err != nil {
		return nil, err
	}
	size := stride(m.Width())
	data := make([]byte, size*m.Height())
	for y := range m.Height() {
		rows.Bits(data[y*size:(y+1)*size], m, y, dark)
	}
	return data, nil
}

// reverse changes the order of the bits in each byte. In an RGF file, the first pixel is in the lowest bit.
func reverse(data []byte) {
	for i, b := range data {
		data[i] = bits.Reverse8(b)
	}
}

// decodeRGF reads an RGF file. It is the function [format.Format.Decode].
func decodeRGF(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	size := s.Next(2)
	if size == nil {
		return nil, invalid("header")
	}
	data := bytes.Clone(s.Next(s.Left()))
	reverse(data)
	images, err := newImage(o, int(size[0]), int(size[1]), data, dark())
	if err == nil {
		images[0].Depth = 8
	}
	return images, err
}

// encodeRGF writes the first image. It is the function [format.Format.Encode].
func encodeRGF(w io.Writer, images []*raster.Image, _ *format.EncodeOptions) error {
	width, height := images[0].Width(), images[0].Height()
	if max(width, height) > math.MaxUint8 {
		return format.ErrLimit
	}
	data, err := pack(images[0], true)
	if err != nil {
		return err
	}
	reverse(data)
	_, err = w.Write(append([]byte{byte(width), byte(height)}, data...))
	return err
}

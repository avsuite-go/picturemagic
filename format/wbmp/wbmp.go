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

// Changed: ported to Go from coders/wbmp.c in ImageMagick 7.1.2-39.

// Package wbmp reads and writes the black and white images of old mobile telephones.
package wbmp

import (
	"fmt"
	"io"
	"math"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/indexed"
	"github.com/avsuite-go/picturemagic/format/internal/rows"
	"github.com/avsuite-go/picturemagic/raster"
)

// init registers the name.
func init() {
	format.Register(&format.Format{Name: "WBMP", Description: "Wireless Bitmap (level 0) image", MIME: "image/vnd.wap.wbmp",
		Single: true, Decode: decode, Encode: encode})
}

// invalid returns the error for a damaged part of a file.
func invalid(part string) error { return fmt.Errorf("%s: %w", part, format.ErrCorrupt) }

// readNumber reads a number that has 7 bits in each byte. The highest bit tells that more bytes follow. The result is negative if
// the number is not complete or too large.
func readNumber(s *format.Source) int64 {
	value := int64(0)
	for {
		b, found := s.Byte()
		if !found || value > math.MaxInt64>>7 {
			return -1
		}
		value = value<<7 | int64(b&0x7f)
		if b&0x80 == 0 {
			return value
		}
	}
}

// appendNumber adds a number in the form of [readNumber] to a file.
func appendNumber(b []byte, value int) []byte {
	shift := 0
	for value>>shift > 0x7f {
		shift += 7
	}
	for ; shift > 0; shift -= 7 {
		b = append(b, byte(value>>shift)|0x80)
	}
	return append(b, byte(value&0x7f))
}

// decode reads the image. It is the function [format.Format.Decode].
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	if s.Big16() != 0 || s.Short() {
		return nil, invalid("type of the file")
	}
	width, height := readNumber(s), readNumber(s)
	if width <= 0 || height <= 0 {
		return nil, invalid("header")
	}
	stride := (width-1)/8 + 1
	if height > int64(s.Left())/stride {
		return nil, invalid("size")
	}
	m, painter, err := indexed.NewImage(o, int(width), int(height), indexed.Ramp(2))
	if err != nil {
		return nil, err
	}
	numbers := make([]byte, width)
	for y := range int(height) {
		indexed.Unpack(numbers, s.Next(int(stride)), 1)
		indexed.Paint(painter, m.Row(y), numbers)
	}
	return []*raster.Image{m}, nil
}

// encode writes the images one after the other. It is the function [format.Format.Encode].
func encode(w io.Writer, images []*raster.Image, _ *format.EncodeOptions) error {
	for _, m := range images {
		m, err := rows.Color(m)
		if err != nil {
			return err
		}
		if m, err = colors.SetType(m, raster.Bilevel, colors.Riemersma); err != nil {
			return err
		}
		if _, err := w.Write(appendNumber(appendNumber([]byte{0, 0}, m.Width()), m.Height())); err != nil {
			return err
		}
		row := make([]byte, (m.Width()+7)/8)
		for y := range m.Height() {
			rows.Bits(row, m, y, false)
			if _, err := w.Write(row); err != nil {
				return err
			}
		}
	}
	return nil
}

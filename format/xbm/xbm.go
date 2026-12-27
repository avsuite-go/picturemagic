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

// Changed: ported to Go from coders/xbm.c in ImageMagick 7.1.2-39.

// Package xbm reads and writes the bitmaps of the X Window System. A file is C source code with the size and the bits.
package xbm

import (
	"bytes"
	"fmt"
	"io"
	"math/bits"
	"strconv"
	"strings"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/ctext"
	"github.com/avsuite-go/picturemagic/format/internal/identifier"
	"github.com/avsuite-go/picturemagic/format/internal/indexed"
	"github.com/avsuite-go/picturemagic/format/internal/rows"
	"github.com/avsuite-go/picturemagic/raster"
)

// init registers the name.
func init() {
	format.Register(&format.Format{Name: "XBM", Description: "X Windows system bitmap (black and white)", Single: true, Detect: isXBM,
		Decode: decode, Encode: encode})
}

// isXBM tells if a file has this format.
func isXBM(start []byte) bool { return bytes.HasPrefix(start, []byte("#define")) }

// invalid returns the error for a damaged part of a file.
func invalid(part string) error { return fmt.Errorf("%s: %w", part, format.ErrCorrupt) }

// readSize finds the line that defines the width or the height. The result is 0 if there is no such line.
//
// Parameters:
//   - s: the file.
//   - end: the end of the name, such as "_width".
func readSize(s *format.Source, end string) int {
	for line, found := ctext.Next(s); found; line, found = ctext.Next(s) {
		f := strings.Fields(string(line))
		if len(f) < 3 || f[0] != "#define" || len(f[1]) < len(end) || !strings.EqualFold(f[1][len(f[1])-len(end):], end) {
			continue
		}
		digits := f[2][:len(f[2])-len(strings.TrimLeft(f[2], "0123456789"))]
		if size, err := strconv.ParseInt(digits, 10, 32); err == nil {
			return int(size)
		}
	}
	return 0
}

// findBits goes to the first number of the pixels. The first result tells that each number has 16 bits.
func findBits(s *format.Source) (words, found bool) {
	start := s.Position()
	for line, more := ctext.Next(s); more; line, more = ctext.Next(s) {
		text := string(line)
		f := strings.Fields(text)
		if len(f) > 2 && f[0] == "static" {
			if f = f[1:]; f[0] == "const" && f[1] != "short" {
				f = f[1:]
			}
			if len(f) > 1 && f[0] == "unsigned" && f[1] == "char" {
				f = f[1:]
			}
			if len(f) > 1 && (f[0] == "short" || f[0] == "char") && strings.EqualFold(f[1][strings.LastIndexByte(f[1], '_')+1:], "bits[]") {
				if brace := strings.LastIndexByte(text, '{'); brace >= 0 {
					s.Seek(start + brace + 1)
				}
				return f[0] == "short", true
			}
		}
		start = s.Position()
	}
	return false, false
}

// digitOf returns the value of a hexadecimal digit, or -1. The character "x" of "0x" is the same as 0.
func digitOf(c byte) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10
	case c >= 'A' && c <= 'F':
		return int(c-'A') + 10
	case c == 'x', c == 'X':
		return 0
	}
	return -1
}

// readNumber reads the next number and the character after it. The second result is false if there is no number.
func readNumber(s *format.Source) (int, bool) {
	c, found := s.Byte()
	for found && (c == ' ' || c == '\t' || c == '\n' || c == '\r') {
		c, found = s.Byte()
	}
	value, digit := 0, digitOf(c)
	if digit < 0 {
		return 0, false
	}
	for ; found && digit >= 0; digit = digitOf(c) {
		// ImageMagick ignores the digits that do not fit in 31 bits.
		if value <= 1<<27-1 {
			value = value<<4 + digit
		}
		c, found = s.Byte()
	}
	return value, found
}

// decode reads the image. It is the function [format.Format.Decode].
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	width, height := readSize(s, "_width"), readSize(s, "_height")
	if width <= 0 || height <= 0 {
		return nil, invalid("header")
	}
	words, found := findBits(s)
	if !found {
		return nil, invalid("definition of the bits")
	}
	stride := (width-1)/8 + 1
	if height > s.Size()/stride {
		return nil, invalid("size")
	}
	palette := indexed.Ramp(2)
	palette[0], palette[1] = palette[1], palette[0]
	m, painter, err := indexed.NewImage(o, width, height, palette)
	if err != nil {
		return nil, err
	}
	m.Depth = 8
	row, numbers := make([]byte, stride+1), make([]byte, width)
	for y := range height {
		for i := 0; i < stride; i++ {
			value, found := readNumber(s)
			if !found {
				return nil, invalid("number")
			}
			row[i] = bits.Reverse8(byte(value))
			if words { // A number has two bytes. The last byte can be after the end of the row.
				i++
				row[i] = bits.Reverse8(byte(value >> 8))
			}
		}
		indexed.Unpack(numbers, row, 1)
		indexed.Paint(painter, m.Row(y), numbers)
	}
	return []*raster.Image{m}, nil
}

// numbersPerLine is the number of bytes in each line of a file.
const numbersPerLine = 12

// encode writes the images one after the other. It is the function [format.Format.Encode].
func encode(w io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
	name := identifier.FromPath(o.Path)
	for _, m := range images {
		m, err := rows.Color(m)
		if err != nil {
			return err
		}
		if m, err = colors.SetType(m, raster.Bilevel, colors.Riemersma); err != nil {
			return err
		}
		out := fmt.Appendf(nil, "#define %s_width %d\n#define %[1]s_height %[3]d\nstatic char %[1]s_bits[] = {\n  ", name, m.Width(), m.Height())
		row, count := make([]byte, (m.Width()+7)/8), 0
		for y := range m.Height() {
			rows.Bits(row, m, y, true)
			for _, b := range row {
				const digits = "0123456789ABCDEF"
				b = bits.Reverse8(b)
				out = append(out, '0', 'x', digits[b>>4], digits[b&15], ',', ' ')
				if count++; count%numbersPerLine == 0 {
					out = append(out, "\n  "...)
				}
			}
			if _, err := w.Write(out); err != nil {
				return err
			}
			out = out[:0]
		}
		if _, err := io.WriteString(w, "};\n"); err != nil {
			return err
		}
	}
	return nil
}

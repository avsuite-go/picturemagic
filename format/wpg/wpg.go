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

// Changed: ported to Go from coders/wpg.c in ImageMagick 7.1.2-39.

// Package wpg reads and writes the pictures of WordPerfect. A file is a sequence of records. The reader finds the records with pixels and
// ignores the records with lines and text.
package wpg

import (
	"bytes"
	"fmt"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/indexed"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// signature is the start of each file.
const signature = "\xffWPC"

// graphics is the type of the files with pictures. The other types are texts and settings.
const graphics = 0x16

// headerSize is the number of bytes in the header of a file.
const headerSize = 16

// init registers the name.
func init() {
	format.Register(&format.Format{Name: "WPG", Description: "Word Perfect Graphics", Single: true, Decode: decode, Encode: encode,
		Detect: func(start []byte) bool { return bytes.HasPrefix(start, []byte(signature)) }})
}

// invalid returns the error for a damaged part of a file.
func invalid(part string) error { return fmt.Errorf("%s: %w", part, format.ErrCorrupt) }

// unsupported returns the error for a part of a file that the reader does not know.
func unsupported(part string) error { return fmt.Errorf("%s: %w", part, format.ErrUnsupported) }

// reader has the condition of a reader. The two levels of the format add their records to it.
type reader struct {
	*format.Source
	options *format.DecodeOptions
	palette []raster.Color // The colors for the next picture. It is nil if the file did not give them.
	images  []*raster.Image
}

// decode reads all pictures of a file. It is the function [format.Format.Decode].
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	r := reader{Source: s, options: o}
	start := s.Next(4)
	position := int(s.Little32())
	details := s.Next(headerSize - s.Position())
	if string(start) != signature || details == nil || details[1] != graphics {
		return nil, invalid("header")
	}
	if details[4] != 0 || details[5] != 0 {
		return nil, unsupported("password")
	}
	var level interface{ record() (int, error) }
	switch details[2] {
	case 1:
		level = &level1{reader: &r}
	case 2:
		level = &level2{reader: &r}
	default:
		return nil, unsupported("version")
	}
	for s.Seek(position) && s.Left() > 0 {
		next, err := level.record()
		if err != nil {
			return nil, err
		}
		position = next
	}
	if len(r.images) == 0 {
		return nil, invalid("no picture")
	}
	return r.images, nil
}

// length reads the length of a record. It has 1, 3 or 5 bytes.
func (r *reader) length() int {
	short, _ := r.Byte()
	if short < 0xff {
		return int(short)
	}
	n := int(r.Little16())
	if n < 0x8000 {
		return n
	}
	return n&0x7fff<<16 | int(r.Little16())
}

// readPalette reads the colors for the next picture. The colors that are not in the file are gray.
//
// Parameters:
//   - size: the number of bytes in the record.
//   - step: the number of bytes for each color.
func (r *reader) readPalette(size, step int) error {
	first, end := int(r.Little16()), int(r.Little16())
	data := r.Next(min(max(end-first, 0)*step, max(size-4, 0)))
	if first > end || (end-first)*step > len(data) {
		return invalid("palette")
	}
	r.palette = indexed.Ramp(max(end, 1))
	for i := first; i < end; i++ {
		c := data[(i-first)*step:]
		r.palette[i] = raster.Color{Red: raster.From8(c[0]), Green: raster.From8(c[1]), Blue: raster.From8(c[2]), Alpha: raster.Max}
	}
	return nil
}

// newCanvas makes the next picture.
//
// Parameters:
//   - width, height: the size in pixels.
//   - bits: the number of bits of a pixel: 1, 2, 4, 8 or 24.
//   - usual: returns the palette for a file without colors.
func (r *reader) newCanvas(width, height, bits int, usual func(count int) []raster.Color) (*canvas, error) {
	if width == 0 || height == 0 || max(width, height) > r.Size() {
		return nil, invalid("size")
	}
	c := &canvas{bits: bits, buffer: make([]byte, (width*bits+7)/8), numbers: make([]byte, width)}
	var err error
	if bits == trueColor {
		c.Image, err = r.options.NewImage(width, height, raster.SRGB)
	} else {
		palette := r.palette
		if palette == nil {
			palette = usual(1 << bits)
		} else if len(palette) < 1<<bits {
			palette = indexed.Ramp(1 << bits)
			copy(palette, r.palette)
		}
		c.Image, c.painter, err = indexed.NewImage(r.options, width, height, palette)
	}
	if err != nil {
		return nil, err
	}
	c.Depth = 8
	return c, nil
}

// finish turns a picture and adds it to the result.
//
// Parameters:
//   - m: the picture.
//   - flop: true to exchange left and right.
//   - flip: true to exchange top and bottom.
//   - degrees: the angle for the rotation after that.
func (r *reader) finish(m *raster.Image, flop, flip bool, degrees int) (err error) {
	if flop {
		if m, err = transform.Flop(m); err != nil {
			return err
		}
	}
	if flip {
		if m, err = transform.Flip(m); err != nil {
			return err
		}
	}
	if degrees != 0 {
		if m, err = transform.Rotate(m, float64(degrees), transform.DistortOptions{}); err != nil {
			return err
		}
	}
	r.palette, r.images = nil, append(r.images, m)
	return nil
}

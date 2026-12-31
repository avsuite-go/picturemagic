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

package wpg

import (
	"bytes"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/indexed"
)

// These are the types of the records in files of level 2.
const (
	record2Start      = 0x01
	record2Palette    = 0x0c
	record2Bitmap     = 0x0e
	record2PostScript = 0x12
	record2Rectangle  = 0x1b
)

// These are the bits in the header of an object. Each bit tells that the header has a value.
const (
	objectNumber = 0x20
	objectScale  = 0x08
	objectTurn   = 0x10
	objectLock   = 0x80
)

// bitsOf has the number of bits of a pixel for each type of picture.
var bitsOf = map[byte]int{1: 1, 2: 2, 3: 4, 4: 8, 8: trueColor}

// level2 reads the files of WordPerfect 6 and later versions.
type level2 struct {
	*reader
	precise    bool // The coordinates have 32 bits, not 16.
	flop, flip bool // The changes for the next pictures.
}

// record reads one record. The result is the position of the next record.
func (r *level2) record() (int, error) {
	r.Next(1) // The class of the record.
	kind, _ := r.Byte()
	r.length() // The number of records that are a part of this one.
	size := r.length()
	if r.Short() {
		return r.Size(), nil
	}
	next := r.Position() + size
	switch kind {
	case record2Start:
		r.Next(4) // The units.
		precision, _ := r.Byte()
		r.precise = precision != 0
	case record2Palette:
		return next, r.readPalette(size, 4)
	case record2Bitmap:
		return next, r.bitmap()
	case record2PostScript:
		return next, unsupported("PostScript in a file of WordPerfect")
	case record2Rectangle:
		r.readObject()
	}
	return next, nil
}

// readObject reads the header of an object with a picture. Only the signs of the scale have an effect on the pixels.
func (r *level2) readObject() {
	flags := r.Little16()
	if flags&objectLock != 0 {
		r.Little32()
	}
	if flags&objectNumber != 0 {
		if number := r.Little16(); r.precise || number >= 0x8000 {
			r.Little16()
		}
	}
	if flags&objectTurn != 0 {
		r.Little32() // The angle.
	}
	r.flop, r.flip = false, false
	if flags&(objectTurn|objectScale) != 0 {
		r.flop, r.flip = int32(r.Little32()) < 0, int32(r.Little32()) < 0
	}
}

// bitmap reads a picture. It ignores the pictures with an unknown type.
func (r *level2) bitmap() error {
	width, height := int(r.Little16()), int(r.Little16())
	kind, _ := r.Byte()
	compression, _ := r.Byte()
	if width == 0 || height == 0 {
		return invalid("size")
	}
	bits, found := bitsOf[kind]
	if !found || compression > 1 {
		return nil
	}
	c, err := r.newCanvas(width, height, bits, indexed.Ramp)
	if err != nil {
		return err
	}
	if compression == 1 {
		err = unpack2(r.Source, c)
	} else if data := r.Next(len(c.buffer) * height); data != nil {
		c.put(data...)
	} else {
		err = invalid("pixels")
	}
	if err != nil {
		return err
	}
	return r.finish(c.Image, r.flop, r.flip, 0)
}

// These are the instructions in the compression of level 2. The other instructions are the same as in level 1.
const (
	setSize      = 0x7d // Sets the number of bytes in a sample.
	exchange     = 0x7e // Inverts all bytes that come after it.
	repeatBlack  = 0x7f
	repeatSample = 0xfd // Repeats the last sample.
	repeatRow    = 0xfe
	repeatWhite  = 0xff
)

// maxSample is the largest number of bytes in a sample.
const maxSample = 8

// unpack2 removes the compression of level 2.
//
// Parameters:
//   - s: the file.
//   - c: receives the bytes.
func unpack2(s *format.Source, c *canvas) error {
	size, invert := 1, byte(0)
	last := make([]byte, maxSample) // The last sample that the file repeats.
	put := func(data []byte, count int) {
		data = bytes.Clone(data)
		for i := range data {
			data[i] ^= invert
		}
		for range count {
			c.put(data...)
		}
	}
	for !c.full() {
		instruction, _ := s.Byte()
		count := int(instruction&^highBit) + 1
		if instruction == repeatBlack || instruction >= repeatSample {
			more, _ := s.Byte()
			count = int(more) + 1
		}
		switch {
		case instruction == setSize:
			n, _ := s.Byte()
			if size = int(n); size < 1 || size > maxSample {
				return invalid("size of a sample")
			}
		case instruction == exchange:
			invert = ^invert
		case instruction == repeatBlack:
			put([]byte{0}, count*size)
		case instruction == repeatWhite:
			put([]byte{0xff}, count*size)
		case instruction == repeatSample:
			put(last[:size], count)
		case instruction == repeatRow:
			if c.x != 0 {
				return invalid("row")
			}
			for range count {
				c.paint()
			}
		case instruction > highBit-1:
			copy(last, s.Next(size))
			put(last[:size], count)
		default:
			put(s.Next(count*size), 1)
		}
		if s.Short() {
			return invalid("pixels")
		}
	}
	return nil
}

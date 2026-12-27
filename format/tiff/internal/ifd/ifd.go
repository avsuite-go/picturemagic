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

// Package ifd reads and writes the directories of TIFF files. A directory is a list of tags with their values.
package ifd

import (
	"encoding/binary"
	"fmt"
	"math"
	"slices"

	"github.com/avsuite-go/picturemagic/format"
)

// Type is the type of the values of a tag.
type Type uint16

// These are the values of [Type].
const (
	Byte Type = iota + 1
	ASCII
	Short
	Long
	Rational
	SByte
	Undefined
	SShort
	SLong
	SRational
	Float
	Double
	IFD
	_
	_
	Long8
	SLong8
	IFD8
)

// sizes has the number of bytes for a value of each type. The value 0 is for a type that does not exist.
var sizes = [...]int{0, 1, 1, 2, 4, 8, 1, 1, 2, 4, 8, 4, 8, 4, 0, 0, 8, 8, 8}

// Size returns the number of bytes of a value, or 0 if the type does not exist.
func (t Type) Size() int {
	if int(t) < len(sizes) {
		return sizes[t]
	}
	return 0
}

// maxEntries is the highest number of tags in a directory. The C library has the same limit.
const maxEntries = 4096

// layout tells how a file stores its structure.
type layout struct {
	order binary.ByteOrder
	big   bool // The file is a BigTIFF file, thus the offsets have 64 bits.
}

// offsetSize returns the number of bytes of an offset. It is also the size of a value that is directly in a tag.
func (l layout) offsetSize() int {
	if l.big {
		return 8
	}
	return 4
}

// offset reads an offset.
func (l layout) offset(b []byte) uint64 {
	if l.big {
		return l.order.Uint64(b)
	}
	return uint64(l.order.Uint32(b))
}

// File is a TIFF file in memory.
type File struct {
	layout
	data  []byte
	First uint64 // The offset of the first directory.
}

// Tag is one element of a directory.
type Tag struct {
	ID    uint16
	Type  Type
	Count int
	Data  []byte // The values in the order of the file. It is nil if the values are not in the file.
	order binary.ByteOrder
}

// Directory has the tags of one image.
type Directory struct {
	Tags []Tag
	Next uint64 // The offset of the next directory, or 0.
}

// Open reads the header of a file.
func Open(data []byte) (*File, error) {
	f := &File{data: data}
	if len(data) < 8 {
		return nil, fmt.Errorf("the header: %w", format.ErrCorrupt)
	}
	switch string(data[:2]) {
	case "II":
		f.order = binary.LittleEndian
	case "MM":
		f.order = binary.BigEndian
	default:
		return nil, fmt.Errorf("the header: %w", format.ErrCorrupt)
	}
	switch version := f.order.Uint16(data[2:]); {
	case version == 42:
		f.First = uint64(f.order.Uint32(data[4:]))
	case version == 43 && len(data) >= 16 && f.order.Uint16(data[4:]) == 8:
		f.big = true
		f.First = f.order.Uint64(data[8:])
	default:
		return nil, fmt.Errorf("the header: %w", format.ErrCorrupt)
	}
	return f, nil
}

// BigEndian tells if the first byte of a number has the high bits.
func (f *File) BigEndian() bool { return f.order == binary.BigEndian }

// Size returns the number of bytes in the file.
func (f *File) Size() int { return len(f.data) }

// Range returns bytes of the file, or nil if they are not in the file.
//
// Parameters:
//   - offset: the position of the first byte.
//   - n: the number of bytes.
func (f *File) Range(offset, n uint64) []byte {
	size := uint64(len(f.data))
	if offset > size || n > size-offset {
		return nil
	}
	return f.data[offset : offset+n : offset+n]
}

// Directory reads a directory.
//
// Parameters:
//   - offset: the position of the directory in the file.
func (f *File) Directory(offset uint64) (*Directory, error) {
	countSize, entrySize := uint64(2), uint64(12)
	if f.big {
		countSize, entrySize = 8, 20
	}
	problem := fmt.Errorf("the directory at %d: %w", offset, format.ErrCorrupt)
	head := f.Range(offset, countSize)
	if head == nil {
		return nil, problem
	}
	var count uint64
	if f.big {
		count = f.order.Uint64(head)
	} else {
		count = uint64(f.order.Uint16(head))
	}
	if count == 0 || count > maxEntries {
		return nil, problem
	}
	body := f.Range(offset+countSize, count*entrySize)
	if body == nil {
		return nil, problem
	}
	d := &Directory{Tags: make([]Tag, 0, count)}
	for ; len(body) > 0; body = body[entrySize:] {
		if t := f.tag(body[:entrySize]); !slices.ContainsFunc(d.Tags, func(o Tag) bool { return o.ID == t.ID }) {
			d.Tags = append(d.Tags, t)
		}
	}
	if next := f.Range(offset+countSize+count*entrySize, uint64(f.offsetSize())); next != nil {
		d.Next = f.offset(next)
	}
	return d, nil
}

// tag reads one tag.
//
// Parameters:
//   - b: the bytes of the tag in the directory.
func (f *File) tag(b []byte) Tag {
	n := f.offsetSize()
	t := Tag{ID: f.order.Uint16(b), Type: Type(f.order.Uint16(b[2:])), order: f.order}
	count, value := f.offset(b[4:]), b[4+n:]
	size := uint64(t.Type.Size())
	if size == 0 || count > uint64(len(f.data)) {
		return t
	}
	t.Count = int(count)
	if bytes := count * size; bytes <= uint64(n) {
		t.Data = value[:bytes:bytes]
	} else {
		t.Data = f.Range(f.offset(value), bytes)
	}
	return t
}

// Find returns the tag with a number, or nil if the directory does not have it or its values are not in the file.
func (d *Directory) Find(id uint16) *Tag {
	for i := range d.Tags {
		if t := &d.Tags[i]; t.ID == id && t.Data != nil {
			return t
		}
	}
	return nil
}

// Integer returns one value as an integer. The second result is false if this is not possible.
//
// Parameters:
//   - i: the number of the value.
func (t *Tag) Integer(i int) (uint64, bool) {
	if t == nil || i >= t.Count {
		return 0, false
	}
	b := t.Data[i*t.Type.Size():]
	var v int64
	switch t.Type {
	case Byte, Undefined:
		return uint64(b[0]), true
	case Short:
		return uint64(t.order.Uint16(b)), true
	case Long, IFD:
		return uint64(t.order.Uint32(b)), true
	case Long8, IFD8:
		return t.order.Uint64(b), true
	case SByte:
		v = int64(int8(b[0]))
	case SShort:
		v = int64(int16(t.order.Uint16(b)))
	case SLong:
		v = int64(int32(t.order.Uint32(b)))
	case SLong8:
		v = int64(t.order.Uint64(b))
	default:
		return 0, false
	}
	return uint64(v), v >= 0
}

// Real returns one value as a floating-point number. The second result is false if this is not possible.
//
// Parameters:
//   - i: the number of the value.
func (t *Tag) Real(i int) (float64, bool) {
	if t == nil || i >= t.Count {
		return 0, false
	}
	b := t.Data[i*t.Type.Size():]
	switch t.Type {
	case Rational:
		return divide(float64(t.order.Uint32(b)), float64(t.order.Uint32(b[4:]))), true
	case SRational:
		return divide(float64(int32(t.order.Uint32(b))), float64(int32(t.order.Uint32(b[4:])))), true
	case Float:
		return float64(math.Float32frombits(t.order.Uint32(b))), true
	case Double:
		return math.Float64frombits(t.order.Uint64(b)), true
	case SByte:
		return float64(int8(b[0])), true
	case SShort:
		return float64(int16(t.order.Uint16(b))), true
	case SLong:
		return float64(int32(t.order.Uint32(b))), true
	case SLong8:
		return float64(int64(t.order.Uint64(b))), true
	}
	v, ok := t.Integer(i)
	return float64(v), ok
}

// divide returns a quotient, or 0 if the divisor is 0.
func divide(a, b float64) float64 {
	if b == 0 {
		return 0
	}
	return a / b
}

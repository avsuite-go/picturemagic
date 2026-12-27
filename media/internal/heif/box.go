// HEIF codec.
// Copyright (c) 2017 Dirk Farin <dirk.farin@gmail.com>
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public License as
// published by the Free Software Foundation, either version 3 of the License, or (at your option) any later version.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the GNU Lesser General Public License for more details.
//
// You should have received a copy of the GNU Lesser General Public License along with this file. If not, see
// <http://www.gnu.org/licenses/>.

// Changed: ported to Go from box.cc in libheif 1.23.7.

package heif

import (
	"encoding/binary"
	"fmt"

	"github.com/avsuite-go/picturemagic/format"
)

// These are the limits for files from sources that are not known.
const (
	maxItems         = 1000
	maxChildren      = 100
	maxExtents       = 32
	maxProfile       = 100 << 20
	maxItemData      = 512 << 20
	maxSampleEntries = 1024
	maxTracks        = 32
)

// corrupt returns an error for a damaged file.
//
// Parameters:
//   - text: the format of the explanation.
//   - values: the values for the format.
func corrupt(text string, values ...any) error {
	return fmt.Errorf("%w: %s", format.ErrCorrupt, fmt.Sprintf(text, values...))
}

// unsupported returns an error for a file with a function that the package does not have.
//
// Parameters: refer to [corrupt].
func unsupported(text string, values ...any) error {
	return fmt.Errorf("%w: %s", format.ErrUnsupported, fmt.Sprintf(text, values...))
}

// tooLarge returns an error for a file that needs too much memory or time.
//
// Parameters: refer to [corrupt].
func tooLarge(text string, values ...any) error {
	return fmt.Errorf("%w: %s", format.ErrLimit, fmt.Sprintf(text, values...))
}

// box is one box of a file. Most data in the file is in boxes, and a box can contain more boxes.
type box struct {
	kind    string // The four characters of its type.
	data    []byte // The contents without the header.
	partial bool   // The file ends before the end of the box.
	open    bool   // The box continues to the end of the file.
}

// nextBox reads the first box of a part of a file.
//
// Parameters:
//   - data: the part of the file.
//
// The second result is the data after the box.
func nextBox(data []byte) (box, []byte, error) {
	r := reader{data: data}
	size, kind, header := uint64(r.u32()), string(r.next(4)), uint64(8)
	if size == 1 {
		size, header = r.u64(), 16
	}
	if kind == "uuid" {
		r.next(16)
		header += 16
	}
	if r.short {
		return box{}, nil, corrupt("the header of a box is not complete")
	}
	b := box{kind: kind, open: size == 0}
	if size == 0 {
		size = uint64(len(data))
	}
	if size < header {
		return box{}, nil, corrupt("the size of the box %q is not possible", kind)
	}
	if size > uint64(len(data)) {
		size, b.partial = uint64(len(data)), true
	}
	b.data = data[header:size]
	return b, data[size:], nil
}

// children reads the boxes in a part of a file.
//
// Parameters:
//   - data: the part of the file.
//   - limit: the highest number of boxes.
func children(data []byte, limit int) ([]box, error) {
	var list []box
	for len(data) > 0 {
		b, rest, err := nextBox(data)
		if err != nil {
			return nil, err
		}
		if b.partial {
			return nil, corrupt("the box %q is not complete", b.kind)
		}
		if len(list) >= limit {
			return nil, tooLarge("a box contains more than %d boxes", limit)
		}
		list, data = append(list, b), rest
	}
	return list, nil
}

// find returns the first box with a type. The second result tells if there is one.
//
// Parameters:
//   - list: the boxes.
//   - kind: the type.
func find(list []box, kind string) (box, bool) {
	for _, b := range list {
		if b.kind == kind {
			return b, true
		}
	}
	return box{}, false
}

// inside returns the boxes in the first box with a type. There are none if the box is not there.
//
// Parameters:
//   - list: the boxes.
//   - kind: the type of the box that contains the others.
func inside(list []box, kind string) ([]box, bool, error) {
	b, found := find(list, kind)
	if !found {
		return nil, false, nil
	}
	result, err := children(b.data, maxChildren)
	return result, true, err
}

// full removes the version and the flags from the start of a box.
//
// Parameters:
//   - highest: the highest version that the package can read.
func (b box) full(highest int) (r *reader, version int, flags uint32, err error) {
	r = &reader{data: b.data}
	v := r.u32()
	if r.short {
		return nil, 0, 0, corrupt("the box %q is not complete", b.kind)
	}
	version, flags = int(v>>24), v&0xffffff
	if version > highest {
		return nil, 0, 0, unsupported("version %d of the box %q", version, b.kind)
	}
	return r, version, flags, nil
}

// reader reads numbers from a box. After the end of the box, all functions return zero values.
type reader struct {
	data  []byte
	short bool // A function tried to read after the end.
}

// next returns the next bytes. The result has zeros if there are not sufficient bytes.
//
// Parameters:
//   - n: the number of bytes, up to 16.
func (r *reader) next(n int) []byte {
	if n > len(r.data) {
		r.data, r.short = nil, true
		return make([]byte, n)
	}
	result := r.data[:n:n]
	r.data = r.data[n:]
	return result
}

// u8 returns the next byte.
func (r *reader) u8() byte { return r.next(1)[0] }

// uint returns the next bytes as a number.
//
// Parameters:
//   - n: the number of bytes, up to 8.
func (r *reader) uint(n int) uint64 {
	v := uint64(0)
	for _, b := range r.next(n) {
		v = v<<8 | uint64(b)
	}
	return v
}

// u16 returns the next two bytes as a number.
func (r *reader) u16() uint16 { return uint16(r.uint(2)) }

// u32 returns the next four bytes as a number.
func (r *reader) u32() uint32 { return uint32(r.uint(4)) }

// u64 returns the next eight bytes as a number.
func (r *reader) u64() uint64 { return r.uint(8) }

// text returns the bytes before the next zero, or all bytes if there is no zero.
func (r *reader) text() string {
	for i, b := range r.data {
		if b == 0 {
			result := string(r.data[:i])
			r.data = r.data[i+1:]
			return result
		}
	}
	result := string(r.data)
	r.data = nil
	return result
}

// check returns an error if a function tried to read after the end of the box.
//
// Parameters:
//   - kind: the type of the box.
func (r *reader) check(kind string) error {
	if r.short {
		return corrupt("the box %q is not complete", kind)
	}
	return nil
}

// Join makes one block from some values, with the most significant byte first.
//
// Parameters:
//   - values: byte slices, texts, and numbers. An int uses 4 bytes. The other numbers use the size of their type.
func Join(values ...any) []byte {
	var b []byte
	for _, v := range values {
		switch v := v.(type) {
		case []byte:
			b = append(b, v...)
		case string:
			b = append(b, v...)
		case byte:
			b = append(b, v)
		case uint16:
			b = binary.BigEndian.AppendUint16(b, v)
		case int:
			b = binary.BigEndian.AppendUint32(b, uint32(v))
		default:
			panic(fmt.Sprintf("the type %T is not permitted", v))
		}
	}
	return b
}

// Box makes a box.
//
// Parameters:
//   - kind: the type of the box.
//   - values: the contents, for [Join].
func Box(kind string, values ...any) []byte {
	data := Join(values...)
	return Join(8+len(data), kind, data)
}

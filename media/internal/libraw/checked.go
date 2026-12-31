// Copyright 2019-2025 LibRaw LLC (info@libraw.org)
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from sony.cpp in LibRaw 0.22.3.

package libraw

// checkedBuffer reads numbers from a buffer, and stops the decoder at each access behind the end.
type checkedBuffer struct {
	order int16
	data  []byte
}

// newCheckedBuffer makes a reader for data.
//
// Parameters:
//   - order: the mark of the byte order.
//   - data: the data.
func newCheckedBuffer(order int16, data []byte) *checkedBuffer {
	return &checkedBuffer{order: order, data: data}
}

// check stops the decoder if a position is not in the buffer.
//
// Parameters:
//   - at: the position.
func (s *checkedBuffer) check(at int) {
	if at < 0 || at >= len(s.data) {
		panic(errEnd)
	}
}

// at gives one byte.
//
// Parameters:
//   - at: the position.
func (s *checkedBuffer) at(at int) byte {
	s.check(at)
	return s.data[at]
}

// part gives the data from a position. At least one more byte than the wanted size must follow.
//
// Parameters:
//   - at: the position.
//   - size: the wanted size.
func (s *checkedBuffer) part(at, size int) []byte {
	s.check(at)
	s.check(at + size)
	return s.data[at:]
}

// sget2 reads a 16-bit number.
//
// Parameters:
//   - at: the position.
func (s *checkedBuffer) sget2(at int) uint16 { return bytes2(s.order, s.part(at, 2)) }

// sget4 reads a 32-bit number.
//
// Parameters:
//   - at: the position.
func (s *checkedBuffer) sget4(at int) uint32 { return bytes4(s.order, s.part(at, 4)) }

// sgetreal reads a number of a TIFF type.
//
// Parameters:
//   - typ: the TIFF type.
//   - at: the position.
func (s *checkedBuffer) sgetreal(typ, at int) float64 {
	return bytesReal(s.order, typ, s.part(at, unitSize(typ)))
}

// tagEntry is one entry of a TIFF directory in a buffer.
type tagEntry struct {
	id, typ uint32
	length  uint32
	unit    int // The size of one value.
	at      int // The position of the values.
}

// tag reads one entry of a TIFF directory. It gives false if the entry is not in the buffer.
//
// Parameters:
//   - base: the position in the file that the offsets of the directory count from.
//   - pos: the position of the entry. A correct entry moves it to the next one.
func (s *checkedBuffer) tag(base uint32, pos *int) (tagEntry, bool) {
	at := *pos
	if at < 0 || at+12 > len(s.data) {
		return tagEntry{}, false
	}
	t := tagEntry{id: uint32(s.sget2(at)), typ: uint32(s.sget2(at + 2)), length: s.sget4(at + 4), at: at + 8}
	t.unit = unitSize(int(t.typ))
	if t.length*uint32(t.unit) > 4 {
		t.at = int(s.sget4(at+8) - base)
		if t.at+int(t.length) > len(s.data) {
			return t, false
		}
	}
	*pos += 12
	return t, true
}

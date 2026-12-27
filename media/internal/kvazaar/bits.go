// Copyright (c) 2021, Tampere University, ITU/ISO/IEC, project contributors
// Copyright 2026 The PictureMagic authors
// All rights reserved.
//
// Use of this source code is governed by the 3-clause BSD license in the file LICENSE of this directory.

// Changed: ported to Go from bitstream.c in Kvazaar 2.3.2.

package kvazaar

import "math/bits"

// bitWriter writes the bits of a part of the file. It puts a byte with the value 3 in sequences that look like the start of a unit.
type bitWriter struct {
	data  []byte
	part  uint32 // The bits that do not fill a byte.
	count int    // The number of these bits.
	zeros int    // The number of bytes with the value 0 at the end of the data.
}

// byte writes one byte. The writer must be at the start of a byte.
//
// Parameters:
//   - value: the byte.
func (w *bitWriter) byte(value byte) {
	if w.zeros == 2 && value < 4 {
		w.data = append(w.data, 3)
		w.zeros = 0
	}
	if value == 0 {
		w.zeros++
	} else {
		w.zeros = 0
	}
	w.data = append(w.data, value)
}

// bits writes some bits.
//
// Parameters:
//   - value: the bits.
//   - count: the number of bits.
func (w *bitWriter) bits(value uint32, count int) {
	for count > 0 {
		n := min(count, 8-w.count)
		count -= n
		w.part = w.part<<n | value>>count&(1<<n-1)
		w.count += n
		if w.count == 8 {
			w.byte(byte(w.part))
			w.part, w.count = 0, 0
		}
	}
}

// flag writes one bit.
//
// Parameters:
//   - value: the bit.
func (w *bitWriter) flag(value bool) {
	w.bits(number(value), 1)
}

// unsigned writes a number with a variable length.
//
// Parameters:
//   - value: the number.
func (w *bitWriter) unsigned(value uint32) {
	w.bits(value+1, 2*bits.Len32(value+1)-1)
}

// signed writes a number that can be negative with a variable length.
//
// Parameters:
//   - value: the number.
func (w *bitWriter) signed(value int) {
	if value <= 0 {
		w.unsigned(uint32(-2 * value))
	} else {
		w.unsigned(uint32(2*value - 1))
	}
}

// finish writes a bit with the value 1 and fills the last byte with zeros.
func (w *bitWriter) finish() {
	w.bits(1, 1)
	if w.count > 0 {
		w.bits(0, 8-w.count)
	}
}

// start starts a unit of the file.
//
// Parameters:
//   - kind: the type of the unit.
//   - long: the unit has a long code for its start.
func (w *bitWriter) start(kind byte, long bool) {
	if long {
		w.data = append(w.data, 0)
	}
	w.data = append(w.data, 0, 0, 1, kind<<1, 1)
	w.zeros = 0
}

// number converts a condition to a bit.
//
// Parameters:
//   - value: the condition.
func number(value bool) uint32 {
	if value {
		return 1
	}
	return 0
}

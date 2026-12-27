// Copyright (c) 2017-2023, The rav1e contributors. All rights reserved
// Copyright 2026 The PictureMagic authors
//
// This source code is subject to the terms of the BSD 2 Clause License. It is in the file LICENSE of this directory.

// Changed: ported to Go from ec.rs and context/cdf_context.rs in rav1e 0.8.0.

package rav1e

import "math/bits"

// interval is the part of the range of the coder for one symbol.
type interval struct {
	high, low uint16 // The limits, from 32768 to 0. The high one belongs to the symbol before.
	left      uint16 // The number of symbols from this one to the last one.
}

// symbols counts the bits of the symbols that a block needs. It can also keep the symbols, to write them later.
type symbols struct {
	size int // The number of full bits.
	rang uint32
	keep bool // Keep the symbols in list.
	list []interval
}

// place is a position in [symbols].
type place struct {
	size, count int
	rang        uint32
}

// newSymbols makes an empty list.
//
// Parameters:
//   - keep: keep the symbols. If not, the result only counts the bits.
func newSymbols(keep bool) *symbols {
	return &symbols{rang: 0x8000, keep: keep}
}

// reset removes all symbols.
func (s *symbols) reset() {
	s.size, s.rang, s.list = 0, 0x8000, s.list[:0]
}

// place returns the present position.
func (s *symbols) place() place {
	return place{s.size, len(s.list), s.rang}
}

// back removes the symbols after a position.
func (s *symbols) back(p place) {
	s.size, s.rang, s.list = p.size, p.rang, s.list[:p.count]
}

// split returns the distance of an interval from the end of the range, and its size.
//
// Parameters:
//   - rang: the size of the range.
//   - v: the interval.
func split(rang uint32, v interval) (start, size uint32) {
	high := rang
	if v.high < 32768 {
		high = (rang>>8)*uint32(v.high>>6)>>1 + 4*uint32(v.left)
	}
	return rang - high, high - (rang>>8)*uint32(v.low>>6)>>1 - 4*uint32(v.left-1)
}

// add adds a symbol.
//
// Parameters:
//   - v: the interval of the symbol.
func (s *symbols) add(v interval) {
	_, size := split(s.rang, v)
	shift := bits.LeadingZeros16(uint16(size))
	s.size += shift
	s.rang = size << shift
	if s.keep {
		s.list = append(s.list, v)
	}
}

// bit adds a bit. The two values have the same probability.
//
// Parameters:
//   - v: the bit.
func (s *symbols) bit(v uint32) {
	if v == 0 {
		s.add(interval{32768, 16384, 2})
	} else {
		s.add(interval{16384, 0, 1})
	}
}

// golomb adds a number of any size.
//
// Parameters:
//   - v: the number.
func (s *symbols) golomb(v uint32) {
	v++
	length := bits.Len32(v)
	for range length - 1 {
		s.bit(0)
	}
	for i := length - 1; i >= 0; i-- {
		s.bit(v >> i & 1)
	}
}

// cost returns the size of the symbols in units of 1/8 bit.
func (s *symbols) cost() int {
	part, r := 0, s.rang
	for range 3 {
		r = r * r >> 15
		b := r >> 16
		part = part<<1 | int(b)
		r >>= b
	}
	return (s.size+1)<<3 - part
}

// coder writes symbols as bytes.
type coder struct {
	low   uint32
	rang  uint32
	count int
	bytes []uint16 // The bytes before the program adds the carry bits.
}

// newCoder makes a coder.
func newCoder() *coder {
	return &coder{rang: 0x8000, count: -9}
}

// add writes a symbol.
//
// Parameters:
//   - v: the interval of the symbol.
func (c *coder) add(v interval) {
	start, size := split(c.rang, v)
	low := c.low + start
	shift := bits.LeadingZeros16(uint16(size))
	count := c.count
	next := count + shift
	if next >= 0 {
		count += 16
		mask := uint32(1)<<count - 1
		if next >= 8 {
			c.bytes = append(c.bytes, uint16(low>>count))
			low &= mask
			count -= 8
			mask >>= 8
		}
		c.bytes = append(c.bytes, uint16(low>>count))
		next = count + shift - 24
		low &= mask
	}
	c.low, c.rang, c.count = low<<shift, size<<shift, next
}

// finish returns all bytes.
func (c *coder) finish() []byte {
	const mask = 0x3FFF
	count := c.count
	end := (c.low+mask)&^mask | (mask + 1)
	for left, keep := count+10, uint32(1)<<(count+16)-1; left > 0; left -= 8 {
		c.bytes = append(c.bytes, uint16(end>>(count+16)))
		end &= keep
		count -= 8
		keep >>= 8
	}
	out := make([]byte, len(c.bytes))
	carry := uint32(0)
	for i := len(out) - 1; i >= 0; i-- {
		carry += uint32(c.bytes[i])
		out[i] = byte(carry)
		carry >>= 8
	}
	return out
}

// These are the numbers of values that a [change] keeps. A table is in one of the two groups.
const (
	fewValues  = 4
	manyValues = 16
)

// change has the values of a part of a [model] before the change of a table.
type change[T [fewValues]uint16 | [manyValues]uint16] struct {
	values   T
	at, size int // The position and the size of the table.
}

// model has the probabilities of the symbols. Each table has the probabilities of the later symbols, and then the number of its
// changes. The model can go back to an earlier state.
type model struct {
	tables [modelSize + manyValues]uint16
	small  []change[[fewValues]uint16]
	large  []change[[manyValues]uint16]
}

// newModel makes the model for the start of a tile.
//
// Parameters:
//   - quantizer: the quantizer of the image.
func newModel(quantizer int) *model {
	m := &model{}
	group := 3
	switch {
	case quantizer <= 20:
		group = 0
	case quantizer <= 60:
		group = 1
	case quantizer <= 120:
		group = 2
	}
	copy(m.tables[:], firstModel[:])
	copy(m.tables[modelLevels:], firstLevels[group][:])
	return m
}

// table returns a table without the number of its changes.
//
// Parameters:
//   - at: the position of the table.
//   - size: the number of its values, with the number of the changes.
func (m *model) table(at, size int) []uint16 {
	return m.tables[at : at+size-1]
}

// forget makes the present state the first state to which the model can go back.
func (m *model) forget() {
	m.small, m.large = m.small[:0], m.large[:0]
}

// back goes back to an earlier state.
//
// Parameters:
//   - small, large: the numbers of the changes at that state.
func (m *model) back(small, large int) {
	for i := len(m.small) - 1; i >= small; i-- {
		c := &m.small[i]
		copy(m.tables[c.at:], c.values[:c.size])
	}
	for i := len(m.large) - 1; i >= large; i-- {
		c := &m.large[i]
		copy(m.tables[c.at:], c.values[:c.size])
	}
	m.small, m.large = m.small[:small], m.large[:large]
}

// add adds a symbol to a list, and changes the table of the symbol.
//
// Parameters:
//   - to: the list.
//   - symbol: the symbol.
//   - at, size: the position of the table, and the number of its values.
func (m *model) add(to *symbols, symbol, at, size int) {
	table := m.tables[at : at+size]
	high := uint16(32768)
	if symbol > 0 {
		high = table[symbol-1]
	}
	to.add(interval{high, table[symbol], uint16(size - symbol)})

	if size <= fewValues {
		m.small = append(m.small, change[[fewValues]uint16]{[fewValues]uint16(m.tables[at:]), at, size})
	} else {
		m.large = append(m.large, change[[manyValues]uint16]{[manyValues]uint16(m.tables[at:]), at, size})
	}
	count := &table[size-1]
	rate := 3 + min(size>>1, 2) + int(*count>>4)
	*count += 1 - *count>>5
	for i := range table[:size-1] {
		if i >= symbol {
			table[i] -= table[i] >> rate
		} else {
			table[i] += (32768 - table[i]) >> rate
		}
	}
}

// Copyright 2010-2016 Jon Sneyers and Pieter Wuille
// Copyright 2026 The PictureMagic authors
//
// Licensed under the Apache License, Version 2.0 (the "License"); you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software distributed under the License is distributed on an
// "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied. See the License for the specific
// language governing permissions and limitations under the License.

// Changed: ported to Go from maniac/rac.hpp, maniac/chance.cpp and maniac/symbol.hpp in FLIF 0.3. The same functions also write.

package codec

import "math/bits"

const (
	fullRange    = 1 << 24 // The range of a new coder.
	smallRange   = 1 << 16 // A range that is not larger than this gets one more byte.
	chanceBits   = 12
	chanceValues = 1 << chanceBits
	lastBytes    = 3 // The number of bytes that the reader has in advance.
)

// coder reads or writes bits with a range coder. The functions for the format get the value that the writer must write, and return the
// value that is in the file. Thus one function is sufficient for the two directions, and the two directions always agree.
type coder struct {
	writes bool
	size   uint32 // The current range.
	low    uint32 // The position in the range. A writer has a carry bit in bit 24.
	data   []byte // The file. A writer appends to it.
	next   int    // The position of the next byte of a reader.
}

// newReader returns a coder that reads.
//
// Parameters:
//   - data: the part of the file after the header.
func newReader(data []byte) *coder {
	c := &coder{size: fullRange, data: data}
	for range lastBytes {
		c.low = c.low<<8 | c.input()
	}
	return c
}

// newWriter returns a coder that writes.
//
// Parameters:
//   - data: the header of the file.
func newWriter(data []byte) *coder { return &coder{writes: true, size: fullRange, data: data} }

// input returns the next byte of a reader. After the end of the file, the bytes have the value 255.
func (c *coder) input() uint32 {
	c.next++
	if c.next > len(c.data) {
		return 255
	}
	return uint32(c.data[c.next-1])
}

// short tells if a reader needed more data than the file has.
func (c *coder) short() bool { return !c.writes && c.next > len(c.data) }

// output writes the highest byte of the position. A carry changes the bytes before it.
func (c *coder) output() {
	if c.low >= fullRange {
		i := len(c.data) - 1
		for ; c.data[i] == 255; i-- {
			c.data[i] = 0
		}
		c.data[i]++
	}
	c.data = append(c.data, byte(c.low>>16))
	c.low = c.low & 0xffff << 8
}

// finish writes the last bytes, and returns the file.
func (c *coder) finish() []byte {
	for range lastBytes + 2 {
		c.output()
	}
	return c.data
}

// split codes one bit.
//
// Parameters:
//   - one: the part of the range for the value true.
//   - bit: the value to write.
func (c *coder) split(one uint32, bit bool) bool {
	rest := c.size - one
	if !c.writes {
		bit = c.low >= rest
	}
	switch {
	case !bit:
		c.size = rest
	case c.writes:
		c.low += rest
		c.size = one
	default:
		c.low -= rest
		c.size = one
	}
	for c.size <= smallRange {
		c.size <<= 8
		if c.writes {
			c.output()
		} else {
			c.low = c.low<<8 | c.input()
		}
	}
	return bit
}

// bit codes a bit for which the two values have the same chance.
//
// Parameters:
//   - bit: the value to write.
func (c *coder) bit(bit bool) bool { return c.split(c.size>>1, bit) }

// uniform codes a number for which all values have the same chance.
//
// Parameters:
//   - low, high: the range of the number.
//   - v: the value to write.
func (c *coder) uniform(low, high, v int32) int32 {
	for low < high {
		middle := low + (high-low)/2
		if c.bit(v > middle) {
			low = middle + 1
		} else {
			high = middle
		}
	}
	return low
}

// flag codes a bit as a number.
//
// Parameters:
//   - v: the value to write.
func (c *coder) flag(v bool) bool { return c.uniform(0, 1, number(v)) == 1 }

// number returns 1 for the value true, and 0 for the value false.
func number(v bool) int32 {
	if v {
		return 1
	}
	return 0
}

// adaptation has the chance of the value true after each bit. The first index is the bit, and the second one is the chance before it.
type adaptation [2][chanceValues]uint16

// These are the parameters of the adaptation that most parts of a file use.
const (
	usualCut   = 2
	usualSpeed = 0xffffffff / 19
)

var usualAdaptation = newAdaptation(usualCut, usualSpeed)

// newAdaptation makes the table for the changes of the chances.
//
// Parameters:
//   - cut: the distance of the smallest and the largest chance from 0 and 1.
//   - speed: the speed of the change, as a part of 2^32.
func newAdaptation(cut int, speed uint32) *adaptation {
	const one, half = 1 << 32, 1 << 31
	a, largest := new(adaptation), uint64(chanceValues-cut)
	grow := func(p uint64) uint64 { return p + ((one-p)*uint64(speed)+half)>>32 }
	round := func(p uint64) uint64 { return (chanceValues*p + half) >> 32 }
	last, p := uint64(0), uint64(half)
	for range chanceValues / 2 {
		next := max(round(p), last+1)
		if last > 0 && last < chanceValues && next <= largest {
			a[1][last] = uint16(next)
		}
		p, last = grow(p), next
	}
	for i := uint64(cut); i <= largest; i++ {
		if a[1][i] == 0 {
			a[1][i] = uint16(min(max(round(grow((i*one+chanceValues/2)/chanceValues)), i+1), largest))
		}
	}
	for i := 1; i < chanceValues; i++ {
		if up := a[1][chanceValues-i]; up > 0 {
			a[0][i] = chanceValues - up
		}
	}
	return a
}

const (
	exponents = 17 // The largest number of bits in a value.
	mantissas = 18
)

// chances has the chances for the parts of a number.
type chances struct {
	zero, sign uint16
	exponent   [2 * exponents]uint16 // The second index in each pair is for positive numbers.
	mantissa   [mantissas]uint16
}

// firstChances has the chances at the start.
var firstChances = chances{
	zero: 1000, sign: 2048,
	exponent: [2 * exponents]uint16{1000, 1000, 1200, 1200, 1500, 1500, 1750, 1750, 2000, 2000, 2300, 2300, 2800, 2800, 2400, 2400, 2300, 2300,
		2048, 2048, 2048, 2048, 2048, 2048, 2048, 2048, 2048, 2048, 2048, 2048, 2048, 2048, 2048, 2048},
	mantissa: [mantissas]uint16{1900, 1850, 1800, 1750, 1650, 1600, 1600, 2048, 2048, 2048, 2048, 2048, 2048, 2048, 2048, 2048, 2048, 2048},
}

// guess codes a bit with a chance, and changes the chance.
//
// Parameters:
//   - chance: the chance of the value true.
//   - a: the table for the change.
//   - bit: the value to write.
func (c *coder) guess(chance *uint16, a *adaptation, bit bool) bool {
	p := *chance % chanceValues
	bit = c.split(uint32((uint64(c.size)*uint64(p)+chanceValues/2)>>chanceBits), bit)
	if bit {
		*chance = a[1][p]
	} else {
		*chance = a[0][p]
	}
	return bit
}

// near codes a number that is often near 0. The range must include 0.
//
// Parameters:
//   - s: the chances.
//   - a: the table for the changes of the chances.
//   - low, high: the range of the number.
//   - v: the value to write.
func (c *coder) near(s *chances, a *adaptation, low, high, v int32) int32 {
	if low == high {
		return low
	}
	if c.guess(&s.zero, a, v == 0) {
		return 0
	}
	positive := low >= 0
	if low < 0 && high > 0 {
		positive = c.guess(&s.sign, a, v > 0)
	}
	size, largest, side := uint32(-v), uint32(-low), 0
	if positive {
		size, largest, side = uint32(v), uint32(high), 1
	}
	e, last := 0, bits.Len32(largest)-1
	for e < last && !c.guess(&s.exponent[2*e+side], a, size>>(e+1) == 0) {
		e++
	}
	have := uint32(1) << e
	for e--; e >= 0; e-- {
		if with := have | 1<<e; with <= largest && c.guess(&s.mantissa[e], a, size>>e&1 == 1) {
			have = with
		}
	}
	if positive {
		return int32(have)
	}
	return -int32(have)
}

// numbers codes numbers that have the same chances.
type numbers struct {
	*coder
	chances
}

// numbers returns a new set of chances.
func (c *coder) numbers() *numbers { return &numbers{c, firstChances} }

// code codes a number. If the range does not include 0, the number is the distance from the nearest end.
//
// Parameters:
//   - low, high: the range of the number.
//   - v: the value to write.
func (n *numbers) code(low, high, v int32) int32 {
	base := min(max(low, 0), high)
	return base + n.near(&n.chances, usualAdaptation, low-base, high-base, v-base)
}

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

package jbig

import "encoding/binary"

// arithmeticState is one state of the estimation of a probability.
type arithmeticState struct {
	interval uint16 // The interval of the less probable value.
	less     uint8  // The next state after the less probable value. The bit 0x80 tells that the two values change their functions.
	more     uint8  // The next state after the more probable value.
}

// arithmeticStates is the table of the recommendations for the estimation.
var arithmeticStates = [113]arithmeticState{
	{0x5a1d, 129, 1}, {0x2586, 14, 2}, {0x1114, 16, 3}, {0x080b, 18, 4}, {0x03d8, 20, 5}, {0x01da, 23, 6}, {0x00e5, 25, 7},
	{0x006f, 28, 8}, {0x0036, 30, 9}, {0x001a, 33, 10}, {0x000d, 35, 11}, {0x0006, 9, 12}, {0x0003, 10, 13},
	{0x0001, 12, 13}, {0x5a7f, 143, 15}, {0x3f25, 36, 16}, {0x2cf2, 38, 17}, {0x207c, 39, 18}, {0x17b9, 40, 19},
	{0x1182, 42, 20}, {0x0cef, 43, 21}, {0x09a1, 45, 22}, {0x072f, 46, 23}, {0x055c, 48, 24}, {0x0406, 49, 25},
	{0x0303, 51, 26}, {0x0240, 52, 27}, {0x01b1, 54, 28}, {0x0144, 56, 29}, {0x00f5, 57, 30}, {0x00b7, 59, 31},
	{0x008a, 60, 32}, {0x0068, 62, 33}, {0x004e, 63, 34}, {0x003b, 32, 35}, {0x002c, 33, 9}, {0x5ae1, 165, 37},
	{0x484c, 64, 38}, {0x3a0d, 65, 39}, {0x2ef1, 67, 40}, {0x261f, 68, 41}, {0x1f33, 69, 42}, {0x19a8, 70, 43},
	{0x1518, 72, 44}, {0x1177, 73, 45}, {0x0e74, 74, 46}, {0x0bfb, 75, 47}, {0x09f8, 77, 48}, {0x0861, 78, 49},
	{0x0706, 79, 50}, {0x05cd, 48, 51}, {0x04de, 50, 52}, {0x040f, 50, 53}, {0x0363, 51, 54}, {0x02d4, 52, 55},
	{0x025c, 53, 56}, {0x01f8, 54, 57}, {0x01a4, 55, 58}, {0x0160, 56, 59}, {0x0125, 57, 60}, {0x00f6, 58, 61},
	{0x00cb, 59, 62}, {0x00ab, 61, 63}, {0x008f, 61, 32}, {0x5b12, 193, 65}, {0x4d04, 80, 66}, {0x412c, 81, 67},
	{0x37d8, 82, 68}, {0x2fe8, 83, 69}, {0x293c, 84, 70}, {0x2379, 86, 71}, {0x1edf, 87, 72}, {0x1aa9, 87, 73},
	{0x174e, 72, 74}, {0x1424, 72, 75}, {0x119c, 74, 76}, {0x0f6b, 74, 77}, {0x0d51, 75, 78}, {0x0bb6, 77, 79},
	{0x0a40, 77, 48}, {0x5832, 208, 81}, {0x4d1c, 88, 82}, {0x438e, 89, 83}, {0x3bdd, 90, 84}, {0x34ee, 91, 85},
	{0x2eae, 92, 86}, {0x299a, 93, 87}, {0x2516, 86, 71}, {0x5570, 216, 89}, {0x4ca9, 95, 90}, {0x44d9, 96, 91},
	{0x3e22, 97, 92}, {0x3824, 99, 93}, {0x32b4, 99, 94}, {0x2e17, 93, 86}, {0x56a8, 223, 96}, {0x4f46, 101, 97},
	{0x47e5, 102, 98}, {0x41cf, 103, 99}, {0x3c3d, 104, 100}, {0x375e, 99, 93}, {0x5231, 105, 102}, {0x4c0f, 106, 103},
	{0x4639, 107, 104}, {0x415e, 103, 99}, {0x5627, 233, 106}, {0x50e7, 108, 107}, {0x4b85, 109, 103}, {0x5597, 110, 109},
	{0x504f, 111, 107}, {0x5a10, 238, 111}, {0x5522, 112, 109}, {0x59eb, 240, 111},
}

// coder writes or reads pixels. The layers use the same functions for the two directions.
type coder interface {
	// bit writes or reads one bit.
	//
	// Parameters:
	//   - state: the state of the probability, which changes. The bit 0x80 is the more probable value.
	//   - value: the bit to write. A decoder ignores it.
	bit(state *uint8, value uint8) uint8
	// writes tells if the pixels are known.
	writes() bool
}

// estimate is the part of the calculation that the encoder and the decoder share.
//
// Parameters:
//   - state: the state, which changes to the next one.
//   - less: tells that the bit has the less probable value.
func estimate(state *uint8, less bool) {
	entry := &arithmeticStates[*state&0x7f]
	if less {
		*state = *state&0x80 ^ entry.less
	} else {
		*state = *state&0x80 | entry.more
	}
}

// decoder reads bits that have an estimated probability.
type decoder struct {
	src      []byte
	code     uint32 // The high 16 bits are the position in the interval.
	interval uint32
	have     int // The number of bits in the low part of code that are from src.
}

// start starts with new data.
//
// Parameters:
//   - src: the data.
func (d *decoder) start(src []byte) {
	d.src, d.interval, d.have = src, 1<<16, 0
	d.code = d.next() << 24
	d.code |= d.next() << 16
}

// next returns the next byte. After the end of the data, the bytes are 0.
func (d *decoder) next() uint32 {
	if len(d.src) == 0 {
		return 0
	}
	v := d.src[0]
	d.src = d.src[1:]
	return uint32(v)
}

// writes implements [coder].
func (d *decoder) writes() bool { return false }

// bit implements [coder].
func (d *decoder) bit(state *uint8, _ uint8) uint8 {
	value, size := *state>>7, uint32(arithmeticStates[*state&0x7f].interval)
	d.interval -= size
	var less bool
	if d.code>>16 < d.interval {
		if d.interval >= 0x8000 {
			return value
		}
		less = d.interval < size // The two values change their intervals if the first one is smaller.
	} else {
		less = d.interval >= size
		d.code -= d.interval << 16
		d.interval = size
	}
	if estimate(state, less); less {
		value ^= 1
	}
	for d.interval < 0x8000 {
		if d.have == 0 {
			d.code |= d.next() << 8
			d.have = 8
		}
		d.interval <<= 1
		d.code <<= 1
		d.have--
	}
	return value
}

// encoder writes bits that have an estimated probability.
type encoder struct {
	out      []byte // The data. The first byte is not a part of the result.
	code     uint32 // The start of the interval. The bits from 19 to 26 are the next byte, and the bit 27 is a carry.
	interval uint32
	need     int // The number of bits before the next byte is complete.
	stack    int // The number of bytes 0xff at the end of the data. A carry can change them, thus they are not in out.
}

// start starts new data.
func (e *encoder) start() { *e = encoder{out: append(e.out[:0], 0), interval: 1 << 16, need: 11} }

// writes implements [coder].
func (e *encoder) writes() bool { return true }

// bit implements [coder].
func (e *encoder) bit(state *uint8, value uint8) uint8 {
	size, less := uint32(arithmeticStates[*state&0x7f].interval), value != *state>>7
	if e.interval -= size; !less && e.interval >= 0x8000 {
		return value
	}
	// The more probable value has the first part of the interval, but only if this part is the larger one.
	if less == (e.interval >= size) {
		e.code += e.interval
		e.interval = size
	}
	estimate(state, less)
	for e.interval < 0x8000 {
		e.interval <<= 1
		e.code <<= 1
		if e.need--; e.need == 0 {
			e.write(e.code >> 19)
			e.code &= 0x7ffff
			e.need = 8
		}
	}
	return value
}

// write writes a byte.
//
// Parameters:
//   - v: the byte and the carry.
func (e *encoder) write(v uint32) {
	if v == 0xff {
		e.stack++
		return
	}
	fill := byte(0xff)
	if v > 0xff {
		e.out[len(e.out)-1]++
		fill = 0
	}
	for ; e.stack > 0; e.stack-- {
		e.out = append(e.out, fill)
	}
	e.out = append(e.out, byte(v))
}

// finish returns the data. The decoder adds the zeros at the end.
func (e *encoder) finish() []byte {
	last := e.code + e.interval - 1
	if v := last &^ 0xffff; v >= e.code { // Of all numbers in the interval, this one has the most zeros at its end.
		e.code = v
	} else {
		e.code = v + 0x8000
	}
	e.code <<= e.need
	e.write(e.code >> 19)
	e.write(e.code >> 11 & 0xff)
	e.write(0) // This writes the bytes of the stack.
	n := len(e.out)
	for n > 1 && e.out[n-1] == 0 {
		n--
	}
	return e.out[1:n]
}

// order is the order of the bytes in a number.
var order = binary.BigEndian

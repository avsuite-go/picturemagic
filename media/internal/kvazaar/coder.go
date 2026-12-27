// Copyright (c) 2021, Tampere University, ITU/ISO/IEC, project contributors
// Copyright 2026 The PictureMagic authors
// All rights reserved.
//
// Use of this source code is governed by the 3-clause BSD license in the file LICENSE of this directory.

// Changed: ported to Go from cabac.c and context.c in Kvazaar 2.3.2.

package kvazaar

// These are the positions of the contexts for each type of bit.
const (
	contextMerge   = 0
	contextOffset  = 1
	contextBypass  = 2
	contextSplit   = 3
	contextPart    = 6
	contextMode    = 7
	contextChroma  = 8
	contextFlag    = 9  // The flag of a block with coefficients: 2 for luma and 4 for chroma.
	contextGroup   = 15 // The flag of a group with coefficients: 2 for luma and 2 for chroma.
	contextNonzero = 19 // 27 for luma and 15 for chroma.
	contextLastX   = 61 // 15 for luma and 15 for chroma.
	contextLastY   = 91
	contextOne     = 121 // 16 for luma and 8 for chroma.
	contextTwo     = 145 // 4 for luma and 2 for chroma.
	contextCount   = 151
)

// contextStarts gives the values from which the program calculates the first states of the contexts.
var contextStarts = [contextCount]uint8{
	153,
	200,
	154,
	139, 141, 157,
	184,
	184,
	63,
	111, 141, 94, 138, 182, 154,
	91, 171, 134, 141,
	111, 111, 125, 110, 110, 94, 124, 108, 124, 107, 125, 141, 179, 153, 125, 107, 125, 141, 179, 153, 125, 107, 125, 141, 179, 153, 125,
	140, 139, 182, 182, 152, 136, 152, 136, 153, 136, 139, 111, 136, 139, 111,
	110, 110, 124, 125, 140, 153, 125, 127, 140, 109, 111, 143, 127, 111, 79,
	108, 123, 63, 154, 154, 154, 154, 154, 154, 154, 154, 154, 154, 154, 154,
	110, 110, 124, 125, 140, 153, 125, 127, 140, 109, 111, 143, 127, 111, 79,
	108, 123, 63, 154, 154, 154, 154, 154, 154, 154, 154, 154, 154, 154, 154,
	140, 92, 137, 138, 140, 152, 138, 139, 153, 74, 149, 92, 139, 107, 122, 152, 140, 179, 166, 182, 140, 227, 122, 197,
	138, 153, 136, 167, 152, 152,
}

// contexts has the states of all the contexts. The lowest bit of a state is the more probable value.
type contexts [contextCount]uint8

// newContexts makes the contexts for the start of an image.
//
// Parameters:
//   - quantizer: the quantizer of the image.
func newContexts(quantizer int) contexts {
	var c contexts
	for i, start := range contextStarts {
		slope, offset := int(start>>4)*5-45, int(start&15)<<3-16
		state := min(max(slope*quantizer>>4+offset, 1), 126)
		if state >= 64 {
			c[i] = uint8((state-64)<<1 + 1)
		} else {
			c[i] = uint8((63 - state) << 1)
		}
	}
	return c
}

// cost is a number of bits in units of 1/32768 bit.
type cost int64

// oneBit is the cost of one bit.
const oneBit cost = 1 << 15

// bits gives a cost as a number of bits.
func (c cost) bits() float64 {
	return float64(c) / float64(oneBit)
}

// coder writes bits with arithmetic coding, or only calculates their cost.
type coder struct {
	contexts contexts
	counting bool // Calculate the cost, and write no data.
	fixed    bool // Do not change the contexts.
	cost     cost

	out      bitWriter
	low      uint32
	size     uint32 // The size of the range.
	left     int    // The number of free bits in low.
	held     byte   // A byte that can change because of a carry.
	heldSize int    // The number of bytes that can change. All of them after the first have the value 255.
}

// reset prepares the coder for the first bit of a part of the file.
func (c *coder) reset() {
	c.low, c.size, c.left, c.held, c.heldSize = 0, 510, 23, 0xff, 0
}

// bit writes one bit.
//
// Parameters:
//   - context: the position of the context.
//   - value: the bit.
func (c *coder) bit(context int, value uint32) {
	state := c.contexts[context]
	if c.counting {
		c.cost += cost(bitCost[(state^uint8(value))&127])
		if !c.fixed {
			c.contexts[context] = nextState(state, value)
		}
		return
	}
	c.contexts[context] = nextState(state, value)
	less := uint32(lessRange[state>>1&63][c.size>>6&3])
	c.size -= less
	if uint32(state&1) != value {
		shift := 0
		for less<<shift < 256 {
			shift++
		}
		c.low = (c.low + c.size) << shift
		c.size = less << shift
		c.left -= shift
	} else {
		if c.size >= 256 {
			return
		}
		c.low <<= 1
		c.size <<= 1
		c.left--
	}
	c.flush()
}

// nextState gives the state of a context after a bit.
//
// Parameters:
//   - state: the state before the bit.
//   - value: the bit.
func nextState(state uint8, value uint32) uint8 {
	if uint32(state&1) == value {
		return nextMore[state&127]
	}
	return nextLess[state&127]
}

// plain writes bits that do not have contexts.
//
// Parameters:
//   - value: the bits.
//   - count: the number of bits.
func (c *coder) plain(value uint32, count int) {
	if c.counting {
		c.cost += cost(count) * oneBit
		return
	}
	for count > 0 {
		n := min(count, 8)
		count -= n
		c.low = c.low<<n + c.size*(value>>count&(1<<n-1))
		c.left -= n
		c.flush()
	}
}

// end writes the flag for the end of a part of the file.
//
// Parameters:
//   - value: the part ends here.
func (c *coder) end(value bool) {
	c.size -= 2
	switch {
	case value:
		c.low = (c.low + c.size) << 7
		c.size = 2 << 7
		c.left -= 7
	case c.size >= 256:
		return
	default:
		c.low <<= 1
		c.size <<= 1
		c.left--
	}
	c.flush()
}

// flush writes a byte when low has sufficient bits.
func (c *coder) flush() {
	if c.left >= 12 {
		return
	}
	lead := c.low >> (24 - c.left)
	c.left += 8
	c.low &= 0xffffffff >> c.left
	switch {
	case lead == 0xff:
		c.heldSize++
	case c.heldSize > 0:
		carry := byte(lead >> 8)
		c.out.byte(c.held + carry)
		for ; c.heldSize > 1; c.heldSize-- {
			c.out.byte(0xff + carry)
		}
		c.held = byte(lead)
	default:
		c.heldSize, c.held = 1, byte(lead)
	}
}

// finish writes the last bits of a part of the file. After it, the writer is at the start of a byte.
func (c *coder) finish() {
	carry := byte(c.low >> (32 - c.left))
	if c.heldSize > 0 || carry > 0 {
		c.out.byte(c.held + carry)
	}
	for ; c.heldSize > 1; c.heldSize-- {
		c.out.byte(0xff + carry)
	}
	c.low &= 1<<(32-c.left) - 1
	c.out.bits(c.low>>8, 24-c.left)
	c.out.finish()
	c.reset()
}

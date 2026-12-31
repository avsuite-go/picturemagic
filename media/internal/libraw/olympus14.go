// Copyright (C) 2024-2025 Alex Tutubalin, LibRaw LLC
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from olympus14.cpp in LibRaw 0.22.3.

package libraw

import (
	"bytes"
	"encoding/binary"
	"math/bits"
)

// omBits reads the bits of a compressed file of an OM System camera. The bits start at the high bit
// of each word of two bytes.
type omBits struct {
	in    *input
	bits  uint32 // the last bits of the file
	count uint32 // the number of bits that are not used
}

// add reads two more bytes. Behind the end of the file they are zero.
func (b *omBits) add() {
	var word [2]byte
	b.in.read(word[:])
	b.bits = b.bits<<16 | uint32(binary.BigEndian.Uint16(word[:]))
	b.count += 16
}

// get reads a number.
//
// Parameters:
//   - n: the number of bits, 0 to 16.
func (b *omBits) get(n uint32) uint32 {
	for b.count < n {
		b.add()
	}
	b.count -= n
	return b.bits >> b.count & (1<<n - 1)
}

// omCoding has the settings of the compression, from the metadata of the file.
type omCoding struct {
	lowBits, modeBits    uint32 // the number of bits of a sample that are not compressed
	noise                int    // the largest difference that uses an average as the prediction
	start                int    // the prediction at the border
	contextShift         int
	flatLimit            int // the largest code of a flat area
	flatCount            int // the number of flat pixels that selects the second set
	bits, base           [2]int
	maxBits, maxHighBits int
}

// omCoding gives the settings from the metadata.
func (lr *libRaw) omCoding() omCoding {
	t := &lr.notes.olympus.coding
	return omCoding{
		lowBits: uint32(t[0]), modeBits: uint32(t[3]), noise: 1 << t[1], start: int(t[2]),
		contextShift: int(t[4]), flatLimit: 1 << (t[5] & 0x1f), flatCount: int(t[6]),
		bits: [2]int{int(t[9]), int(t[7])}, base: [2]int{int(t[0x10]), int(t[8])},
		maxBits: int(t[0x11]), maxHighBits: int(max(1, t[0x12])),
	}
}

// omCode is the code of one sample.
type omCode struct {
	value      int // the difference to the prediction
	size       int // the difference without its sign
	mode, rest int // the bits that are not compressed
}

// read reads the code of a sample.
//
// Parameters:
//   - b: the bits.
//   - width: the number of low bits of the difference.
func (c *omCoding) read(b *omBits, width uint32) omCode {
	negative := b.get(1)
	code := omCode{mode: int(b.get(c.modeBits)), rest: int(b.get(c.lowBits))}
	high := uint32(0)
	for b.get(1) == 0 {
		if high++; int(high) == c.maxHighBits {
			high = b.get(15 - width)
			b.get(1)
			break
		}
	}
	size := b.get(width) | high<<width
	code.size, code.value = int(int32(size)), int(int32(size^-negative))
	return code
}

// omPrediction predicts a sample.
//
// Parameters:
//   - w, n, nw: the samples of the same color on the left, above, and above on the left.
//   - noise: the largest difference that uses the average.
func omPrediction(w, n, nw, noise int) int {
	switch {
	case w >= n && nw >= w, w < n && nw <= w:
		return n
	case w >= n && nw <= n, w < n && nw >= n:
		return w
	case abs(n-nw) > noise:
		return n + w - nw
	case abs(w-nw) <= noise:
		return (n + w) >> 1
	}
	return n + w - nw
}

// omColor has the values of the last sample of a color in the row.
type omColor struct {
	sample int // the sample
	size   int // the size of its difference
	bias   int // a correction for the next difference
	flat   int // the number of small differences before the sample
}

// width gives the number of low bits of the next difference.
//
// Parameters:
//   - last: the last sample of the color, or nil at the start of the row.
func (c *omCoding) width(last *omColor) int {
	if last == nil {
		return min(c.bits[0], c.maxBits)
	}
	set := b2i(last.flat >= c.flatCount)
	return min(c.bits[set]+max(bits.Len16(uint16(last.size))-c.base[set], -1)+1, c.maxBits)
}

// olympusLoadRaw decodes the compressed files of OM System cameras with 14 bits.
func (lr *libRaw) olympusLoadRaw() {
	in := lr.source.input
	size, number := int(lr.notes.olympus.coding[0x13]), uint64(0)
	for range size {
		number = number<<8 | uint64(byte(in.getChar()))
	}
	if size <= 0 || number != 1 || !bytes.Equal(in.next(2), []byte{0, 0}) {
		panic(errCorrupt)
	}
	c, stream := lr.omCoding(), omBits{in: in}
	limit, width := uint16(1<<lr.notes.olympus.validBits), lr.sizes.rawWidth
	raw := lr.rawData.rawImage
	var colors [2]omColor
	for row := range lr.sizes.rawHeight {
		for col := range width {
			at := row*width + col
			color := &colors[col&1]
			w, n, nw := c.start, c.start, c.start
			last := color
			if col < 2 {
				colors[col], last = omColor{}, nil
			} else {
				w = color.sample
				color.flat = pick(color.size <= c.flatLimit, color.flat+1, 0)
			}
			if row >= 2 {
				n = int(raw[at-2*width]) >> c.lowBits
				if col >= 2 {
					nw = int(raw[at-2*width-2]) >> c.lowBits
				}
			}
			lowBits := c.width(last)
			if lowBits >= 16 {
				panic(errCorrupt)
			}
			code := c.read(&stream, uint32(max(lowBits, 0)))
			color.size = code.size
			diff, bias := code.value, 0
			switch c.modeBits {
			case 0:
			case 1:
				diff = code.mode + 2*(color.bias+diff)
				bias = color.bias + diff>>1
			default:
				diff = code.mode + 4*(color.bias+diff)
				bias = diff>>1&^1 + color.bias + diff>>2
			}
			color.bias = 0
			if c.contextShift != 15 {
				color.bias = bias >> c.contextShift
			}
			color.sample = diff + omPrediction(w, n, nw, c.noise)
			raw[at] = uint16(code.rest + color.sample<<c.lowBits)
			if raw[at] > limit && col >= lr.sizes.width {
				lr.derror()
			}
		}
	}
}

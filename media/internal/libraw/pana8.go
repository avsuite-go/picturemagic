// Copyright (C) 2022 Alex Tutubalin, LibRaw LLC
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from pana8.cpp in LibRaw 0.22.3.

package libraw

import (
	"encoding/binary"
	"math/bits"
)

// pana8Code tells how to read the difference of a sample.
type pana8Code struct {
	length int // the number of bits of the Huffman code
	size   int // the number of bits of the difference
	shift  int // the number of the lowest bits that the file does not have
}

// pana8Decoder has the tables for the Panasonic files with the encoding 8.
type pana8Decoder struct {
	codes   [18]pana8Code // The last entry is for data that is not a code.
	masks   [17]uint16
	values  [17]uint16
	index   []byte // The number of the code for the next 16 bits.
	initial [4]int
	largest int
	gamma   []uint16 // The tone curve, or nil.
}

// newPana8Decoder makes the tables from the tags of a file.
//
// Parameters:
//   - tags: the tags.
func newPana8Decoder(tags *pana8Tags) *pana8Decoder {
	d := &pana8Decoder{largest: int(tags.tag3B), index: make([]byte, 0x10000)}
	for i, v := range tags.initial {
		d.initial[i] = int(v)
	}
	d.codes[17].size = 17
	for i := range d.masks {
		c := pana8Code{length: int(tags.tag40a[i] & 0x1f), size: i, shift: int(tags.tag41[i] & 0x1f)}
		if c.length > 16 {
			panic(errCorrupt)
		}
		d.codes[i] = c
		d.masks[i] = 0xffff << (16 - c.length)
		d.values[i] = tags.tag40b[i] << (16 - c.length)
	}
	for v := range d.index {
		n := 0
		for n < 17 && uint16(v)&d.masks[n] != d.values[n] {
			n++
		}
		d.index[v] = byte(n)
	}
	gamma, same := make([]uint16, 0x10000), true
	for v := range gamma {
		gamma[v] = tags.gamma(uint32(v))
		same = same && int(gamma[v]) == v
	}
	if !same {
		d.gamma = gamma
	}
	return d
}

// gamma gives the value of the tone curve, that has six straight parts.
//
// Parameters:
//   - v: the position on the curve.
func (t *pana8Tags) gamma(v uint32) uint16 {
	part := 0
	for part < 5 && v >= uint32(t.tag3A[part+1]) {
		part++
	}
	slope := t.tag39[part]
	out := v - uint32(t.tag3A[part])
	switch n := slope & 0xf; {
	case slope&0x1f == 0x1f:
		out = 0
		if part == 5 {
			out = 0xffff
		}
	case slope&0x10 != 0:
		out <<= n
	case n == 0xf:
		out = 0
	case n != 0:
		out = (out + 1<<(n-1)) >> n
	}
	return uint16(min(out, uint32(t.tag3B)))
}

// panasonicC8LoadRaw decodes the Panasonic files with the encoding 8. They have up to five vertical stripes.
func (lr *libRaw) panasonicC8LoadRaw() {
	tags := &lr.unpacker.pana8
	count := int(tags.stripeCount)
	if count > len(tags.stripeWidth) {
		panic(errCorrupt)
	}
	total := 0
	for i := range count {
		width, size := int(tags.stripeWidth[i]), int64(tags.stripeCompressedSize[i]+7)/8
		if int(tags.stripeHeight[i]) != lr.sizes.rawHeight || int(tags.stripeLeft[i])+width > lr.sizes.rawWidth ||
			tags.stripeOffsets[i] < 0 || tags.stripeOffsets[i]+size > lr.source.input.size() || size < 9 || width < 2 {
			panic(errCorrupt)
		}
		total += width
	}
	if total != lr.sizes.rawWidth {
		panic(errCorrupt)
	}
	d := newPana8Decoder(tags)
	each(count, func(i int) {
		data := lr.source.input.data[tags.stripeOffsets[i]:][:(tags.stripeCompressedSize[i]+7)/8]
		d.decode(data, lr.rawData.rawImage[tags.stripeLeft[i]:], lr.sizes.rawWidth, int(tags.stripeWidth[i]), lr.sizes.rawHeight)
	})
}

// decode decodes one stripe. The samples are in blocks of 2×2, and each block has the differences to the block before.
//
// Parameters:
//   - data: the data of the stripe; the bits of a byte start at the lowest one.
//   - to: the raw data, from the first sample of the stripe.
//   - stride: the number of samples in a row of the raw data.
//   - width: the width of the stripe.
//   - height: the height of the stripe.
func (d *pana8Decoder) decode(data []byte, to []uint16, stride, width, height int) {
	stream := make([]byte, len(data)+16)
	for i, b := range data {
		stream[i] = bits.Reverse8(b)
	}
	end := len(data) * 8
	pos := 0
	first := d.initial
	for row := 0; row+1 < height; row += 2 {
		line, below := to[row*stride:], to[(row+1)*stride:]
		block := first
		for col := 0; col+1 < width; col += 2 {
			if pos > end {
				panic(errCorrupt)
			}
			for _, c := range [4]int{0, 2, 1, 3} {
				word := binary.BigEndian.Uint64(stream[pos>>3:]) << (pos & 7)
				code := &d.codes[d.index[word>>48]]
				word <<= code.length
				n := max(code.size-code.shift, 0)
				diff := int(uint16(word >> (64 - n) << code.shift))
				if word>>63 == 0 && code.size != 0 {
					diff -= 1 << code.size
					if code.shift == 0 {
						diff++
					}
				}
				if code.shift != 0 {
					diff += 1 << (code.shift - 1)
				}
				block[c] = max(0, min(block[c]+diff, d.largest))
				pos += code.length + n
			}
			if col == 0 {
				first = block
			}
			out := [4]uint16{uint16(block[0]), uint16(block[1]), uint16(block[2]), uint16(block[3])}
			if d.gamma != nil {
				for i, v := range out {
					out[i] = d.gamma[v]
				}
			}
			line[col], line[col+1], below[col], below[col+1] = out[0], out[1], out[2], out[3]
		}
	}
}

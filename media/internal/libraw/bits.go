// Copyright 2019-2025 LibRaw LLC (info@libraw.org)
// Copyright (dcraw.c) 1997-2018 by Dave Coffin
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from read_utils.cpp, generic.cpp and utils_dcraw.cpp in LibRaw 0.22.3.

package libraw

// resetBits removes the bits that the decoder read before.
func (lr *libRaw) resetBits() { lr.tls.getbits = bitState[uint32]{} }

// fillBits reads bytes until there are enough bits. In JPEG data, a marker stops it.
//
// Parameters:
//   - nbits: the number of bits.
func (lr *libRaw) fillBits(nbits int) {
	b, in := &lr.tls.getbits, lr.source.input
	for !b.reset && b.vbits < nbits {
		if in.pos >= int64(len(in.data)) {
			return
		}
		c := in.data[in.pos]
		in.pos++
		if c == 0xff && lr.unpacker.zeroAfterFf != 0 && in.getChar() != 0 {
			b.reset = true
			return
		}
		b.bitbuf = b.bitbuf<<8 | uint32(c)
		b.vbits += 8
	}
}

// peekBits gives the next bits and keeps the position. Behind the end of the data it gives 0.
//
// Parameters:
//   - nbits: the number of bits, 1 to 25.
func (lr *libRaw) peekBits(nbits int) uint32 {
	b := &lr.tls.getbits
	if b.vbits < nbits {
		if b.vbits < 0 {
			return 0
		}
		lr.fillBits(nbits)
		if b.vbits == 0 {
			return 0
		}
	}
	return b.bitbuf << (32 - uint(b.vbits)) >> (32 - uint(nbits))
}

// skipBits moves the position.
//
// Parameters:
//   - nbits: the number of bits.
func (lr *libRaw) skipBits(nbits int) {
	if lr.tls.getbits.vbits -= nbits; lr.tls.getbits.vbits < 0 {
		lr.derror()
	}
}

// getbits reads bits.
//
// Parameters:
//   - nbits: the number of bits, 0 to 25.
func (lr *libRaw) getbits(nbits int) uint32 {
	if nbits <= 0 || nbits > 25 || lr.tls.getbits.vbits < 0 {
		return 0
	}
	c := lr.peekBits(nbits)
	lr.skipBits(nbits)
	return c
}

// gethuff reads a value with a Huffman table.
//
// Parameters:
//   - huff: the table. The first entry is the largest number of bits of a code. The other entries have
//     the number of bits and the value.
func (lr *libRaw) gethuff(huff []uint16) int { return lr.gethuffN(int(huff[0]), huff[1:]) }

// gethuffN reads a value with a Huffman table that has no entry for its size.
//
// Parameters:
//   - nbits: the largest number of bits of a code.
//   - huff: the table. An entry has the number of bits and the value.
func (lr *libRaw) gethuffN(nbits int, huff []uint16) int {
	if nbits <= 0 || nbits > 25 || lr.tls.getbits.vbits < 0 {
		return 0
	}
	c := huff[lr.peekBits(nbits)]
	lr.skipBits(int(c >> 8))
	return int(byte(c))
}

// signExtend changes the bits of a JPEG difference to a number with a sign.
//
// Parameters:
//   - v: the bits.
//   - length: the number of bits.
func signExtend(v, length int) int {
	if length > 0 && v&(1<<(length-1)) == 0 {
		v -= 1<<length - 1
	}
	return v
}

// repeatDecoder makes a Huffman table from its codes in their order.
//
// Parameters:
//   - bits: the largest number of bits of a code.
//   - codes: the number of bits and the value of each code.
func repeatDecoder(bits int, codes []uint16) []uint16 {
	huff := make([]uint16, 1, 1+1<<bits)
	huff[0] = uint16(bits)
	for _, c := range codes {
		for range 1 << bits >> (c >> 8) {
			huff = append(huff, c)
		}
	}
	return append(huff, make([]uint16, max(0, 1+1<<bits-len(huff)))...)
}

// resetPhaseOneBits removes the 32-bit words that the decoder read before.
func (lr *libRaw) resetPhaseOneBits() { lr.tls.ph1Bits = bitState[uint64]{} }

// makeDecoderRef makes a Huffman table from a table of a JPEG file, and moves the source behind the table.
//
// The first item of the result is the largest number of bits. The others have the number of bits and the value.
//
// Parameters:
//   - source: 16 bytes with the number of codes of each length, and the values of the codes.
func makeDecoderRef(source *[]byte) []uint16 {
	src := *source
	if len(src) < 16 {
		panic(errCorrupt)
	}
	count, values := src[:16], src[16:]
	bits := 16
	for bits > 0 && count[bits-1] == 0 {
		bits--
	}
	huff := make([]uint16, 1+1<<bits)
	huff[0] = uint16(bits)
	h := 1
	for length := 1; length <= bits; length++ {
		for range count[length-1] {
			if len(values) == 0 {
				panic(errCorrupt)
			}
			for range 1 << (bits - length) {
				if h < len(huff) {
					huff[h] = uint16(length)<<8 | uint16(values[0])
					h++
				}
			}
			values = values[1:]
		}
	}
	*source = values
	return huff
}

// makeDecoder makes a Huffman table from a table of a JPEG file.
//
// Parameters:
//   - source: 16 bytes with the number of codes of each length, and the values of the codes.
func makeDecoder(source []byte) []uint16 { return makeDecoderRef(&source) }

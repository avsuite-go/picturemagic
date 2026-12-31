// Copyright 2019-2025 LibRaw LLC (info@libraw.org)
// Copyright (dcraw.c) 1997-2018 by Dave Coffin
// Copyright 2019-2022 LibRaw LLC (info@libraw.org)
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from decoders_dcraw.cpp and decoders_libraw.cpp in LibRaw 0.22.3.

package libraw

import "encoding/binary"

// panaReader reads the blocks of 16384 bytes of a Panasonic file. The data of a block can start in its middle.
type panaReader struct {
	in    *input
	start int
	buf   [0x4002]byte
	pos   int
}

// newPanaReader makes a reader at the current position of the file.
func (lr *libRaw) newPanaReader() *panaReader {
	if lr.unpacker.loadFlags > 0x4000 {
		panic(errCorrupt)
	}
	return &panaReader{in: lr.source.input, start: int(lr.unpacker.loadFlags)}
}

// fill reads the next bytes.
//
// Parameters:
//   - num: the number of bits that are necessary.
func (s *jpegBits) fill(num uint32) {
	if !s.finished {
		if s.pos+4 <= len(s.buffer) {
			b := s.buffer[s.pos : s.pos+4]
			if b[0] != 0xff && b[1] != 0xff && b[2] != 0xff && b[3] != 0xff {
				s.bits = s.bits<<32 | uint64(b[0])<<24 | uint64(b[1])<<16 | uint64(b[2])<<8 | uint64(b[3])
				s.pos += 4
				s.nbits += 32
				return
			}
		}
		for n := 0; n < 4 && !s.finished; n++ {
			var c byte
			switch {
			case s.pos >= len(s.buffer):
				s.finished = true
			case s.buffer[s.pos] != 0xff:
				c = s.buffer[s.pos]
			case s.pos+1 < len(s.buffer) && s.buffer[s.pos+1] == 0:
				s.pos++
				c = 0xff
			default:
				s.finished = true
			}
			s.bits = s.bits<<8 | uint64(c)
			s.pos++
			s.nbits += 8
		}
	}
	if num > s.nbits {
		s.bits <<= 32
		s.nbits += 32
	}
}

// fill reads bytes into the bit buffer.
func (b *fujiBlock) fill() {
	if len(b.data) >= 8 {
		n := (64 - b.available) >> 3
		b.buffer |= binary.BigEndian.Uint64(b.data) >> b.available
		b.available += n * 8
		b.data = b.data[n:]
		b.buffer &= ^uint64(0) << (64 - b.available)
		return
	}
	for b.available <= 56 {
		if len(b.data) > 0 {
			b.buffer |= uint64(b.data[0]) << (56 - b.available)
			b.data = b.data[1:]
		} else if b.missing++; b.missing > 16 {
			panic(errEnd)
		}
		b.available += 8
	}
}

// fill reads the next block if the current one is empty.
func (p *panaReader) fill() {
	if p.pos == 0 {
		p.in.read(p.buf[p.start:0x4000])
		p.in.read(p.buf[:p.start])
	}
}

// fill reads more data.
func (b *crxBits) fill() {
	if b.pos+4 <= len(b.data) {
		b.value |= uint64(binary.BigEndian.Uint32(b.data[b.pos:])) << (32 - b.count)
		b.count += 32
		b.pos += 4
		return
	}
	for ; b.count <= 56 && b.pos < len(b.data); b.pos++ {
		b.value |= uint64(b.data[b.pos]) << (56 - b.count)
		b.count += 8
	}
}

// bytes gives the next 16 bytes.
func (p *panaReader) bytes() []byte {
	p.fill()
	b := p.buf[p.pos:][:16]
	p.pos = (p.pos + 16) & 0x3fff
	return b
}

// bits gives the next bits. The bits of a block start at its end.
//
// Parameters:
//   - n: the number of bits.
func (p *panaReader) bits(n int) int {
	p.fill()
	p.pos = (p.pos - n) & 0x1ffff
	at := p.pos>>3 ^ 0x3ff0
	return (int(p.buf[at]) | int(p.buf[at+1])<<8) >> (p.pos & 7) & (1<<n - 1)
}

// panasonicLoadRaw decodes the older Panasonic files.
func (lr *libRaw) panasonicLoadRaw() {
	reader := lr.newPanaReader()
	if lr.unpacker.panaEncoding == 5 {
		lr.panasonicBlocks(reader)
		return
	}
	if lr.unpacker.loadFlags >= 0x4000 {
		panic(errCorrupt)
	}
	for row := range lr.sizes.rawHeight {
		line := lr.rawData.rawImage[row*lr.sizes.rawWidth:][:lr.sizes.rawWidth]
		var pred, nonZero [2]int
		shift := 0
		for col := range line {
			i := col % 14
			if i == 0 {
				pred, nonZero = [2]int{}, [2]int{}
			}
			if i%3 == 2 {
				shift = 4 >> (3 - reader.bits(2))
			}
			p := &pred[i&1]
			if nonZero[i&1] != 0 {
				if v := reader.bits(8); v != 0 {
					*p -= 0x80 << shift
					if *p < 0 || shift == 4 {
						*p &= 1<<shift - 1
					}
					*p += v << shift
				}
			} else if nonZero[i&1] = reader.bits(8); nonZero[i&1] != 0 || i > 11 {
				*p = nonZero[i&1]<<4 | reader.bits(4)
			}
			line[col] = uint16(pred[col&1])
			if line[col] > 4098 && col < lr.sizes.width && row < lr.sizes.height {
				lr.derror()
			}
		}
	}
}

// panasonicBlocks decodes Panasonic files that store nine 14-bit samples or ten 12-bit samples in 16 bytes.
//
// Parameters:
//   - reader: the data.
func (lr *libRaw) panasonicBlocks(reader *panaReader) {
	depth, count := 14, 9
	if lr.unpacker.panaBpp == 12 {
		depth, count = 12, 10
	} else if lr.unpacker.panaBpp != 14 {
		return
	}
	mask := uint64(1)<<depth - 1
	for row := range lr.sizes.rawHeight {
		for col := 0; col < lr.sizes.rawWidth; col += count {
			b := reader.bytes()
			lo, hi := binary.LittleEndian.Uint64(b), binary.LittleEndian.Uint64(b[8:])
			line := lr.rawData.rawImage[row*lr.sizes.rawWidth+col:]
			for i := range min(count, len(line)) {
				line[i] = uint16(lo & mask)
				lo = lo>>depth | hi<<(64-depth)
				hi >>= depth
			}
		}
	}
}

// panasonicC6LoadRaw decodes Panasonic files that store 11 samples with 14 bits, or 14 samples with 12 bits, in 16 bytes.
func (lr *libRaw) panasonicC6LoadRaw() {
	depth, count := 14, 11
	if lr.unpacker.panaBpp == 12 {
		depth, count = 12, 14
	}
	lr.eachBlockRow(count, func(b []byte, line []uint16) { panasonicC6Block(b, line, depth) })
}

// panasonicC7LoadRaw reads Panasonic files that store nine 14-bit samples or ten 12-bit samples in 16 bytes.
func (lr *libRaw) panasonicC7LoadRaw() {
	depth, count := 12, 10
	if lr.unpacker.panaBpp == 14 {
		depth, count = 14, 9
	}
	lr.eachBlockRow(count, func(b []byte, line []uint16) { unpackBlock(b, line, depth) })
}

// eachBlockRow calls a function for the blocks of 16 bytes of the raw data.
//
// Parameters:
//   - count: the number of samples in a block.
//   - f: the function; it gets the bytes and the place for the samples.
func (lr *libRaw) eachBlockRow(count int, f func(b []byte, line []uint16)) {
	const group = 16 // The format has the rows in groups.
	blocks, width := lr.sizes.rawWidth/count, int(lr.sizes.rawPitch/2)
	for row := range lr.sizes.rawHeight / group * group {
		data := lr.source.input.next(blocks * 16)
		if len(data) != blocks*16 {
			panic(errEnd)
		}
		line := lr.rawData.rawImage[row*width:]
		for i := range blocks {
			f(data[i*16:][:16], line[i*count:][:count])
		}
	}
}

// panasonicC6Row decodes a block of 16 bytes, whose bits start at the last byte.
//
// Parameters:
//   - b: the bytes.
//   - line: the place for the samples.
//   - depth: the number of bits of a sample, 12 or 14.
func panasonicC6Block(b []byte, line []uint16, depth int) {
	lo, hi := binary.LittleEndian.Uint64(b), binary.LittleEndian.Uint64(b[8:])
	next := func(n int) int {
		v := hi >> (64 - n)
		hi = hi<<n | lo>>(64-n)
		lo <<= n
		return int(v)
	}
	var seen [2]bool
	var last [2]int
	step, base := 0, 0
	for i := range line {
		if i%3 == 2 {
			// Three samples have the same factor.
			shift := next(2)
			if shift == 3 {
				shift = 4
			}
			step, base = 1<<shift, 0x200<<shift
			if depth == 12 {
				base = 0x80 << shift
			}
		}
		n := depth
		if i > 1 {
			n -= 4
		}
		v, side := next(n), i&1
		if seen[side] {
			v *= step
			if base < 0x2000>>(14-depth) && last[side] > base {
				v += last[side] - base
			}
			last[side] = v
		} else {
			seen[side] = v != 0
			if v != 0 {
				last[side] = v
			} else {
				v = last[side]
			}
		}
		v -= 15
		switch {
		case v < 0:
			v = 0
		case v > 0xffff>>(14-depth):
			v = 1<<depth - 1
		}
		line[i] = uint16(v)
	}
}

// unpackBlock reads the samples of a block of 16 bytes, whose bits start at the first byte.
//
// Parameters:
//   - b: the bytes.
//   - line: the place for the samples.
//   - depth: the number of bits of a sample.
func unpackBlock(b []byte, line []uint16, depth int) {
	lo, hi := binary.LittleEndian.Uint64(b), binary.LittleEndian.Uint64(b[8:])
	mask := uint64(1)<<depth - 1
	for i := range line {
		line[i] = uint16(lo & mask)
		lo = lo>>depth | hi<<(64-depth)
		hi >>= depth
	}
}

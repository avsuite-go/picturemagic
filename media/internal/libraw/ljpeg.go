// Copyright (C) 2024-2025 Alex Tutubalin, LibRaw LLC
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from losslessjpeg.cpp in LibRaw 0.22.3.

package libraw

// bitSource gives single bits of a compressed picture.
type bitSource interface {
	// peek gives the next bits and keeps the position. The parameter is the number of bits.
	peek(num uint32) uint32
	// consume moves the position. The parameter is the number of bits.
	consume(num uint32)
}

// byteStream reads the header of a JPEG picture. It is always big-endian.
type byteStream struct {
	buffer []byte
	pos    int
}

// get1 reads one byte.
func (s *byteStream) get1() byte {
	if s.pos >= len(s.buffer) {
		panic(errCorrupt)
	}
	s.pos++
	return s.buffer[s.pos-1]
}

// get2 reads a 16-bit number.
func (s *byteStream) get2() uint16 {
	if s.pos+2 > len(s.buffer) {
		panic(errCorrupt)
	}
	s.pos += 2
	return uint16(s.buffer[s.pos-2])<<8 | uint16(s.buffer[s.pos-1])
}

// skipToMarker moves to the code of the next marker, and gives false if there is no marker.
func (s *byteStream) skipToMarker() bool {
	for ; s.pos+2 <= len(s.buffer); s.pos++ {
		if s.buffer[s.pos] == 0xff && s.buffer[s.pos+1] != 0 && s.buffer[s.pos+1] != 0xff {
			s.pos++
			return true
		}
	}
	return false
}

// jpegBits reads the bits of a JPEG scan. It stops at a marker, and gives zero bits from there.
type jpegBits struct {
	buffer   []byte
	pos      int
	bits     uint64
	nbits    uint32
	finished bool
}

// consume moves the position.
//
// Parameters:
//   - num: the number of bits.
func (s *jpegBits) consume(num uint32) {
	if num <= s.nbits {
		s.nbits -= num
		s.bits &= 1<<s.nbits - 1
	}
}

// peek gives the next bits and keeps the position.
//
// Parameters:
//   - num: the number of bits, 32 at most.
func (s *jpegBits) peek(num uint32) uint32 {
	if num > s.nbits {
		s.fill(num)
	}
	return uint32(s.bits >> (s.nbits - num))
}

// wordBits is a bit source with one number. It can tell if a decoder used more bits than the number has.
type wordBits struct {
	bits  uint64
	nbits int
}

// newWordBits makes a bit source.
//
// Parameters:
//   - bits: the number.
//   - nb: the number of bits.
func newWordBits(bits uint32, nb int) *wordBits {
	return &wordBits{bits: uint64(bits) << 32, nbits: nb + 32}
}

// peek gives the next bits and keeps the position.
//
// Parameters:
//   - num: the number of bits.
func (s *wordBits) peek(num uint32) uint32 { return uint32(s.bits >> (uint32(s.nbits) - num)) }

// consume moves the position.
//
// Parameters:
//   - num: the number of bits.
func (s *wordBits) consume(num uint32) {
	s.nbits -= int(num)
	s.bits &= 1<<s.nbits - 1
}

const (
	huffCacheBits    = 13
	huffCachePresent = 1 << 32
)

// huffTable is a Huffman table for the differences of lossless JPEG data.
type huffTable struct {
	nbits uint32
	codes []uint16 // The number of bits of each code, and the number of bits of the difference.
	cache []uint64 // The differences of the codes that are short enough.
}

// newHuffTable makes a table.
//
// Parameters:
//   - bits: the number of codes for each length.
//   - values: the values of the codes.
func newHuffTable(bits *[17]uint32, values *[256]uint32) *huffTable {
	s := &huffTable{nbits: 16}
	for s.nbits > 0 && bits[s.nbits] == 0 {
		s.nbits--
	}
	s.codes = make([]uint16, 1<<s.nbits)
	h, pos := 0, 0
	for length := uint32(1); length <= s.nbits; length++ {
		for range bits[length] {
			for range 1 << (s.nbits - length) {
				if h >= len(s.codes) {
					panic(errCorrupt)
				}
				s.codes[h] = uint16(length<<8 | values[pos]&0xff)
				h++
			}
			if pos++; pos >= len(values) {
				panic(errCorrupt)
			}
		}
	}
	s.cache = make([]uint64, 1<<huffCacheBits)
	for i := range s.cache {
		pump := newWordBits(uint32(i), huffCacheBits)
		code := s.code(pump)
		diff := s.diff(pump, uint32(code&0xff))
		if pump.nbits >= 32 {
			s.cache[i] = huffCachePresent | uint64(code>>8+code&0xff)<<16 | uint64(uint16(diff))
		}
	}
	return s
}

// decode reads one difference.
//
// Parameters:
//   - pump: the data.
func (s *huffTable) decode(pump *jpegBits) int {
	cached := s.cache[pump.peek(huffCacheBits)&(1<<huffCacheBits-1)]
	if cached&huffCachePresent == 0 {
		return s.diff(pump, uint32(s.code(pump)&0xff))
	}
	pump.consume(uint32(cached>>16) & 0xff)
	return int(int16(cached))
}

// code reads one code.
//
// Parameters:
//   - pump: the data.
func (s *huffTable) code(pump bitSource) uint16 {
	c := s.codes[pump.peek(s.nbits)]
	pump.consume(uint32(c >> 8))
	return c
}

// diff reads the bits of a difference.
//
// Parameters:
//   - pump: the data.
//   - length: the number of bits.
func (s *huffTable) diff(pump bitSource, length uint32) int {
	switch {
	case length == 0:
		return 0
	case length == 16:
		return -32768
	}
	diff := int(pump.peek(length))
	pump.consume(length)
	if diff&(1<<(length-1)) == 0 {
		diff -= 1<<length - 1
	}
	return diff
}

// jpegComponent describes one color of a JPEG picture.
type jpegComponent struct {
	id         byte
	subsampleH int
	subsampleV int
	table      int
}

// ljpeg reads a lossless JPEG picture.
type ljpeg struct {
	byteStream
	width, height  int
	precision      uint32
	components     []jpegComponent
	pointTransform uint32
	tables         [4]*huffTable
}

// The codes of the JPEG markers.
const (
	markerSOF3 = 0xc3
	markerDHT  = 0xc4
	markerSOI  = 0xd8
	markerEOI  = 0xd9
	markerSOS  = 0xda
	markerDQT  = 0xdb
)

// newLJPEG reads the header of a picture. It stops with a panic if the header is not correct.
//
// Parameters:
//   - b: the picture.
func newLJPEG(b []byte) *ljpeg {
	s := &ljpeg{byteStream: byteStream{buffer: b}}
	if s.get1() != 0xff || s.get1() != markerSOI {
		panic(errCorrupt)
	}
	for {
		if !s.skipToMarker() {
			panic(errCorrupt)
		}
		switch s.get1() {
		case markerSOF3:
			s.parseSOF()
		case markerDHT:
			s.parseDHT()
		case markerSOS:
			s.parseSOS()
			return s
		case markerEOI, markerDQT, 0xff:
			panic(errCorrupt)
		}
	}
}

// parseDHT reads the segment with the Huffman tables.
func (s *ljpeg) parseDHT() {
	for length := int(s.get2()) - 2; length > 0; {
		id := s.get1()
		if id > 3 {
			panic(errCorrupt)
		}
		var bits [17]uint32
		var values [256]uint32
		total := 0
		for i := 1; i <= 16; i++ {
			bits[i] = uint32(s.get1())
			total += int(bits[i])
		}
		if total > 256 || length < 17+total {
			panic(errCorrupt)
		}
		for i := range total {
			values[i] = uint32(s.get1())
		}
		s.tables[id] = newHuffTable(&bits, &values)
		length -= 17 + total
	}
}

// parseSOF reads the segment with the size of the picture.
func (s *ljpeg) parseSOF() {
	length := int(s.get2())
	s.precision = uint32(s.get1())
	s.height = int(s.get2())
	s.width = int(s.get2())
	n := int(s.get1())
	if s.precision > 16 || s.precision < 12 || n > 4 || n < 1 || length != 8+n*3 {
		panic(errCorrupt)
	}
	s.components = s.components[:0]
	for range n {
		id, sub := s.get1(), s.get1()
		s.get1()
		s.components = append(s.components, jpegComponent{id: id, subsampleH: int(sub >> 4), subsampleV: int(sub & 15)})
	}
}

// parseSOS reads the segment at the start of the data.
func (s *ljpeg) parseSOS() {
	s.get2()
	if s.width == 0 || len(s.components) != int(s.get1()) {
		panic(errCorrupt)
	}
	for range s.components {
		id, table := s.get1(), int(s.get1()>>4)
		found := false
		for i := range s.components {
			if c := &s.components[i]; c.id == id {
				c.table, found = table, true
				break
			}
		}
		if !found || table > 3 {
			panic(errCorrupt)
		}
	}
	s.get1()
	s.get1()
	s.pointTransform = uint32(s.get1() & 15)
}

// putYUV writes two pixels that have the same color differences.
//
// Parameters:
//   - out: the place for the pixels.
//   - y1: the first brightness.
//   - y2: the second brightness.
//   - cb: the blue difference.
//   - cr: the red difference.
func putYUV(out []uint16, y1, y2, cb, cr int) {
	out = out[:6]
	out[0], out[1], out[2] = uint16(y1), uint16(cb), uint16(cr)
	out[3], out[4], out[5] = uint16(y2), uint16(cb), uint16(cr)
}

// decodeYUV decodes a picture with one brightness for each pixel and one pair of color
// differences for two or four pixels.
//
// Parameters:
//   - dest: the place for the pixels, three numbers for each one.
//   - width: the expected number of numbers in a row.
//   - height: the expected number of rows.
func (s *ljpeg) decodeYUV(dest []uint16, width, height int) {
	rows := s.components[0].subsampleV
	if len(s.components) != 3 || s.components[0].subsampleH != 2 || rows != 1 && rows != 2 ||
		s.width*3 != width || s.height != height || width < 1 || height < 1 ||
		width%6 != 0 || height%2 != 0 || len(dest) < width*height {
		panic(errCorrupt)
	}
	var tables [3]*huffTable
	for i := range tables {
		if tables[i] = s.tables[s.components[i].table]; tables[i] == nil {
			panic(errCorrupt)
		}
	}
	pump := &jpegBits{buffer: s.buffer[s.pos:]}
	base := 1 << (s.precision - s.pointTransform - 1)
	for row := 0; row < height; row += rows {
		line := dest[row*width:][:rows*width]
		// The first block of a row continues the first block of the row above.
		y, y3, cb, cr := base, 0, base, base
		if row > 0 {
			above := dest[(row-rows)*width:]
			y, cb, cr = int(above[0]), int(above[1]), int(above[2])
		}
		for col := 0; col < width; col += 6 {
			if col > 0 {
				y, cb, cr = int(line[col-3]), int(line[col-2]), int(line[col-1])
			}
			y1 := y + tables[0].decode(pump)
			y2 := y1 + tables[0].decode(pump)
			var y4 int
			if rows == 2 {
				y3 = y1
				if col > 0 {
					y3 = int(line[width+col-3])
				}
				y3 += tables[0].decode(pump)
				y4 = y3 + tables[0].decode(pump)
			}
			cb += tables[1].decode(pump)
			cr += tables[2].decode(pump)
			putYUV(line[col:], y1, y2, cb, cr)
			if rows == 2 {
				putYUV(line[width+col:], y3, y4, cb, cr)
			}
		}
	}
}

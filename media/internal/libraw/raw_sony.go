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

// Changed: ported to Go from decoders_dcraw.cpp, decoders_libraw.cpp and decoders_libraw_dcrdefs.cpp in LibRaw 0.22.3.

package libraw

import "encoding/binary"

// sonyArwCodes has the Huffman codes of the first ARW version: the length of the code and the length of the difference.
var sonyArwCodes = [18]uint16{
	0xf11, 0xf10, 0xe0f, 0xd0e, 0xc0d, 0xb0c, 0xa0b, 0x90a, 0x809, 0x708, 0x607, 0x506, 0x405, 0x304, 0x303, 0x300,
	0x202, 0x201,
}

// sonyLoadRaw decodes the encrypted raw data of the first Sony cameras.
func (lr *libRaw) sonyLoadRaw() {
	in := lr.source.input
	in.seek(200896, 0)
	in.seek(int64(uint32(in.getChar())*4-1), 1)
	lr.unpacker.order = 0x4d4d
	key := lr.get4()
	in.seek(164600, 0)
	var head [40]byte
	in.read(head[:])
	newSonyCipher(key).apply(head[:])
	cipher := newSonyCipher(binary.LittleEndian.Uint32(head[22:]))
	in.seek(lr.unpacker.dataOffset, 0)
	line := make([]byte, 2*lr.sizes.rawWidth)
	for row := range lr.sizes.rawHeight {
		if in.read(line) < len(line) {
			lr.derror()
		}
		cipher.apply(line)
		pixel := lr.rawData.rawImage[row*lr.sizes.rawWidth:]
		for col := range lr.sizes.rawWidth {
			pixel[col] = binary.BigEndian.Uint16(line[2*col:])
			if pixel[col]>>14 != 0 {
				lr.derror()
			}
		}
	}
	lr.color.maximum = 0x3ff0
}

// sonyArwLoadRaw decodes the compressed files of the first Sony cameras.
//
// The data starts at the last column. Each column has first its even rows and then its odd rows.
func (lr *libRaw) sonyArwLoadRaw() {
	huff := repeatDecoder(15, sonyArwCodes[:])
	lr.resetBits()
	sum := 0
	for col := lr.sizes.rawWidth - 1; col >= 0; col-- {
		for first := range 2 {
			for row := first; row < lr.sizes.rawHeight; row += 2 {
				sum += lr.ljpegDiff(huff)
				if sum>>12 != 0 {
					lr.derror()
				}
				if row < lr.sizes.height {
					lr.rawData.rawImage[row*lr.sizes.rawWidth+col] = uint16(sum)
				}
			}
		}
	}
}

// sonyArw2LoadRaw decodes Sony files that store 16 samples of one color in 16 bytes.
//
// A block has the largest and the smallest sample with 11 bits, and the distance of the others to the smallest
// one with 7 bits.
func (lr *libRaw) sonyArw2LoadRaw() {
	width := lr.sizes.rawWidth
	data := make([]byte, width+32)
	for row := range lr.sizes.height {
		lr.source.input.read(data[:width])
		line := lr.rawData.rawImage[row*width:]
		block := data
		for col := 0; col < width-30; block = block[16:] {
			head := int(lr.sget4(block))
			hi, lo := head&0x7ff, head>>11&0x7ff
			atHi, atLo := head>>22&15, head>>26&15
			shift := 0
			for shift < 4 && 0x80<<shift <= hi-lo {
				shift++
			}
			bit := 30
			for i := range 16 {
				v := 0
				switch i {
				case atHi:
					v = hi
				case atLo:
					v = lo
				default:
					v = min(int(lr.sget2(block[bit>>3:]))>>(bit&7)&0x7f<<shift+lo, 0x7ff)
					bit += 7
				}
				line[col+i*2] = lr.color.curve[v<<1]
			}
			// The blocks of the two colors of a row follow each other.
			if col&1 == 0 {
				col++
			} else {
				col += 31
			}
		}
	}
}

// sonyArqLoadRaw reads the Sony files that have all four samples for each pixel.
func (lr *libRaw) sonyArqLoadRaw() {
	if lr.id.filters != 0 || lr.id.colors < 3 {
		panic(errCorrupt)
	}
	for at := range lr.sizes.rawWidth * lr.sizes.rawHeight {
		p := &lr.rawData.color4Image[at]
		lr.readShorts(p[:])
		p[2], p[3] = p[3], p[2]
		row, col := at/lr.sizes.rawWidth-lr.sizes.topMargin, at%lr.sizes.rawWidth-lr.sizes.leftMargin
		if uint(row) < uint(lr.sizes.height) && uint(col) < uint(lr.sizes.width) && uint32(max(p[0], p[1], p[2], p[3])) > lr.color.maximum {
			lr.derror()
		}
	}
	lr.source.input.seek(-2, 1) // The read position must not be the end of the file.
}

// sonyLjpegLoadRaw decodes Sony files that have JPEG tiles without loss. The four components are a block of 2×2 samples.
func (lr *libRaw) sonyLjpegLoadRaw() {
	width := lr.sizes.rawWidth
	lr.eachTile(func(trow, tcol int) bool {
		var jh jhead
		if !lr.ljpegStart(&jh, false) {
			return false
		}
		if jh.clrs < 4 {
			panic(errCorrupt)
		}
		for jrow := range jh.high {
			row := trow + jrow*2
			if row >= lr.sizes.rawHeight-1 {
				break
			}
			from := lr.ljpegRow(jrow, &jh)
			line, below := lr.rawData.rawImage[row*width:][:width], lr.rawData.rawImage[(row+1)*width:][:width]
			for col := tcol; len(from) >= 4 && col < width-1; col, from = col+2, from[4:] {
				line[col], line[col+1], below[col], below[col+1] = from[0], from[1], from[2], from[3]
			}
		}
		return true
	})
}

// Copyright 2019-2025 LibRaw LLC (info@libraw.org)
// Copyright (dcraw.c) 1997-2018 by Dave Coffin
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from generic.cpp and decoders_libraw_dcrdefs.cpp in LibRaw 0.22.3.

package libraw

import "encoding/binary"

// packedLoadRaw reads files whose samples follow each other without unused bits.
//
// The bits of loadFlags are: 1 for an unused byte after each ten samples, 2 for a file with two fields, 4 for a
// special position of the second field, 8 and 16 for the size of the words, 64 for exchanged columns, and from
// bit 7 for the alignment of the rows.
func (lr *libRaw) packedLoadRaw() {
	in, flags := lr.source.input, int(lr.unpacker.loadFlags)
	width, height, depth := lr.sizes.rawWidth, lr.sizes.rawHeight, int(lr.unpacker.tiffBps)
	size := width * depth / 8
	size += size & (flags >> 7)
	unused := size*8 - width*depth
	if flags&1 != 0 {
		size = size * 16 / 15
	}
	word := 8 + flags&24
	half := (height + 1) >> 1
	bits, buffer := 0, uint64(0)
	for i := range height {
		row := i
		if flags&2 != 0 {
			row = i%half*2 + i/half
			if row == 1 && flags&4 != 0 {
				bits = 0
				if lr.unpacker.tiffCompress != 0 {
					in.seek(lr.unpacker.dataOffset-int64(-half*size&-2048), 0)
				} else {
					in.seek(in.size()>>3<<2, 0)
				}
			}
		}
		if in.eof() != 0 {
			panic(errEnd)
		}
		line := lr.rawData.rawImage[row*width:][:width]
		swap := flags >> 6 & 1
		for col := range line {
			for bits -= depth; bits < 0; bits += word {
				buffer <<= word
				for shift := 0; shift < word; shift += 8 {
					buffer |= uint64(uint32(in.getChar()) << shift)
				}
			}
			if to := col ^ swap; to < width {
				line[to] = uint16(buffer << (64 - depth - bits) >> (64 - depth))
			}
			if flags&1 != 0 && col%10 == 9 && in.getChar() != 0 &&
				row < lr.sizes.height+lr.sizes.topMargin && col < lr.sizes.width+lr.sizes.leftMargin {
				lr.derror()
			}
		}
		bits -= unused
	}
}

// eightBitLoadRaw reads files with 8-bit samples.
func (lr *libRaw) eightBitLoadRaw() {
	pixel := make([]byte, lr.sizes.rawWidth)
	for row := range lr.sizes.rawHeight {
		if lr.source.input.read(pixel) < len(pixel) {
			lr.derror()
		}
		for col, v := range pixel {
			lr.rawData.rawImage[row*lr.sizes.rawWidth+col] = lr.color.curve[v]
		}
	}
	lr.color.maximum = uint32(lr.color.curve[0xff])
}

// unpackedLoadRaw reads files with 16-bit samples that are not compressed.
func (lr *libRaw) unpackedLoadRaw() {
	bits := 1
	for 1<<bits < int(lr.color.maximum) {
		bits++
	}
	lr.readShorts(lr.rawData.rawImage[:lr.sizes.rawWidth*lr.sizes.rawHeight])
	lr.source.input.seek(-2, 1) // The read position must not be the end of the file.
	if lr.color.maximum < 0xffff || lr.unpacker.loadFlags != 0 {
		for row := range lr.sizes.rawHeight {
			lr.checkRow(row, bits)
		}
	}
}

// unpack10 reads 10-bit samples; the fifth byte of a group has the lowest bits of four samples.
//
// Parameters:
//   - b: the bytes.
//   - line: the place for the samples.
func unpack10(b []byte, line []uint16) {
	for col := range line {
		group := b[col/4*5:][:5]
		line[col] = uint16(group[col&3])<<2 | uint16(group[4]>>(col&3<<1)&3)
	}
}

// unpackedLoadRawReversed reads files whose first row is the lowest one.
func (lr *libRaw) unpackedLoadRawReversed() {
	bits := 2
	for 1<<bits < int(lr.color.maximum) {
		bits += 2
	}
	for row := lr.sizes.rawHeight - 1; row >= 0; row-- {
		lr.readShorts(lr.rawData.rawImage[row*lr.sizes.rawWidth:][:lr.sizes.rawWidth])
		lr.checkRow(row, bits)
	}
}

// checkRow moves the samples of a row to their lowest bits, and counts the wrong samples of the visible area.
//
// Parameters:
//   - row: the row.
//   - bits: the largest number of bits of a correct sample.
func (lr *libRaw) checkRow(row, bits int) {
	visible := uint(row-lr.sizes.topMargin) < uint(lr.sizes.height)
	line := lr.rawData.rawImage[row*lr.sizes.rawWidth:][:lr.sizes.rawWidth]
	for col := range line {
		line[col] >>= lr.unpacker.loadFlags
		if line[col]>>bits != 0 && visible && uint(col-lr.sizes.leftMargin) < uint(lr.sizes.width) {
			lr.derror()
		}
	}
}

// unpack12 reads 12-bit samples; three bytes have two of them.
//
// Parameters:
//   - b: the bytes.
//   - line: the place for the samples.
func unpack12(b []byte, line []uint16) {
	for col := 0; col+1 < len(line); col, b = col+2, b[3:] {
		line[col] = uint16(b[1])&0xf<<8 | uint16(b[0])
		line[col+1] = uint16(b[2])<<4 | uint16(b[1])>>4
	}
}

// sget4Little reads a 32-bit number in little-endian order.
func (lr *libRaw) sget4Little() uint32 {
	var b [4]byte
	for i := range b {
		b[i] = byte(lr.source.input.getChar())
	}
	return binary.LittleEndian.Uint32(b[:])
}

// predictor holds the last samples of the colors in the current row and in the rows above.
type predictor struct {
	column [2][2]uint16
	row    [2]uint16
}

// add applies a difference to the prediction, and gives the sample.
//
// Parameters:
//   - row: the row of the sample.
//   - col: the column of the sample.
//   - diff: the difference.
func (p *predictor) add(row, col, diff int) uint16 {
	if col < 2 {
		p.column[row&1][col] += uint16(diff)
		p.row[col] = p.column[row&1][col]
	} else {
		p.row[col&1] += uint16(diff)
	}
	return p.row[col&1]
}

// loadDifferences decodes raw data that has only Huffman codes of differences.
//
// Parameters:
//   - huff: the Huffman table.
func (lr *libRaw) loadDifferences(huff []uint16) {
	lr.resetBits()
	var pred predictor
	for row := range lr.sizes.rawHeight {
		line := lr.rawData.rawImage[row*lr.sizes.rawWidth:][:lr.sizes.rawWidth]
		for col := range line {
			line[col] = pred.add(row, col, lr.ljpegDiff(huff))
			if line[col]>>lr.unpacker.tiffBps != 0 {
				lr.derror()
			}
		}
	}
}

// applyCurve applies the tone curve to a part of the raw data.
//
// Parameters:
//   - row0: the first row.
//   - row1: the row behind the last one.
//   - col0: the first column.
//   - col1: the column behind the last one.
func (lr *libRaw) applyCurve(row0, row1, col0, col1 int) {
	for row := row0; row < row1; row++ {
		line := lr.rawData.rawImage[row*lr.sizes.rawWidth:][:lr.sizes.rawWidth]
		for col := max(col0, 0); col < col1; col++ {
			line[col] = lr.color.curve[line[col]]
		}
	}
}

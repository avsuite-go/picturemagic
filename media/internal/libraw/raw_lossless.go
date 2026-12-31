// Copyright 2019-2025 LibRaw LLC (info@libraw.org)
// Copyright (dcraw.c) 1997-2018 by Dave Coffin
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from decoders_dcraw.cpp in LibRaw 0.22.3.

package libraw

import (
	"encoding/binary"
	"math"
)

// ljpegIdctZigzag has the position in the block for each coefficient.
var ljpegIdctZigzag = [80]byte{
	0, 1, 8, 16, 9, 2, 3, 10, 17, 24, 32, 25, 18, 11, 4, 5,
	12, 19, 26, 33, 40, 48, 41, 34, 27, 20, 13, 6, 7, 14, 21, 28,
	35, 42, 49, 56, 57, 50, 43, 36, 29, 22, 15, 23, 30, 37, 44, 51,
	58, 59, 52, 45, 38, 31, 39, 46, 53, 60, 61, 54, 47, 55, 62, 63,
	63, 63, 63, 63, 63, 63, 63, 63, 63, 63, 63, 63, 63, 63, 63, 63,
}

// ljpegStart reads the header of a JPEG picture. It gives false if the header is not correct.
//
// Parameters:
//   - jh: the place for the header.
//   - infoOnly: true to read only the size of the picture.
func (lr *libRaw) ljpegStart(jh *jhead, infoOnly bool) bool {
	in := lr.source.input
	*jh = jhead{restart: math.MaxInt32}
	if b := in.next(2); len(b) != 2 || b[1] != 0xd8 {
		return false
	}
	for segments := 0; ; segments++ {
		head := in.next(4)
		if len(head) != 4 || segments > 1024 {
			return false
		}
		tag := binary.BigEndian.Uint16(head)
		length := int(binary.BigEndian.Uint16(head[2:]) - 2)
		segment := in.next(length)
		if tag <= 0xff00 || len(segment) != length {
			return false
		}
		// The rest of the buffer is zero, so that a short segment is safe.
		data := segment
		if len(data) < 131 {
			data = make([]byte, 131+256)
			copy(data, segment)
		}
		switch tag {
		case 0xffc3, 0xffc1, 0xffc0:
			if tag == 0xffc3 {
				jh.sraw = (int(data[7]>>4)*int(data[7]&15) - 1) & 3
			}
			jh.algo = int(tag & 0xff)
			jh.bits = int(data[0])
			jh.high = int(binary.BigEndian.Uint16(data[1:]))
			jh.wide = int(binary.BigEndian.Uint16(data[3:]))
			jh.clrs = int(data[5]) + jh.sraw
			if length == 9 && lr.id.dngVersion == 0 {
				in.getChar()
			}
		case 0xffc4:
			if infoOnly {
				break
			}
			for tables := segment; len(tables) > 0; {
				c := tables[0]
				tables = tables[1:]
				if int(c)&-20 != 0 {
					break
				}
				jh.huff[c] = makeDecoderRef(&tables)
			}
		case 0xffda:
			n := int(data[0]) * 2
			jh.psv = int(data[1+n])
			jh.bits -= int(data[3+n]) & 15
		case 0xffdb:
			for c := range jh.quant {
				jh.quant[c] = binary.BigEndian.Uint16(data[c*2+1:])
			}
		case 0xffdd:
			jh.restart = int(binary.BigEndian.Uint16(data))
		}
		if tag == 0xffda {
			break
		}
	}
	if jh.bits > 16 || jh.clrs > 6 || jh.bits == 0 || jh.high == 0 || jh.wide == 0 || jh.clrs == 0 {
		return false
	}
	if infoOnly {
		return true
	}
	if jh.huff[0] == nil {
		return false
	}
	for c := range 19 {
		if jh.huff[c+1] == nil {
			jh.huff[c+1] = jh.huff[c]
		}
	}
	if jh.sraw != 0 {
		for c := range 4 {
			jh.huff[2+c] = jh.huff[1]
		}
		for c := range jh.sraw {
			jh.huff[1+c] = jh.huff[0]
		}
	}
	jh.row = make([]uint16, 2*jh.wide*jh.clrs)
	lr.unpacker.zeroAfterFf = 1
	return true
}

// ljpegDiff reads one difference of a lossless JPEG picture.
//
// Parameters:
//   - huff: the Huffman table.
func (lr *libRaw) ljpegDiff(huff []uint16) int {
	if huff == nil {
		panic(errCorrupt)
	}
	length := lr.gethuff(huff)
	if length == 16 && (lr.id.dngVersion == 0 || lr.id.dngVersion >= 0x1010000) {
		return -32768
	}
	return signExtend(int(lr.getbits(length)), length)
}

// ljpegRestart starts a new part of the data if a row is the first row of a part.
//
// Parameters:
//   - jrow: the row.
//   - jh: the header of the picture.
func (lr *libRaw) ljpegRestart(jrow int, jh *jhead) {
	if jh.restart == 0 || jrow*jh.wide%jh.restart != 0 {
		return
	}
	for c := range jh.vpred {
		jh.vpred[c] = 1 << (jh.bits - 1)
	}
	if jrow != 0 {
		in := lr.source.input
		in.seek(-2, 1)
		for mark := uint16(0); ; {
			c := in.getChar()
			mark = mark<<8 + uint16(c)
			if c == -1 || mark>>4 == 0xffd {
				break
			}
		}
	}
	lr.resetBits()
}

// ljpegPredict gives the prediction of one sample that is not in the first row or column.
//
// Parameters:
//   - psv: the number of the predictor.
//   - left: the sample to the left.
//   - up: the sample above.
//   - corner: the sample above and to the left.
func ljpegPredict(psv, left, up, corner int) int {
	switch psv {
	case 1:
		return left
	case 2:
		return up
	case 3:
		return corner
	case 4:
		return left + up - corner
	case 5:
		return left + (up-corner)>>1
	case 6:
		return up + (left-corner)>>1
	case 7:
		return (left + up) >> 1
	}
	return 0
}

// ljpegRow decodes one row of a lossless JPEG picture. The result is correct until the next call.
//
// Parameters:
//   - jrow: the row.
//   - jh: the header of the picture.
func (lr *libRaw) ljpegRow(jrow int, jh *jhead) []uint16 {
	lr.ljpegRestart(jrow, jh)
	n, clrs := jh.wide*jh.clrs, jh.clrs
	row, above := jh.row[:n], jh.row[n:]
	if jrow&1 != 0 {
		row, above = above, row
	}
	psv := jh.psv
	if jrow == 0 {
		psv = 1
	}
	put := func(i, v int) {
		row[i] = uint16(v)
		if row[i]>>jh.bits != 0 && (jh.sraw == 0 || lr.unpacker.loadFlags&512 == 0) {
			lr.derror()
		}
	}
	bright := 0 // With sub-sampled colors, the brightness samples of a group follow each other.
	for c := range clrs {
		diff := lr.ljpegDiff(jh.huff[c])
		if jh.sraw != 0 && c != 0 && c <= jh.sraw {
			put(c, bright+diff)
		} else {
			put(c, jh.vpred[c]+diff)
			jh.vpred[c] += diff
		}
		if c <= jh.sraw {
			bright = int(row[c])
		}
	}
	if jh.sraw == 0 {
		for i := clrs; i < n; i += clrs {
			for c := range clrs {
				diff := lr.ljpegDiff(jh.huff[c])
				pred := int(row[i+c-clrs])
				if psv != 1 {
					pred = ljpegPredict(psv, pred, int(above[i+c]), int(above[i+c-clrs]))
				}
				put(i+c, pred+diff)
			}
		}
		return row
	}
	for i := clrs; i < n; i += clrs {
		for c := range clrs {
			diff := lr.ljpegDiff(jh.huff[c])
			pred := int(row[i+c-clrs])
			if c <= jh.sraw {
				pred = bright
			}
			put(i+c, ljpegPredict(psv, pred, int(above[i+c]), int(above[i+c-clrs]))+diff)
			if c <= jh.sraw {
				bright = int(row[i+c])
			}
		}
	}
	return row
}

// ljpegCosines has the factors of the inverse cosine transform.
var ljpegCosines = func() (c [106]float32) {
	for i := range c {
		c[i] = float32(math.Cos(float64(i&31)*math.Pi/16) / 2)
	}
	return c
}()

// ljpegIdct decodes one block of 8×8 samples of a JPEG picture with loss.
//
// Parameters:
//   - jh: the header of the picture, and the place for the samples.
func (lr *libRaw) ljpegIdct(jh *jhead) {
	var work [3][8][8]float32
	jh.vpred[0] += lr.ljpegDiff(jh.huff[0]) * int(jh.quant[0])
	work[0][0][0] = float32(jh.vpred[0])
	for i := 1; i < 64; i++ {
		length := lr.gethuff(jh.huff[16])
		skip := length >> 4
		i += skip
		length &= 15
		if length == 0 && skip < 15 {
			break
		}
		coef := signExtend(int(lr.getbits(length)), length)
		at := ljpegIdctZigzag[i]
		work[0][at>>3][at&7] = float32(coef * int(jh.quant[min(i, 63)]))
	}
	for c := range 8 {
		work[0][0][c] *= math.Sqrt2 / 2
	}
	for c := range 8 {
		work[0][c][0] *= math.Sqrt2 / 2
	}
	for i := range 8 {
		for j := range 8 {
			for c := range 8 {
				work[1][i][j] += float32(work[0][i][c] * ljpegCosines[(j*2+1)*c])
			}
		}
	}
	for i := range 8 {
		for j := range 8 {
			for c := range 8 {
				work[2][i][j] += float32(work[1][c][j] * ljpegCosines[(i*2+1)*c])
			}
			jh.idct[i*8+j] = uint16(clip(int(float64(work[2][i][j]) + 0.5)))
		}
	}
}

// losslessJpegLoadRaw decodes raw data that is one lossless JPEG picture.
//
// Canon files divide the picture into vertical slices. The decoder puts the samples of a slice below each other.
func (lr *libRaw) losslessJpegLoadRaw() {
	var jh jhead
	if !lr.ljpegStart(&jh, false) {
		return
	}
	slices := int(lr.unpacker.cr2Slice[0])
	sizes := [2]int{int(lr.unpacker.cr2Slice[1]), int(lr.unpacker.cr2Slice[2])}
	if slices != 0 && sizes[0] == 0 {
		panic(errCorrupt)
	}
	width, height := lr.sizes.rawWidth, lr.sizes.rawHeight
	jwide := jh.wide * jh.clrs
	row, col := 0, 0
	for jrow := range jh.high {
		line := lr.ljpegRow(jrow, &jh)
		if lr.unpacker.loadFlags&1 != 0 {
			row = jrow / 2
			if jrow&1 != 0 {
				row = lr.sizes.height - 1 - jrow/2
			}
		}
		for jcol, v := range line {
			if slices != 0 {
				at := jrow*jwide + jcol
				i, size := at/(sizes[0]*height), sizes[0]
				if i >= slices {
					i, size = slices, sizes[1]
				}
				if size == 0 {
					panic(errCorrupt)
				}
				at -= i * sizes[0] * height
				row = at / size
				col = at%size + i*sizes[0]
			}
			if width == 3984 {
				if col -= 2; col < 0 {
					row--
					col += width
				}
			}
			if row > height {
				panic(errCorrupt)
			}
			if uint(row) < uint(height) && uint(col) < uint(width) {
				lr.rawData.rawImage[row*width+col] = lr.color.curve[v]
			}
			if col++; col >= width {
				row++
				col = 0
			}
		}
	}
}

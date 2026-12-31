// Copyright 2019-2025 LibRaw LLC (info@libraw.org)
// Copyright (dcraw.c) 1997-2018 by Dave Coffin
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from decoders_dcraw.cpp and decoders_libraw_dcrdefs.cpp in LibRaw 0.22.3.

package libraw

import (
	"bytes"
	"encoding/binary"
	"strings"
)

// quicktakeGreenSteps has the differences of the green samples.
var quicktakeGreenSteps = [16]int16{-89, -60, -44, -32, -22, -15, -8, -2, 2, 8, 15, 22, 32, 44, 60, 89}

// quicktakeColorSteps has the differences of the other samples, for each amount of detail.
var quicktakeColorSteps = [6][4]int16{{-3, -1, 1, 3}, {-5, -1, 1, 5}, {-8, -2, 2, 8}, {-13, -3, 3, 13}, {-19, -4, 4, 19}, {-28, -6, 6, 28}}

// quicktakeCurve is the tone curve.
var quicktakeCurve = [256]int16{
	0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 11, 12, 13, 14, 15, 16,
	17, 18, 19, 20, 21, 22, 23, 24, 25, 26, 27, 28, 29, 30, 32, 33,
	34, 35, 36, 37, 38, 39, 40, 41, 42, 43, 44, 45, 46, 47, 48, 49,
	50, 51, 53, 54, 55, 56, 57, 58, 59, 60, 61, 62, 63, 64, 65, 66,
	67, 68, 69, 70, 71, 72, 74, 75, 76, 77, 78, 79, 80, 81, 82, 83,
	84, 86, 88, 90, 92, 94, 97, 99, 101, 103, 105, 107, 110, 112, 114, 116,
	118, 120, 123, 125, 127, 129, 131, 134, 136, 138, 140, 142, 144, 147, 149, 151,
	153, 155, 158, 160, 162, 164, 166, 168, 171, 173, 175, 177, 179, 181, 184, 186,
	188, 190, 192, 195, 197, 199, 201, 203, 205, 208, 210, 212, 214, 216, 218, 221,
	223, 226, 230, 235, 239, 244, 248, 252, 257, 261, 265, 270, 274, 278, 283, 287,
	291, 296, 300, 305, 309, 313, 318, 322, 326, 331, 335, 339, 344, 348, 352, 357,
	361, 365, 370, 374, 379, 383, 387, 392, 396, 400, 405, 409, 413, 418, 422, 426,
	431, 435, 440, 444, 448, 453, 457, 461, 466, 470, 474, 479, 483, 487, 492, 496,
	500, 508, 519, 531, 542, 553, 564, 575, 587, 598, 609, 620, 631, 643, 654, 665,
	676, 687, 698, 710, 721, 732, 743, 754, 766, 777, 788, 799, 810, 822, 833, 844,
	855, 866, 878, 889, 900, 911, 922, 933, 945, 956, 967, 978, 989, 1001, 1012, 1023,
}

// quicktake100LoadRaw decodes the files of the Apple QuickTake 100.
//
// The green samples come first, each as a difference to the green samples around it. Then come the red and the blue
// samples, whose steps depend on the detail near the sample. The buffer has a border of two samples at each side.
func (lr *libRaw) quicktake100LoadRaw() {
	const stride = 644
	width, height := lr.sizes.width, lr.sizes.height
	if width > 640 || height > 480 {
		panic(errCorrupt)
	}
	pixel := bytes.Repeat([]byte{0x80}, 484*stride)
	limit := func(v int) byte { return byte(max(0, min(v, 255))) }
	lr.resetBits()
	for row := 2; row < height+2; row++ {
		line, above, below := pixel[row*stride:], pixel[(row-1)*stride:], pixel[(row+1)*stride:]
		col, last := 2+row&1, byte(0)
		for ; col < width+2; col += 2 {
			mean := (int(above[col-1]) + 2*int(above[col+1]) + int(line[col-2])) >> 2
			last = limit(mean + int(quicktakeGreenSteps[lr.getbits(4)]))
			line[col] = last
			if col < 4 {
				below[^row&1], line[col-2] = last, last
			}
			if row == 2 {
				above[col+1], above[col+3] = last, last
			}
		}
		line[col] = last
	}
	for first := 2; first < 4; first++ {
		for row := first; row < height+2; row += 2 {
			line, above, below := pixel[row*stride:], pixel[(row-2)*stride:], pixel[(row+2)*stride:]
			for col := 3 - row&1; col < width+2; col += 2 {
				up, left, corner := int(above[col]), int(line[col-2]), int(above[col-2])
				steps := &quicktakeColorSteps[2]
				if row >= 4 && col >= 4 {
					detail := abs(up-left) + abs(up-corner) + abs(left-corner)
					steps = &quicktakeColorSteps[quicktakeDetail(detail)]
				}
				v := limit((up+left)>>1 + int(steps[lr.getbits(2)]))
				line[col] = v
				if row < 4 {
					above[col+2] = v
				}
				if col < 4 {
					below[col-2] = v
				}
			}
		}
	}
	for row := range height {
		line := pixel[(row+2)*stride:]
		for col := 3 - row&1; col < width+2; col += 2 {
			line[col] = limit((int(line[col-1])+int(line[col])<<2+int(line[col+1]))>>1 - 256)
		}
		for col, v := range line[2:][:width] {
			lr.rawData.rawImage[row*lr.sizes.rawWidth+col] = uint16(quicktakeCurve[v])
		}
	}
	lr.color.maximum = 0x3ff
}

// quicktakeDetail gives the row of quicktakeColorSteps for the detail near a sample.
//
// Parameters:
//   - detail: the sum of the differences between the three samples near it.
func quicktakeDetail(detail int) int {
	for i, limit := range [...]int{4, 8, 16, 32, 48} {
		if detail < limit {
			return i
		}
	}
	return 5
}

// rolleiLoadRaw reads the files of the Rollei d530flex.
//
// A group of ten bytes has five samples with 10 bits. The six unused bits of each of these samples give three more
// samples, whose place is in the last part of the picture.
func (lr *libRaw) rolleiLoadRaw() {
	width, height := lr.sizes.rawWidth, lr.sizes.rawHeight
	if width > 16383 || height > 16383 {
		panic(errCorrupt)
	}
	raw := lr.rawData.rawImage[:width*(height+7)]
	put := func(at int, v uint32) {
		if at < len(raw) {
			raw[at] = uint16(v & 0x3ff)
		} else {
			lr.derror()
		}
	}
	direct, packed := 0, width*height*5/8
	var group [10]byte
	for lr.source.input.read(group[:]) == len(group) {
		rest := uint32(0)
		for i := 0; i < len(group); i += 2 {
			put(direct, uint32(binary.BigEndian.Uint16(group[i:])))
			rest = rest<<6 | uint32(group[i]>>2)
			direct++
		}
		for shift := 20; shift >= 0; shift -= 10 {
			put(packed, rest>>shift)
			packed++
		}
	}
	lr.color.maximum = 0x3ff
}

// nokiaLoadRaw decodes files that store the lowest bits of four 10-bit samples in a fifth byte.
func (lr *libRaw) nokiaLoadRaw() {
	swap := 0
	if lr.unpacker.order == littleEndian {
		swap = 3
	}
	size := (lr.sizes.rawWidth*5 + 1) / 4
	in, out := make([]byte, size+4), make([]byte, size+4)
	raw := lr.rawData.rawImage
	for row := range lr.sizes.rawHeight {
		if lr.source.input.read(in[:size]) < size {
			lr.derror()
		}
		for c := range size {
			out[c] = in[c^swap]
		}
		at := row * lr.sizes.rawWidth
		for col := 0; col < lr.sizes.rawWidth; col += 4 {
			b := out[col/4*5:][:5]
			for c := range 4 {
				raw[at+col+c] = uint16(b[c])<<2 | uint16(b[4]>>(c<<1)&3)
			}
		}
	}
	lr.color.maximum = 0x3ff
	if !strings.HasPrefix(lr.id.maker, "OmniVision") {
		return
	}
	// The two diagonals of the middle rows show which one has the green samples.
	line, below := raw[lr.sizes.rawHeight/2*lr.sizes.rawWidth:], raw[(lr.sizes.rawHeight/2+1)*lr.sizes.rawWidth:]
	var sum [2]float64
	for c := range lr.sizes.width - 1 {
		sum[c&1] += float64(square(int(line[c]) - int(below[c+1])))
		sum[^c&1] += float64(square(int(below[c]) - int(line[c+1])))
	}
	if sum[1] > sum[0] {
		lr.id.filters = 0x4b4b4b4b
	}
}

// minoltaRd175LoadRaw reads the files of the Minolta RD-175, which has three sensors.
//
// The file has boxes of 82 rows. The odd boxes below 12 have the two green sensors: their samples change between two
// rows, and each second one is the mean value of its neighbors.
func (lr *libRaw) minoltaRd175LoadRaw() {
	const last = 1533
	var pixel [768]byte
	for i := range 1481 {
		if lr.source.input.read(pixel[:]) < len(pixel) {
			lr.derror()
		}
		box := i / 82
		row := i%82*12 + pick(box < 12, box|1, (box-12)*2)
		switch i {
		case 1477, 1479:
			continue
		case 1476:
			row = 984
		case 1478:
			row, box = 985, 1
		case 1480:
			row = 985
		}
		at := func(row, col int) *uint16 { return &lr.rawData.rawImage[row*lr.sizes.rawWidth+col] }
		if box >= 12 || box&1 == 0 {
			for col := row & 1; col <= last; col += 2 {
				*at(row, col) = uint16(pixel[col/2]) << 1
			}
			continue
		}
		for col := range last {
			switch {
			case col == 1:
			case (col+1)&2 != 0:
				*at(row^col&1, col) = uint16(pixel[col/2-1]) + uint16(pixel[col/2+1])
			default:
				*at(row^col&1, col) = uint16(pixel[col/2]) << 1
			}
		}
		*at(row^1, 1) = uint16(pixel[1]) << 1
		*at(row^1, last) = uint16(pixel[765]) << 1
	}
	lr.color.maximum = 0xff << 1
}

// broadcomLoadRaw reads the files of cameras with a Broadcom processor.
func (lr *libRaw) broadcomLoadRaw() {
	swap := 0
	if lr.unpacker.order == littleEndian {
		swap = 3
	}
	stride := int(lr.unpacker.rawStride)
	in, out := make([]byte, stride+4), make([]byte, max(stride, lr.sizes.rawWidth/4*5+5))
	for row := range lr.sizes.rawHeight {
		if lr.source.input.read(in[:stride]) < stride {
			lr.derror()
		}
		for c := range stride {
			out[c] = in[c^swap]
		}
		unpack10(out, lr.rawData.rawImage[row*lr.sizes.rawWidth:][:lr.sizes.rawWidth])
	}
}

// androidTightLoadRaw reads the files of telephones that store four samples in five bytes.
func (lr *libRaw) androidTightLoadRaw() {
	data := make([]byte, -(-5*lr.sizes.rawWidth>>5)<<3)
	for row := range lr.sizes.rawHeight {
		if lr.source.input.read(data) < len(data) {
			lr.derror()
		}
		unpack10(data, lr.rawData.rawImage[row*lr.sizes.rawWidth:][:lr.sizes.rawWidth])
	}
}

// androidLooseLoadRaw reads the files of telephones that store six samples in eight bytes.
func (lr *libRaw) androidLooseLoadRaw() {
	data := make([]byte, (lr.sizes.rawWidth+5)/6<<3)
	for row := range lr.sizes.rawHeight {
		if lr.source.input.read(data) < len(data) {
			lr.derror()
		}
		line := lr.rawData.rawImage[row*lr.sizes.rawWidth:][:lr.sizes.rawWidth]
		for col := range line {
			line[col] = uint16(binary.LittleEndian.Uint64(data[col/6*8:]) >> (col % 6 * 10) & 0x3ff)
		}
	}
}

// pentaxLoadRaw decodes the compressed files of Pentax cameras.
func (lr *libRaw) pentaxLoadRaw() {
	in := lr.source.input
	in.seek(lr.unpacker.metaOffset, 0)
	depth := (int(lr.get2()) + 12) & 15
	in.seek(12, 1)
	var start, length [15]int
	for c := range depth {
		start[c] = int(lr.get2())
	}
	for c := range depth {
		length[c] = in.getChar()
	}
	var huff [4097]uint16
	for c := range depth {
		for i := start[c]; i <= (start[c]+4096>>(length[c]&31)-1)&4095; i++ {
			huff[i+1] = uint16(length[c]<<8 | c)
		}
	}
	huff[0] = 12
	in.seek(lr.unpacker.dataOffset, 0)
	lr.loadDifferences(huff[:])
}

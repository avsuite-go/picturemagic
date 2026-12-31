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

// Changed: ported to Go from load_mfbacks.cpp and decoders_libraw.cpp in LibRaw 0.22.3.

package libraw

// hasselbladFullLoadRaw reads Hasselblad files that have all three colors for each pixel.
func (lr *libRaw) hasselbladFullLoadRaw() {
	for at := range lr.sizes.height * lr.sizes.width {
		p := &lr.image[at]
		p[2], p[1], p[0] = lr.get2(), lr.get2(), lr.get2()
	}
}

// hasselbladLoadRaw decodes the compressed Hasselblad files. They can have some exposures with a moved sensor.
func (lr *libRaw) hasselbladLoadRaw() {
	var jh jhead
	if !lr.ljpegStart(&jh, false) {
		return
	}
	lr.unpacker.order = littleEndian
	lr.resetPhaseOneBits()
	width, samples := lr.sizes.rawWidth, int(lr.unpacker.tiffSamples)
	var back [3][]int // The samples of the last three rows.
	for c := range back {
		back[c] = make([]int, width+1)
	}
	shift := b2i(samples > 1)
	lr.color.cblack[6] >>= shift
	diff := make([]int, max(12, samples*2))
	for row := range lr.sizes.rawHeight {
		back[0], back[1], back[2] = back[1], back[2], back[0]
		for col := 0; col < width; col += 2 {
			for s := 0; s < samples*2; s += 2 {
				length := [2]int{lr.phaseOneHuff(jh.huff[0]), lr.phaseOneHuff(jh.huff[0])}
				for c, n := range length {
					d := signExtend(int(lr.phaseOneBits(n)), n)
					if d == 65535 {
						d = -32768
					}
					diff[s+c] = d
				}
			}
			for s := col; s < col+2; s++ {
				pred := 0x8000 + int(lr.unpacker.loadFlags)
				if col != 0 {
					pred = back[2][s-2]
					if row > 1 && jh.psv == 11 {
						pred += back[0][s]/2 - back[0][s-2]/2
					}
				}
				color := row&1*3 ^ (col+s)&1
				for c := range samples {
					pred += diff[s&1*samples+c]
					v := pred >> shift & 0xffff
					if lr.rawData.rawImage != nil && c == 0 {
						lr.rawData.rawImage[row*width+s] = uint16(v)
					}
					if lr.image == nil {
						continue
					}
					y, x := row-lr.sizes.topMargin+c&1, col-lr.sizes.leftMargin-c>>1&1
					if uint(y) < uint(lr.sizes.height) && uint(x) < uint(lr.sizes.width) {
						to := &lr.image[y*lr.sizes.width+x][color]
						if c >= 4 {
							v = (int(*to) + v) >> 1
						}
						*to = uint16(v)
					}
				}
				back[2][s] = pred
			}
		}
	}
	if lr.image != nil {
		lr.out.mixGreen = true
	}
}

// leafHdrLoadRaw reads Leaf files that have a plane for each color or exposure.
func (lr *libRaw) leafHdrLoadRaw() {
	if lr.id.filters != 0 && lr.rawData.rawImage != nil {
		lr.leafPlane(0, func(row int) []uint16 { return lr.rawData.rawImage[row*lr.sizes.rawWidth:][:lr.sizes.rawWidth] }, nil)
		return
	}
	if lr.image == nil {
		panic(errCorrupt)
	}
	pixel := make([]uint16, lr.sizes.rawWidth)
	line := func(int) []uint16 { return pixel }
	if lr.id.filters != 0 {
		lr.leafPlane(0, line, nil)
		return
	}
	for c := range int(lr.unpacker.tiffSamples) {
		lr.leafPlane(c, line, func(row int) {
			if row -= lr.sizes.topMargin; uint(row) >= uint(lr.sizes.height) {
				return
			}
			to := lr.image[row*lr.sizes.width:][:lr.sizes.width]
			for col, v := range pixel[lr.sizes.leftMargin:] {
				if col < len(to) {
					to[col][c] = v
				}
			}
		})
	}
	lr.color.maximum = 0xffff
	lr.out.rawColor = true
}

// leafPlane reads one plane of a Leaf file, that consists of strips.
//
// Parameters:
//   - plane: the number of the plane.
//   - line: gives the place for a row.
//   - done: gets each row after the reading, or nil.
func (lr *libRaw) leafPlane(plane int, line func(row int) []uint16, done func(row int)) {
	length := int(lr.unpacker.tileLength)
	strips := (lr.sizes.rawHeight + length - 1) / length
	for row := range lr.sizes.rawHeight {
		if row%length == 0 {
			lr.source.input.seek(lr.unpacker.dataOffset+int64(4*(plane*strips+row/length)), 0)
			lr.source.input.seek(int64(lr.get4()), 0)
		}
		lr.readShorts(line(row))
		if done != nil {
			done(row)
		}
	}
}

// sinar4shotLoadRaw reads files with four exposures, between which the sensor moved.
func (lr *libRaw) sinar4shotLoadRaw() {
	start := func(shot int) {
		lr.source.input.seek(lr.unpacker.dataOffset+int64(shot*4), 0)
		lr.source.input.seek(int64(lr.get4()), 0)
	}
	if lr.rawData.rawImage != nil {
		start(0)
		lr.unpackedLoadRaw()
		return
	}
	if lr.image == nil {
		panic(errCorrupt)
	}
	pixel := make([]uint16, lr.sizes.rawWidth)
	for shot := range 4 {
		start(shot)
		for row := range lr.sizes.rawHeight {
			lr.readShorts(pixel)
			y := row - lr.sizes.topMargin - shot>>1&1
			if uint(y) >= uint(lr.sizes.height) {
				continue
			}
			for col, v := range pixel {
				x := col - lr.sizes.leftMargin - shot&1
				if uint(x) < uint(lr.sizes.width) {
					lr.image[y*lr.sizes.width+x][row&1*3^^col&1] = v
				}
			}
		}
	}
	lr.out.mixGreen = true
}

// imaconFullLoadRaw reads files that have all three colors for each pixel.
func (lr *libRaw) imaconFullLoadRaw() {
	if lr.image == nil {
		panic(errCorrupt)
	}
	buf := make([]uint16, lr.sizes.width*3)
	for row := range lr.sizes.height {
		lr.readShorts(buf)
		line := lr.image[row*lr.sizes.width:][:lr.sizes.width]
		for col := range line {
			line[col] = [4]uint16{buf[col*3], buf[col*3+1], buf[col*3+2]}
		}
	}
}

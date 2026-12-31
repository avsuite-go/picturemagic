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

import "cmp"

// nikonTrees has the Huffman tables of NEF files, for 12 and 14 bits, with and without loss.
var nikonTrees = [6][32]byte{
	{
		0, 1, 5, 1, 1, 1, 1, 1, 1, 2, 0, 0, 0, 0, 0, 0,
		5, 4, 3, 6, 2, 7, 1, 0, 8, 9, 11, 10, 12,
	}, {
		0, 1, 5, 1, 1, 1, 1, 1, 1, 2, 0, 0, 0, 0, 0, 0,
		57, 90, 56, 39, 22, 5, 4, 3, 2, 1, 0, 11, 12, 12,
	}, {
		0, 1, 4, 2, 3, 1, 2, 0, 0, 0, 0, 0, 0, 0, 0, 0,
		5, 4, 6, 3, 7, 2, 8, 1, 9, 0, 10, 11, 12,
	}, {
		0, 1, 4, 3, 1, 1, 1, 1, 1, 2, 0, 0, 0, 0, 0, 0,
		5, 6, 4, 7, 8, 3, 9, 2, 1, 0, 10, 11, 12, 13, 14,
	}, {
		0, 1, 5, 1, 1, 1, 1, 1, 1, 1, 2, 0, 0, 0, 0, 0,
		8, 92, 75, 58, 41, 7, 6, 5, 4, 3, 2, 1, 0, 13, 14,
	}, {
		0, 1, 4, 2, 2, 3, 1, 2, 0, 0, 0, 0, 0, 0, 0, 0,
		7, 6, 8, 5, 9, 4, 10, 3, 11, 12, 2, 0, 1, 13, 14,
	},
}

// nikonVersion reads the version of the compression at the start of the metadata of a Nikon file.
func (lr *libRaw) nikonVersion() (major, minor int) {
	in := lr.source.input
	in.seek(lr.unpacker.metaOffset, 0)
	major, minor = in.getChar(), in.getChar()
	if major == 0x49 || minor == 0x58 {
		in.seek(2110, 1)
	}
	return major, minor
}

// nikonReadCurve reads the tone curve of a compressed Nikon file.
// crwInitTables makes the two Huffman tables of a CRW file.
//
// Parameters:
//   - table: the number of the table set.
func (lr *libRaw) nikonReadCurve() {
	major, minor := lr.nikonVersion()
	lr.source.input.seek(8, 1)
	hi := 1 << lr.unpacker.tiffBps & 0x7fff
	step := hi
	size := int(lr.get2())
	if size > 1 {
		step = hi / (size - 1)
	}
	curve := &lr.color.curve
	if major == 0x44 && (minor == 0x20 || minor == 0x40 && step > 3) && step > 0 {
		if minor == 0x40 {
			step /= 4
			hi /= 4
		}
		for i := range size {
			curve[i*step] = lr.get2()
		}
		for i := range hi {
			part := i % step
			curve[i] = uint16((int(curve[i-part])*(step-part) + int(curve[i-part+step])*part) / step)
		}
	} else if major != 0x46 && size <= 0x4001 {
		lr.readShorts(curve[:size])
	}
}

// nikonLoadRaw decodes compressed Nikon files.
func (lr *libRaw) nikonLoadRaw() {
	major, minor := lr.nikonVersion()
	tree := 0 // The tables are: 12-bit with loss, the same behind the split, 12-bit without loss, and these for 14 bits.
	if major == 0x46 {
		tree = 2
	}
	if lr.unpacker.tiffBps == 14 {
		tree += 3
	}
	var pred predictor
	for i := range 4 {
		pred.column[i>>1][i&1] = lr.get2()
	}
	hi := 1 << lr.unpacker.tiffBps & 0x7fff
	split := 0
	if major == 0x44 && (minor == 0x20 || minor == 0x40) {
		if minor == 0x40 {
			hi /= 4
		}
		lr.source.input.seek(lr.unpacker.metaOffset+562, 0)
		split = int(lr.get2())
	}
	curve := &lr.color.curve
	for hi > 2 && curve[hi-2] == curve[hi-1] {
		hi--
	}
	huff := makeDecoder(nikonTrees[tree][:])
	lr.source.input.seek(lr.unpacker.dataOffset, 0)
	lr.resetBits()
	lo := 0
	for row := range lr.sizes.height {
		if split != 0 && row == split {
			huff = makeDecoder(nikonTrees[tree+1][:])
			lo = 16
			hi += lo << 1
		}
		line := lr.rawData.rawImage[row*lr.sizes.rawWidth:][:lr.sizes.rawWidth]
		for col := range line {
			code := lr.gethuff(huff)
			length, shift := code&15, code>>4
			diff := int((lr.getbits(length-shift)<<1 + 1) << shift >> 1)
			if length > 0 && diff&(1<<(length-1)) == 0 {
				diff -= 1<<length - b2i(shift == 0)
			}
			v := pred.add(row, col, diff)
			if int(uint16(int(v)+lo)) >= hi {
				lr.derror()
			}
			line[col] = curve[max(0, min(int(int16(v)), 0x3fff))]
		}
	}
}

// nikonYuvLoadRaw reads the small raw files of Nikon scanners and cameras, which have brightness and color differences.
func (lr *libRaw) nikonYuvLoadRaw() {
	if lr.image == nil {
		panic(errCorrupt)
	}
	yuv := [4]int{}
	var rgb [3]int
	var b int
	var bitbuf uint64
	var cmul [4]float32
	for c := 0; c < 4; c++ {
		if lr.color.camMul[c] > 0.001 {
			cmul[c] = lr.color.camMul[c]
		} else {
			cmul[c] = 1.0
		}
	}
	for row := 0; row < lr.sizes.rawHeight; row++ {
		for col := 0; col < lr.sizes.rawWidth; col++ {
			b = col & 1
			if b == 0 {
				bitbuf = 0
				for c := 0; c < 6; c++ {
					bitbuf |= uint64(lr.source.input.getChar()) << (c * 8)
				}
				for c := 0; c < 4; c++ {
					yuv[c] = int(int32(bitbuf>>(c*12)&0xfff - uint64(c>>1<<11)))
				}
			}
			rgb[0] = int(float32(yuv[b]) + float32(1.370705*float32(yuv[3])))
			rgb[1] = int(float32(yuv[b]) - float32(0.337633*float32(yuv[2])) - float32(0.698001*float32(yuv[3])))
			rgb[2] = int(float32(yuv[b]) + float32(1.732446*float32(yuv[2])))
			for c := 0; c < 3; c++ {
				lr.image[row*lr.sizes.width+col][c] = uint16(int(float32(int(lr.color.curve[max(0, min(rgb[c], 4095))])) / cmul[c]))
			}
		}
	}
}

// nikon14bitLoadRaw reads Nikon files that store four 14-bit samples in seven bytes.
func (lr *libRaw) nikon14bitLoadRaw() {
	colors := pick(lr.id.filters == 0 && lr.id.colors == 3, 3, 1)
	if colors == 1 && lr.rawData.rawImage == nil || colors == 3 && lr.image == nil {
		panic(errData)
	}
	width := lr.sizes.rawWidth
	if lr.sizes.rawPitch != 0 {
		width = int(lr.sizes.rawPitch) / pick(colors == 3, 8, 2)
	}
	size := (lr.sizes.rawWidth*colors*7/4 + 15) / 16 * 16
	line := make([]uint16, size/7*4)
	for row := range lr.sizes.rawHeight {
		data := lr.source.input.next(size)
		n := len(data) / 7 * 4
		for i := 0; i < n; i += 4 {
			b := data[i/4*7:][:7]
			line[i] = uint16(b[1])&0x3f<<8 | uint16(b[0])
			line[i+1] = uint16(b[3])&0xf<<10 | uint16(b[2])<<2 | uint16(b[1])>>6
			line[i+2] = uint16(b[5])&0x3<<12 | uint16(b[4])<<4 | uint16(b[3])>>4
			line[i+3] = uint16(b[6])<<6 | uint16(b[5])>>2
		}
		if colors == 1 {
			copy(lr.rawData.rawImage[row*width:][:width], line[:n])
			continue
		}
		for i := range min(width, n/3) {
			copy(lr.image[row*width+i][:3], line[i*3:])
		}
	}
}

// nikonLoadPaddedPackedRaw reads Nikon files with 12-bit samples, whose rows have a multiple of 16 bytes.
func (lr *libRaw) nikonLoadPaddedPackedRaw() {
	size := (lr.sizes.rawWidth*3/2 + 15) / 16 * 16
	if size < 2000 || size > 64000 {
		panic(errCorrupt)
	}
	buf := make([]byte, size)
	for row := range lr.sizes.rawHeight {
		if lr.source.input.read(buf) < size {
			lr.derror()
		}
		unpack12(buf, lr.rawData.rawImage[row*lr.sizes.rawWidth:][:lr.sizes.rawWidth])
	}
}

// nikonLoadStripedPackedRaw reads Nikon files that have packed samples in more than one strip.
func (lr *libRaw) nikonLoadStripedPackedRaw() {
	ifd := lr.findIfd(lr.unpacker.dataOffset)
	if ifd == nil {
		panic(errData)
	}
	if ifd.rowsPerStrip == 0 || len(ifd.stripOffsets) == 0 {
		return
	}
	depth := int(lr.unpacker.tiffBps)
	width := lr.sizes.rawWidth
	unused := width*depth/8*8 - width*depth // Negative if the last byte of a row is not full.
	var buffer uint64
	bits := 0
	for row := range lr.sizes.rawHeight {
		if row%ifd.rowsPerStrip == 0 {
			strip := row / ifd.rowsPerStrip
			if strip >= len(ifd.stripOffsets) {
				return
			}
			lr.source.input.seek(ifd.stripOffsets[strip], 0)
		}
		line := lr.rawData.rawImage[row*width:][:width]
		for col := range line {
			for bits -= depth; bits < 0; bits += 32 {
				buffer = buffer<<32 | uint64(lr.sget4Little())
			}
			line[col] = uint16(buffer << (64 - depth - bits) >> (64 - depth))
		}
		bits -= unused
	}
}

// nikonLoadSraw reads the small raw files of Nikon cameras, that have brightness and color differences.
func (lr *libRaw) nikonLoadSraw() {
	width := lr.sizes.rawWidth
	data := make([]byte, 3*(width+2))
	for row := range lr.sizes.rawHeight {
		lr.source.input.read(data[:3*width])
		line := lr.image[row*width:][:width]
		// Two pixels have two brightness samples and one pair of color differences.
		for col := 0; col < width-1; col += 2 {
			b := data[col*3:][:6]
			line[col][0] = uint16(b[1])&0xf<<8 | uint16(b[0])
			line[col+1][0] = uint16(b[2])<<4 | uint16(b[1])>>4
			line[col][1] = uint16(b[4])&0xf<<8 | uint16(b[3])
			line[col][2] = uint16(b[5])<<4 | uint16(b[4])>>4
			line[col+1][1], line[col+1][2] = 2048, 2048
		}
		for col := 0; col < width-1; col += 2 {
			next := pick(col < width-2, col+2, col)
			for c := 1; c < 3; c++ {
				line[col+1][c] = uint16((int(line[col][c]) + int(line[next][c])) / 2)
			}
		}
		for col := range line {
			lr.nikonSrawToRGB(&line[col])
		}
	}
	lr.color.maximum = 16383
}

// nikonSrawToRGB changes a pixel of a small Nikon file from brightness and color differences to RGB.
//
// Parameters:
//   - pixel: the pixel.
func (lr *libRaw) nikonSrawToRGB(pixel *[4]uint16) {
	y := float32(pixel[0]) / 2549
	cb, cr := float32(int(pixel[1])-1280)/1536, float32(int(pixel[2])-1280)/1536
	y = min(y, 1)
	if y > 0.803 {
		cb, cr = 0.5, 0.5
	}
	rgb := [3]float32{y + float32(1.40200*(cr-0.5)), y - float32(0.34414*(cb-0.5)) - float32(0.71414*(cr-0.5)), y + float32(1.77200*(cb-0.5))}
	for c, v := range rgb {
		pixel[c] = lr.color.curve[int(max(0, min(v, 1))*3072)]
	}
}

// nikonCoolscanLoadRaw reads the files of Nikon film scanners. The tone curve makes the values linear.
func (lr *libRaw) nikonCoolscanLoadRaw() {
	colors := pick(lr.id.colors == 3, 3, 1)
	if colors == 3 && lr.image == nil || colors == 1 && lr.rawData.rawImage == nil {
		panic(errCorrupt)
	}
	small := lr.unpacker.tiffBps <= 8
	lr.gammaCurve(1/float64(cmp.Or(lr.unpacker.coolscanGamma, 1)), 0, decodeGamma, pick(small, 255, 65535))
	lr.source.input.seek(lr.unpacker.dataOffset, 0)
	width := lr.sizes.width
	bytes, line := make([]byte, width*colors), make([]uint16, width*colors)
	for row := range lr.sizes.rawHeight {
		if small {
			if lr.source.input.read(bytes) < len(bytes) {
				lr.derror()
			}
			for i, b := range bytes {
				line[i] = uint16(b)
			}
		} else {
			lr.readShorts(line)
		}
		for i, v := range line {
			line[i] = lr.color.curve[v]
			if lr.unpacker.isNikonTransfer == 2 {
				line[i] /= 255
			}
		}
		if colors == 1 {
			copy(lr.rawData.rawImage[row*lr.sizes.rawWidth:], line)
			continue
		}
		for col := range width {
			lr.image[row*width+col] = [4]uint16{line[col*3], line[col*3+1], line[col*3+2]}
		}
	}
}

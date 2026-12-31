// Copyright 2019-2022 LibRaw LLC (info@libraw.org)
// Copyright 2019-2025 LibRaw LLC (info@libraw.org)
// Copyright (dcraw.c) 1997-2018 by Dave Coffin
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from decoders_libraw.cpp and load_mfbacks.cpp in LibRaw 0.22.3.

package libraw

// fuji14bitLoadRaw reads Fujifilm files that store four 14-bit samples in seven bytes, in 32-bit words.
func (lr *libRaw) fuji14bitLoadRaw() {
	width := lr.sizes.rawWidth
	if lr.sizes.rawPitch != 0 {
		width = int(lr.sizes.rawPitch / 2)
	}
	data := make([]byte, lr.sizes.rawWidth*7/4)
	for row := range lr.sizes.rawHeight {
		n := lr.source.input.read(data)
		for i := 0; i+3 < n; i += 4 {
			data[i], data[i+1], data[i+2], data[i+3] = data[i+3], data[i+2], data[i+1], data[i]
		}
		line := lr.rawData.rawImage[row*width:][:width]
		for col, b := 0, data[:n]; col+3 < width && len(b) >= 7; col, b = col+4, b[7:] {
			line[col] = uint16(b[0])<<6 | uint16(b[1])>>2
			line[col+1] = uint16(b[1])&0x3<<12 | uint16(b[2])<<4 | uint16(b[3])>>4
			line[col+2] = uint16(b[3])&0xf<<10 | uint16(b[4])<<2 | uint16(b[5])>>6
			line[col+3] = uint16(b[5])&0x3f<<8 | uint16(b[6])
		}
	}
}

// unpackedLoadRawFujiF700s20 reads files of Fujifilm cameras that have two exposures in each row.
func (lr *libRaw) unpackedLoadRawFujiF700s20() {
	width := lr.sizes.rawWidth
	buffer := make([]uint16, width*2)
	for row := range lr.sizes.rawHeight {
		lr.readShorts(buffer)
		copy(lr.rawData.rawImage[row*int(lr.sizes.rawPitch/2):], buffer[:width])
	}
}

// unpackedLoadRawFujiDBP reads the files of the Fujifilm DBP backs, that have eight vertical strips.
func (lr *libRaw) unpackedLoadRawFujiDBP() {
	const strips = 8
	width := lr.sizes.rawWidth / strips
	lr.unpacker.tileWidth = uint32(width)
	for strip := range strips {
		for row := range lr.sizes.rawHeight {
			lr.readShorts(lr.rawData.rawImage[row*lr.sizes.rawWidth+strip*width:][:width])
		}
	}
	lr.source.input.seek(-2, 1) // The read position must not be the end of the file.
}

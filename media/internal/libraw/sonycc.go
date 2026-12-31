// Copyright (C) 2024-2025 Alex Tutubalin, LibRaw LLC
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from sonycc.cpp in LibRaw 0.22.3.

package libraw

import "slices"

// sonyYccDelta is the zero value of the color differences.
const sonyYccDelta = 16383

// putSonyTile changes one tile from brightness and color differences to RGB, and writes it to the picture.
//
// Parameters:
//   - row0: the row of the tile in the picture.
//   - col0: the column of the tile in the picture.
//   - src: the pixels of the tile, three numbers for each one.
func (lr *libRaw) putSonyTile(row0, col0 int, src []uint16) {
	width := int(lr.unpacker.tileWidth)
	limit := func(v float32) uint16 { return uint16(uint32(max(0, min(v, 65535)))) }
	for row := range min(int(lr.unpacker.tileLength), lr.sizes.rawHeight-row0) {
		dest := lr.image[(row0+row)*lr.sizes.rawWidth+col0:]
		line := src[row*width*3:]
		for col := range min(width, lr.sizes.rawWidth-col0) {
			y := float32(line[col*3])
			cb := float32(int(line[col*3+1]) - sonyYccDelta)
			cr := float32(int(line[col*3+2]) - sonyYccDelta)
			dest[col][0] = limit(y + float32(1.40200*cr))
			dest[col][1] = limit(y - float32(0.34414*cb) - float32(0.71414*cr))
			dest[col][2] = limit(y + float32(1.77200*cb))
		}
	}
}

// sonyYcbcrLoadRaw decodes Sony files that store JPEG tiles with full color.
func (lr *libRaw) sonyYcbcrLoadRaw() {
	tw, tl := int(lr.unpacker.tileWidth), int(lr.unpacker.tileLength)
	if lr.image == nil || tw < 1 || tw > lr.sizes.rawWidth || tl < 1 || tl > lr.sizes.rawHeight {
		panic(errCorrupt)
	}
	across := (lr.sizes.rawWidth + tw - 1) / tw
	tiles := across * ((lr.sizes.rawHeight + tl - 1) / tl)
	if tiles < 1 || tiles > 1024 {
		panic(errCorrupt)
	}
	in := lr.source.input
	in.seek(lr.unpacker.dataOffset, 0)
	offsets := make([]int64, tiles)
	for i := range offsets {
		offsets[i] = int64(lr.get4())
	}
	in.seek(lr.unpacker.dataSize, 0)
	lengths := make([]uint32, tiles)
	for i := range lengths {
		lengths[i] = lr.get4()
		if offsets[i]+int64(lengths[i]) > in.size() {
			panic(errCorrupt)
		}
	}
	lr.checkMemory(int64(tw) * int64(tl) * 3)
	lr.checkMemory(int64(slices.Max(lengths)))
	buffer := make([]uint16, tw*tl*3)
	for i := range offsets {
		in.seek(offsets[i], 0)
		data := in.next(int(lengths[i]))
		if len(data) != int(lengths[i]) {
			panic(errEnd)
		}
		newLJPEG(data).decodeYUV(buffer, tw*3, tl)
		lr.putSonyTile(i/across*tl, i%across*tw, buffer)
	}
	clear(lr.color.cblack[:6])
	lr.color.maximum = 17536 // An estimate from an ISO 100 picture with too much light.
	lr.color.black = 1024
}

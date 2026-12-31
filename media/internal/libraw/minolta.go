// Copyright 2019-2025 LibRaw LLC (info@libraw.org)
// Copyright (dcraw.c) 1997-2018 by Dave Coffin
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from minolta.cpp in LibRaw 0.22.3.

package libraw

// parseMinolta reads the blocks at the start of a Minolta file.
//
// Parameters:
//   - base: the position of the blocks.
func (lr *libRaw) parseMinolta(base int64) {
	in := lr.source.input
	in.seek(base, 0)
	if in.getChar() != 0 || in.getChar() != 'M' || in.getChar() != 'R' {
		return
	}
	order := lr.unpacker.order
	lr.unpacker.order = int16(in.getChar() * 0x101)
	picture := min(base+int64(lr.get4())+8, in.size()-8)
	height, width, notes := 0, 0, &lr.notes.sony
	for at := in.tell(); at < picture; at = in.tell() {
		var name [4]byte
		in.read(name[:])
		length := int(int32(lr.get4()))
		if length < 0 || int64(length)+at+8 > in.size() {
			return
		}
		switch string(name[:]) {
		case "\x00PRD":
			in.seek(8, 1)
			height, width = int(lr.get2()), int(lr.get2())
			in.seek(4, 1)
			notes.prdTotalBps, notes.prdActiveBps = uint16(in.getChar()), uint16(in.getChar())
			notes.prdStorageMethod = uint16(in.getChar())
			in.seek(4, 1)
			notes.prdBayerPattern = uint16(in.getChar())
		case "\x00WBG":
			lr.get4()
			flip := pick(notes.prdBayerPattern == minoltaGBRG, 3, 0)
			for c := range 4 {
				lr.color.camMul[c^c>>1^flip] = float32(lr.get2())
			}
		case "\x00TTW":
			lr.parseTiff(in.tell())
			lr.unpacker.dataOffset = picture
		}
		in.seek(at+int64(length)+8, 0)
	}
	lr.sizes.rawHeight, lr.sizes.rawWidth = height, width
	lr.unpacker.order = order
}

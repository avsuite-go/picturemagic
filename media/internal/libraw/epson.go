// Copyright 2019-2025 LibRaw LLC (info@libraw.org)
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from epson.cpp in LibRaw 0.22.3.

package libraw

// parseEpsonMakernote reads the notes of an Epson camera.
//
// Parameters:
//   - base: the position that the offsets count from.
//   - parent: the number of the entry that has the notes.
//   - writer: the kind of the file.
func (lr *libRaw) parseEpsonMakernote(base int64, parent int, writer noteWriter) {
	in := lr.source.input
	in.seek(-2, 1)
	for t := range lr.tags(base, parent) {
		if writer != noteInRaw {
			continue
		}
		switch t.id {
		case 0x0280:
			lr.source.toffset, lr.thumb.tlength = in.tell(), uint32(t.length)
		case 0x0401:
			for c := range 4 {
				lr.color.cblack[c^c>>1] = lr.get4()
			}
		case 0x0e80:
			in.seek(48, 1)
			lr.color.camMul[0] = float32(lr.get2()) * 567 / 0x10000
			lr.color.camMul[2] = float32(lr.get2()) * 431 / 0x10000
		}
	}
}

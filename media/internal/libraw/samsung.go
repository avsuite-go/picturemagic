// Copyright 2019-2025 LibRaw LLC (info@libraw.org)
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from samsung.cpp in LibRaw 0.22.3.

package libraw

// parseSamsungMakernotes reads an entry of the notes of a Samsung camera.
//
// Parameters:
//   - t: the entry.
//   - writer: the kind of the file.
func (lr *libRaw) parseSamsungMakernotes(t tiffTag, writer noteWriter) {
	key, inRaw := &lr.notes.samsung.key, writer == noteInRaw
	switch t.id {
	case 0x0003:
		lr.ident.uniqueId = uint64(lr.get4())
	case 0xa002:
		if writer != noteInAdobeDNG {
			lr.id.bodySerial = lr.text(t, 64)
		}
	case 0xa020: // The camera adds this key to the numbers of other entries.
		for c := range key {
			key[c] = lr.get4()
		}
	case 0xa021:
		for c := 0; c < 4 && inRaw; c++ {
			lr.color.camMul[c^c>>1] = float32(lr.get4() - key[c])
		}
	case 0xa028:
		for c := 0; c < 4 && inRaw; c++ {
			lr.color.cblack[c^c>>1] = lr.get4() - key[c]
		}
	case 0xa032:
		if t.length != 9 || !inRaw {
			break
		}
		var matrix [3][3]float64
		for c := range 9 {
			matrix[c/3][c%3] = float64(int16(lr.get4()+key[c])) / 256
		}
		useMatrixTo(&lr.color, &aRGBCoeffRgbARGB, &matrix)
	}
}

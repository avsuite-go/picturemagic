// Copyright 2019-2025 LibRaw LLC (info@libraw.org)
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from olympus.cpp in LibRaw 0.22.3.

package libraw

import "strings"

// olympusSoftware is the program that writes notes with wrong colors.
const olympusSoftware = "v757-71"

// setOlympusCamera reads the short name of the camera, and makes its number from the name.
func (lr *libRaw) setOlympusCamera() {
	if lr.ident.uniqueId != 0 {
		return
	}
	name := clipText(lr.source.input.readText(6), 5)
	if i := strings.IndexAny(tail(name, 1), spaces); i >= 0 {
		name = name[:i+1]
	}
	if name == "NORMA" {
		name = pick(lr.id.model != "SP510UZ", "D4322", "")
	}
	lr.ident.uniqueId = olyCode(name)
}

// readOlympusMatrix reads the color matrix. Only the matrix for sRGB is of use.
func (lr *libRaw) readOlympusMatrix() {
	if lr.notes.olympus.colorSpace == 0 {
		lr.readMatrix(256)
	}
}

// parseOlympusMakernotes reads an entry of the notes of an Olympus camera. The upper 16 bits
// of the number tell the directory of the entry.
//
// Parameters:
//   - base: the position that the offsets count from.
//   - t: the entry.
//   - writer: the kind of the file.
func (lr *libRaw) parseOlympusMakernotes(base int64, t tiffTag, writer noteWriter) {
	lens := &lr.lens.makernotes
	// aperture reads an aperture in steps of 1/256.
	aperture := func() float32 { return pow64(sqrt32(2), float32(lr.get2())/256) }
	switch t.id {
	case 0x0207, 0x20100100:
		lr.setOlympusCamera()
	case 0x20100205:
		lens.maxAp4MinFocal = aperture()
	case 0x20100206:
		lens.maxAp4MaxFocal = aperture()
	case 0x20100207:
		lens.minFocal = float32(lr.get2())
	case 0x20100208:
		lens.maxFocal = float32(lr.get2())
		if lens.maxFocal > 1000 {
			lens.maxFocal = lens.minFocal
		}
	case 0x20200507:
		lr.notes.olympus.colorSpace = lr.get2()
	}
	if writer != noteInRaw {
		return
	}
	mul := &lr.color.camMul
	switch t.id {
	case 0x0404, 0x101a, 0x20100101:
		if lr.id.bodySerial == "" {
			lr.id.bodySerial = lr.text(t, 64)
		}
	case 0x1011, 0x20400200:
		if lr.id.software != olympusSoftware {
			lr.readOlympusMatrix()
		}
	case 0x30000200:
		lr.readOlympusMatrix()
	case 0x1012, 0x20400600, 0x30000600:
		lr.readBlackLevels()
	case 0x1017:
		mul[0] = float32(lr.get2()) / 256
	case 0x1018:
		mul[2] = float32(lr.get2()) / 256
	case 0x20400100:
		mul[0], mul[2] = float32(lr.get2())/256, float32(lr.get2())/256
	case 0x102c, 0x20400611:
		lr.notes.olympus.validBits = lr.get2()
	case 0x20300108, 0x20310109:
		lr.notes.olympus.colorSpace = lr.get2()
	case 0x20200101:
		lr.source.toffset = int64(lr.get4()) + base
	case 0x20200102:
		lr.thumb.tlength = lr.get4()
	default:
		coding := &lr.notes.olympus.coding
		if i := t.id - 0x20400640; i >= 0 && i < len(coding) {
			coding[i] = lr.get2()
		}
	}
}

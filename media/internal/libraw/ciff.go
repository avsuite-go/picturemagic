// Copyright 2019-2025 LibRaw LLC (info@libraw.org)
// Copyright (dcraw.c) 1997-2018 by Dave Coffin
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from ciff.cpp in LibRaw 0.22.3.

package libraw

import (
	"fmt"
	"slices"
	"strings"
)

// canonRows has the kinds of white balance in the order of a table.
type canonRows []int

// These are the tables with white balances of old PowerShot cameras and EOS cameras.
var (
	canonG9WB     = canonRows{wbiAuto, wbiDaylight, wbiCloudy, wbiTungsten, wbiFluorescent, wbiFluorescentHigh, wbiFlash, wbiUnderwater, wbiCustom1, wbiCustom2}
	canonD60WB    = canonRows{wbiAuto, wbiDaylight, wbiShade, wbiCloudy, wbiTungsten, wbiFLW, wbiFlash, wbiCustom, wbiKelvin}
	canonPro1WB   = canonRows{wbiCustom1, wbiCustom2, wbiDaylight, wbiCloudy, wbiTungsten, wbiFluorescent, wbiUnknown, wbiFlash}
	canonS60WB    = canonRows{wbiCustom1, wbiCustom2, wbiDaylight, wbiCloudy, wbiTungsten, wbiFluorescent, wbiFluorescentHigh, wbiUnknown, wbiUnderwater, wbiUnknown, wbiFlash}
	canonSettings = canonRows{
		wbiAuto, wbiDaylight, wbiCloudy, wbiTungsten, wbiFluorescent, wbiFlash, wbiCustom, wbiBW, wbiShade, wbiKelvin, wbiPCSet1, wbiPCSet2,
		wbiPCSet3, wbiUnknown, wbiFluorescentHigh, wbiCustom1, wbiCustom2, wbiUnderwater, wbiCustom3, wbiCustom4, wbiPCSet4, wbiPCSet5,
		wbiUnknown, wbiAuto1,
	}
)

// canonWB gives the kind of white balance for a number in a Canon file.
//
// Parameters:
//   - setting: the number.
func canonWB(setting int) int {
	if setting < 0 || setting >= len(canonSettings) {
		return wbiUnknown
	}
	return canonSettings[setting]
}

// ciffValues has the types of the CIFF entries that have the value in place of the length.
var ciffValues = []int{0x2007, 0x580b, 0x501c, 0x5029, 0x5813, 0x5814, 0x5817, 0x5834, 0x580e}

// ciffKeys decrypts the white balance of some cameras.
var ciffKeys = [2]uint16{0x410, 0x45f3}

// ciffDirectory is the state of the parser for a directory of a CIFF file.
type ciffDirectory struct {
	setting  int  // the number of the white balance, or -1
	inTable  bool // The white balance of the camera is possibly in the table that comes later.
	tableAt  int  // the position of the rows in this table
	isAsShot bool // The file told the white balance of the picture.
}

// parseCiff reads a directory of a CIFF file. This is the first raw format of Canon.
//
// Parameters:
//   - offset: the position of the directory.
//   - length: the size of the directory.
//   - depth: the number of directories around this one.
func (lr *libRaw) parseCiff(offset int64, length int, depth int) {
	in := lr.source.input
	if lr.ident.metadataBlocks++; lr.ident.metadataBlocks > 1025 {
		panic(errCorrupt)
	}
	in.seek(offset+int64(length)-4, 0)
	in.seek(int64(lr.get4())+offset, 0)
	count := int(lr.get2())
	if count < 1 || count|depth > 127 || int64(count*10)+offset > in.size() {
		return
	}
	dir := ciffDirectory{setting: -1}
	for range count {
		typ, size := int(lr.get2()), int(int32(lr.get4()))
		at := offset + int64(lr.get4())
		next := in.tell()
		isValue := slices.Contains(ciffValues, typ)
		if !isValue {
			in.seek(at, 0)
		}
		switch {
		case isValue:
			lr.parseCiffValue(typ, size, at)
		case at >= in.size():
		case (typ>>8+8)|8 == 0x38:
			lr.parseCiff(at, size, depth+1)
		default:
			lr.parseCiffTag(typ, size, &dir)
		}
		in.seek(next, 0)
	}
}

// parseCiffValue reads an entry that has the value in place of the length.
//
// Parameters:
//   - typ: the type of the entry.
//   - v: the value.
//   - at: the second value.
func (lr *libRaw) parseCiffValue(typ, v int, at int64) {
	switch typ {
	case 0x2007:
		lr.source.toffset, lr.thumb.tlength = at, uint32(v)
	case 0x501c:
		lr.other.isoSpeed = float32(v & 0xffff)
	case 0x5029:
		isZoom := v&0xffff == ftZoomLens
		lr.other.focalLen = float32(v>>16) / pick[float32](isZoom, 32, 1)
	case 0x580b:
		if lr.id.model != "Canon EOS D30" {
			lr.id.bodySerial = fmt.Sprintf("%d", v)
		} else {
			lr.id.bodySerial = fmt.Sprintf("%0x-%05d", v>>16, v&0xffff)
		}
	case 0x580e:
		lr.other.timestamp = int64(v)
	case 0x5834:
		lr.ident.uniqueId = uint64(uint32(v))
	}
}

// parseCiffTag reads an entry that has its data at the position of the file.
//
// Parameters:
//   - typ: the type of the entry.
//   - size: the size of the data.
//   - dir: the state of the parser.
func (lr *libRaw) parseCiffTag(typ, size int, dir *ciffDirectory) {
	in, mul, other, notes := lr.source.input, &lr.color.camMul, &lr.other, &lr.notes.canon
	switch typ {
	case 0x0032:
		if size == 768 { // EOS D30
			in.seek(72, 1)
			for c := range 4 {
				mul[c^c>>1] = 1024 / float32(max(1, lr.get2()))
			}
			if dir.setting == 0 {
				mul[0] = -1 // This selects the automatic white balance.
			}
		} else if mul[0] <= 0.001 || dir.inTable {
			lr.parseCiffColors(size, dir)
		}
	case 0x080a:
		start := in.tell()
		lr.id.maker = clipText(in.readText(64), 63)
		in.seek(start+int64(len(lr.id.maker))+1, 0)
		lr.id.model = clipText(in.readText(64), 63)
	case 0x080b:
		text := stread(min(uint32(size), 128), in)
		if hasPrefixFold(text, "Firmware Version") {
			text = text[len("Firmware Version"):]
		}
		notes.firmware = atof(strings.Trim(text, spaces))
	case 0x102a:
		lr.get2()
		other.isoSpeed = pow64(2, float32(int(lr.get2())+int(lr.get2()))/32-5) * 100
		lr.get2()
		other.aperture = canonAperture(lr.get2())
		other.shutter = pow64(2, -float32(int16(lr.get2()))/32)
		lr.get2()
		notes.wbi = int(lr.get2())
		dir.setting = pick(notes.wbi < len(canonSettings), notes.wbi, 0)
		in.seek(32, 1)
		if other.shutter > 1e6 {
			other.shutter = float32(lr.get2()) / 10
		}
	case 0x102c:
		// The number is above 512 for the Pro90 IS and the G1, and 276 for the EOS D30.
		if kind := lr.get2(); kind > 512 {
			in.seek(118, 1)
			for c := range 4 {
				mul[c^2] = float32(lr.get2())
			}
		} else if kind != 276 { // G2, S30 and S40
			in.seek(98, 1)
			for c := range 4 {
				mul[c^c>>1^1] = float32(lr.get2())
			}
			dir.inTable, dir.tableAt = true, -14
			dir.isAsShot = dir.isAsShot || mul[0] > 0.001
		}
	case 0x102d:
		lr.canonCameraSettings()
	case 0x1030:
		if dir.setting >= 0 && 0x18040>>dir.setting&1 != 0 {
			lr.ciffBlock1030()
		}
	case 0x1031:
		lr.get2()
		notes.sensorWidth, notes.sensorHeight = int16(lr.get2()), int16(lr.get2())
		lr.sizes.rawWidth, lr.sizes.rawHeight = int(notes.sensorWidth), int(notes.sensorHeight)
		in.seek(4, 1)
		notes.defaultCropAbsolute = lr.getCanonArea()
	case 0x10a9:
		lr.parseCiffBalance(dir.setting)
	case 0x180e:
		other.timestamp = int64(lr.get4())
	case 0x1810:
		lr.sizes.width, lr.sizes.height = int(int32(lr.get4())), int(int32(lr.get4()))
		lr.sizes.pixelAspect = float64(bitsToFloat(lr.get4()))
		lr.sizes.flip = int(int32(lr.get4()))
	case 0x1818:
		lr.get4()
		other.shutter = pow64(2, -bitsToFloat(lr.get4()))
		other.aperture = pow64(2, bitsToFloat(lr.get4())/2)
	case 0x1835:
		lr.unpacker.tiffCompress = lr.get4()
	}
}

// parseCiffBalance reads the white balance of the EOS D60, 10D and 300D, and the black levels.
//
// Parameters:
//   - setting: the number of the white balance, or -1.
func (lr *libRaw) parseCiffBalance(setting int) {
	count, size := (int(lr.get2())-2)/8-1, 7
	switch {
	case count == 0:
		size = 0
	case count < 7:
		size = 1
	case count == 9:
		size = 9
	}
	rows := make([][4]uint16, size+1)
	for i := range rows {
		for c := range 4 {
			rows[i][c^c>>1] = lr.get2()
		}
	}
	row := 0
	if count == 7 && setting >= 0 && setting < 9 && setting != 6 || count == 9 && setting >= 0 && setting < 10 {
		row = slices.Index(canonD60WB, canonWB(setting))
	}
	if count <= 7 || count == 9 {
		lr.color.camMul = [4]float32{}
		for c := 0; c < 4 && row >= 0 && size > 0; c++ {
			lr.color.camMul[c] = float32(rows[row][c])
		}
	}
	lr.setCanonBlack(rows[len(rows)-1])
}

// parseCiffColors reads the white balance of old PowerShot cameras.
//
// Parameters:
//   - size: the size of the table.
//   - dir: the state of the parser.
func (lr *libRaw) parseCiffColors(size int, dir *ciffDirectory) {
	var rows canonRows
	keys, kind, useTable := ciffKeys, lr.get2(), true
	switch {
	case kind == keys[0] && size == 2048: // Pro1
		rows, dir.tableAt = canonPro1WB, 8
	case kind == keys[0] && size == 3072: // S60, S70 and G6
		rows, dir.tableAt = canonS60WB, 16
	case kind == 0 && size == 2048: // G2, S30, S40, S45, S50, G3 and G5
		rows, keys = canonPro1WB, [2]uint16{}
		useTable = lr.notes.canon.firmware >= 1.02
	default:
		return
	}
	want := canonWB(dir.setting)
	if want == wbiCustom {
		want = wbiDaylight
	}
	row := slices.Index(rows, want)
	if useTable && !dir.isAsShot && want != wbiAuto && want != wbiUnknown && row >= 0 {
		lr.source.input.seek(int64(78+dir.tableAt+8*row), 1)
		for c := range 4 {
			lr.color.camMul[c^c>>1^1] = float32(lr.get2() ^ keys[c&1])
		}
		dir.isAsShot = true
	}
	if !dir.isAsShot {
		lr.color.camMul[0] = -1 // This selects the automatic white balance.
	}
}

// ciffBlock1030 reads the correction of the white level for 8 by 8 pixels.
func (lr *libRaw) ciffBlock1030() {
	lr.get2()
	if lr.get4() != 0x80008 || lr.get4() == 0 {
		return
	}
	bpp := int(lr.get2())
	if bpp != 10 && bpp != 12 {
		return
	}
	vbits, count := 0, 0
	var bitbuf uint64
	for row := range 8 {
		for col := range 8 {
			if vbits < bpp {
				bitbuf = bitbuf<<16 | uint64(lr.get2()^ciffKeys[count&1])
				count++
				vbits += 16
			}
			vbits -= bpp
			lr.color.white[row][col] = uint16(bitbuf >> vbits & (1<<bpp - 1))
		}
	}
}

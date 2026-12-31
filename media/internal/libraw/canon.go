// Copyright 2019-2025 LibRaw LLC (info@libraw.org)
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from canon.cpp in LibRaw 0.22.3.

package libraw

import (
	"slices"
	"strconv"
)

// canonBase is the first number of the EOS cameras.
const canonBase = 0x80000000

// getCanonArea reads the edges of an area: left, top, right and bottom.
func (lr *libRaw) getCanonArea() area {
	return area{l: int16(lr.get2()), t: int16(lr.get2()), r: int16(lr.get2()), b: int16(lr.get2())}
}

// canonAperture gives the aperture for a number in a Canon file.
//
// Parameters:
//   - v: the number.
func canonAperture(v uint16) float32 {
	if v == 0xffe0 || v == 0x7fff {
		return 0
	}
	return pow64(2, float32(v)/64)
}

// hasFirmwareVersion tells if a table has a firmware version, such as 1.0.5, at a position. This
// position tells which version of the table it is.
//
// Parameters:
//   - data: the table.
//   - at: the position.
func hasFirmwareVersion(data []byte, at int) bool {
	if len(data) <= at+5 {
		return false
	}
	v := data[at:]
	return isDigit(v[0]) && v[1] == '.' && isDigit(v[2]) && v[3] == '.' && isDigit(v[4]) && (v[5] == 0 || isSpace(v[5]))
}

// canonInfoLayout has the positions in the table with information about the camera.
type canonInfoLayout struct {
	firmware int // the position of the firmware version, or 0 if there is only one layout
	flip     int // the position of the orientation, or 0
	focal    int // the position of the shortest focal length of the lens, or 0
}

// canonInfoLayouts has the layouts for the cameras. The key is the number of the camera without
// canonBase. The program uses the first layout that has its firmware version at the correct
// position.
var canonInfoLayouts = map[uint64][]canonInfoLayout{
	372: {{0, 0, 0x11}}, 392: {{0, 0, 0x11}}, 562: {{0, 0, 0x11}},
	361: {{0, 0x30, 0x113}}, 533: {{0, 0x30, 0x113}},
	641: {{0x1e8, 0x35, 0x150}, {0x1ed, 0x35, 0x151}, {0, 0x35, 0}},
	617: {{0x280, 0x7d, 0x1a9}, {0x285, 0x7d, 0x1ae}, {0, 0x7a, 0x1a2}},
	531: {{0, 0x27, 0x93}}, 536: {{0, 0x31, 0xe8}},
	645: {{0x22c, 0x79, 0x14d}, {0x22d, 0x7a, 0x14e}, {0x23c, 0x7d, 0x155}, {0x242, 0x83, 0x15b}, {0x247, 0x83, 0x160}},
	841: {{0, 0x96, 0}}, 898: {{0, 0x96, 0}}, 1025: {{0, 0x96, 0}}, 770: {{0, 0x83, 0x163}},
	592: {{0x1a8, 0x31, 0x110}, {0x1ac, 0x35, 0x114}},
	400: {{0, 0x30, 0xd8}}, 609: {{0, 0x31, 0xec}}, 647: {{0, 0x36, 0xea}}, 807: {{0, 0x3a, 0xea}},
	805: {{0, 0x84, 0x168}}, 848: {{0, 0x96, 0x18b}}, 374: {{0, 0x30, 0}}, 594: {{0, 0x31, 0xf8}},
	624: {{0, 0x35, 0x101}}, 646: {{0, 0x38, 0xec}}, 648: {{0, 0x38, 0xec}}, 769: {{0, 0x7d, 0x129}},
	806: {{0, 0x7d, 0x129}}, 915: {{0, 0x96, 0x186}}, 839: {{0, 0x96, 0x186}}, 596: {{0, 0x30, 0xe4}},
}

// canonNotes has the data that the parser keeps between the entries of the notes.
type canonNotes struct {
	info []byte // the table with information about the camera
	size int    // the number of values in the table
	typ  int    // the TIFF type of the table
}

// setCanonInfo reads the orientation and the focal lengths of the lens from the table with
// information about the camera.
//
// Parameters:
//   - notes: the table.
//   - writer: the kind of the file.
func (lr *libRaw) setCanonInfo(notes canonNotes, writer noteWriter) {
	info, size, lens := notes.info, notes.size, &lr.lens.makernotes
	if size < 16 {
		return
	}
	id := lr.ident.uniqueId - canonBase
	i := slices.IndexFunc(canonInfoLayouts[id], func(l canonInfoLayout) bool {
		return l.firmware == 0 || hasFirmwareVersion(info, l.firmware)
	})
	var layout canonInfoLayout
	if i >= 0 {
		layout = canonInfoLayouts[id][i]
	}
	if layout.flip != 0 && layout.flip < size && info[layout.flip] < 3 {
		lr.setCanonFlip(info[layout.flip])
	} else if notes.typ == exiftagTypeUndefined && lr.sget2(info) == 0xaaaa && writer == noteInRaw {
		at := 2
		for at < size && lr.sget2(info[at:]) != 0xbbbb {
			at++
		}
		for at += 2; at < size-5; at += 4 {
			if lr.sget4(info[at:]) == 257 && at+8 < len(info) && info[at+8] < 3 {
				lr.setCanonFlip(info[at+8])
				break
			}
		}
	}
	read, at := lr.sget2Rev, layout.focal
	if id == 1 || id == 359 {
		read, at = lr.sget2, 0x0e
	}
	if at == 0 {
		return
	}
	for i, field := range []*float32{&lens.minFocal, &lens.maxFocal} {
		if *field == 0 && at+2*i < size {
			*field = float32(read(info[at+2*i:]))
		}
	}
}

// setCanonFlip sets the orientation of the picture.
//
// Parameters:
//   - v: the number in the file, from 0 to 2.
func (lr *libRaw) setCanonFlip(v byte) { lr.notes.canon.makernotesFlip = [3]int{0, 6, 5}[v] }

// canonCameraSettings reads the format of the picture and the focal lengths of the lens.
func (lr *libRaw) canonCameraSettings() {
	in, lens := lr.source.input, &lr.lens.makernotes
	in.seek(9*2, 1)
	lr.notes.canon.recordMode = int16(lr.get2())
	in.seek(13*2, 1)
	longest, shortest := float32(lr.get2()), float32(lr.get2())
	unit := float32(max(1, lr.get2()))
	lens.minFocal, lens.maxFocal = shortest/unit, longest/unit
}

// canonShotInfo reads the ISO speed, the time, the aperture and the kind of the white balance.
//
// Parameters:
//   - writer: the kind of the file.
func (lr *libRaw) canonShotInfo(writer noteWriter) {
	var v [22]uint16
	for i := range v {
		v[i] = lr.get2()
	}
	other := &lr.other
	if writer == noteInRaw {
		if v[2] != 0x7fff && (other.isoSpeed == 0 || other.isoSpeed == 65535) {
			other.isoSpeed = floor32(100 * pow64(2, float32(int(int16(v[1]))+int(int16(v[2])))/32-5))
		}
		if v[5] != 0xffff && other.shutter == 0 {
			other.shutter = pow64(2, float32(int16(v[5]))/-32)
		}
		lr.notes.canon.wbi = int(v[7])
	}
	if other.aperture == 0 {
		other.aperture = canonAperture(v[4])
		if other.aperture < 0.7 {
			other.aperture = canonAperture(v[21])
		}
	}
}

// parseCanonMakernotes reads an entry of the notes of a Canon camera.
//
// Parameters:
//   - t: the entry.
//   - writer: the kind of the file.
//   - notes: the data that the function keeps between the entries.
func (lr *libRaw) parseCanonMakernotes(t tiffTag, writer noteWriter, notes *canonNotes) {
	in, own := lr.source.input, &lr.notes.canon
	switch t.id {
	case 0x0001:
		lr.canonCameraSettings()
	case 0x0004:
		lr.canonShotInfo(writer)
	case 0x000c:
		lr.id.bodySerial = strconv.Itoa(int(int32(lr.get4())))
	case 0x000d:
		if t.length < 256000 {
			size := pick(t.typ == exiftagTypeLong, 4*t.length, t.length)
			*notes = canonNotes{make([]byte, max(16, size)+16), t.length, t.typ}
			in.read(notes.info[:size])
		}
	case 0x0010:
		lr.ident.uniqueId = uint64(lr.get4())
		lr.setCanonInfo(*notes, writer)
		*notes = canonNotes{}
	case 0x00e0:
		lr.get2()
		own.sensorWidth, own.sensorHeight = int16(lr.get2()), int16(lr.get2())
		in.seek(4, 1)
		own.defaultCropAbsolute = lr.getCanonArea()
	case 0x4001:
		if t.length > 500 {
			lr.canonColors(t.length)
		}
	}
	if writer != noteInRaw {
		return
	}
	switch t.id {
	case 0x0007:
		lr.color.model2 = in.gets(64)
	case 0x0029: // This is the white balance of the PowerShot G9.
		row := max(0, slices.Index(canonG9WB[:], canonWB(own.wbi)))
		in.seek(int64(8+32*row), 1)
		for c := range 4 {
			lr.color.camMul[c^c>>1^1] = float32(int32(lr.get4()))
		}
	case 0x0081: // EOS-1D and EOS-1Ds
		lr.unpacker.dataOffset = int64(lr.get4())
		in.seek(lr.unpacker.dataOffset+41, 0)
		lr.sizes.rawHeight, lr.sizes.rawWidth = int(lr.get2())*2, int(lr.get2())
		lr.id.filters = 0x61616161
	case 0x00a4: // EOS-1D and EOS-1Ds
		in.seek(int64(own.wbi*48), 1)
		for c := range 3 {
			lr.color.camMul[c] = float32(lr.get2())
		}
	case 0x4021:
		if own.multishot[0] = lr.get4(); own.multishot[0] != 0 {
			if own.multishot[1] = lr.get4(); own.multishot[1] != 0 {
				lr.color.camMul = [4]float32{1024, 1024, 1024, 1024}
			}
		}
	}
}

// canonColorLayout has the positions of the data in the table with the colors. A position is
// a number of 16-bit values.
type canonColorLayout struct {
	sizes  []int       // the sizes of the tables that have this layout
	mul    int         // the position of the white balance
	sraw   int         // the position of the levels of small raw pictures, or 0
	black  int         // the position of the black levels, or 0
	black2 int         // the position of the black levels that apply if the first ones are 0
	other  map[int]int // the positions of the black levels for some versions of the table
}

// canonColorLayouts has the layouts of the tables with the colors.
var canonColorLayouts = []canonColorLayout{
	{sizes: []int{582}, mul: 25, black: 0xa6},
	{sizes: []int{653}, mul: 34, black: 0x11e},
	{sizes: []int{796}, mul: 63, black: 0xc4},
	{sizes: []int{674, 692, 702, 1227, 1250, 1251, 1337, 1338, 1346}, mul: 63, sraw: 78, black: 0xe7,
		other: map[int]int{4: 0x2b4, 5: 0x2b4, 6: 0x2cb, 7: 0x2cb, 9: 0x2cf}},
	{sizes: []int{5120}, mul: 71, other: map[int]int{0xfffc: 0x14d, 0xfffd: 0x108}},
	{sizes: []int{1273, 1275}, mul: 63, sraw: 98, black: 0x1df},
	{sizes: []int{1312, 1313, 1316, 1506}, mul: 63, sraw: 123, other: map[int]int{10: 0x1f8, 11: 0x2d8}},
	{sizes: []int{1560, 1592, 1353, 1602}, mul: 63, sraw: 128, black: 0x30a, other: map[int]int{14: 0x22c}},
	{sizes: []int{1820, 1824, 1816}, mul: 71, black: 71 + 721, black2: 71 + 258},
	{sizes: []int{1770, 2024, 3656}, mul: 85, black: 85 + 721, black2: 85 + 258},
	{sizes: []int{3973, 3778}, mul: 105, black: 105 + 0x213, black2: 105 + 0x102},
	{sizes: []int{4528}, mul: 105, black: 105 + 0x227, black2: 105 + 0x116},
}

// canonColors reads the white balance and the black levels.
//
// Parameters:
//   - size: the number of values in the table.
func (lr *libRaw) canonColors(size int) {
	i := slices.IndexFunc(canonColorLayouts, func(l canonColorLayout) bool { return slices.Contains(l.sizes, size) })
	if i < 0 {
		return
	}
	layout, start := canonColorLayouts[i], lr.source.input.tell()
	// levels reads the levels of the four filters at a position.
	levels := func(at int) (v [4]uint16) {
		lr.source.input.seek(start+int64(2*at), 0)
		for c := range v {
			v[c^c>>1] = lr.get2()
		}
		return v
	}
	version := int(lr.get2())
	for c, v := range levels(layout.mul) {
		lr.color.camMul[c] = float32(v)
	}
	if layout.sraw != 0 {
		mul := levels(layout.sraw)
		scale := float32(slices.Max(mul[:])) / 1024
		for c, v := range mul {
			lr.unpacker.srawMul[c] = uint16(int(float32(v) * scale))
		}
	}
	black, ok := layout.other[version]
	if !ok {
		black = layout.black
	}
	for _, at := range [2]int{black, layout.black2} {
		if at != 0 && lr.setCanonBlack(levels(at)) {
			break
		}
	}
}

// setCanonBlack stores the black levels, and tells if they are not 0.
//
// Parameters:
//   - levels: the levels.
func (lr *libRaw) setCanonBlack(levels [4]uint16) bool {
	notes, sum := &lr.notes.canon, 0
	for c, v := range levels {
		notes.channelBlackLevel[c] = uint32(v)
		sum += int(v)
	}
	notes.averageBlackLevel = uint32(sum / 4)
	return notes.averageBlackLevel != 0
}

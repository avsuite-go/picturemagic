// Copyright 2019-2025 LibRaw LLC (info@libraw.org)
// Copyright (dcraw.c) 1997-2018 by Dave Coffin
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from mediumformat.cpp and p1.cpp in LibRaw 0.22.3.

package libraw

import (
	"math"
	"strings"
)

// maxLeafDepth is the largest number of Leaf records in each other.
const maxLeafDepth = 63

// leafModels has the names of the digital backs of Leaf by their number.
var leafModels = [39]string{
	"", "DCB2", "Volare", "Cantare", "CMost", "Valeo 6", "Valeo 11", "Valeo 22", "Valeo 11p", "Valeo 17", "", "Aptus 17", "Aptus 22", "Aptus 75", "Aptus 65", "Aptus 54S",
	"Aptus 65S", "Aptus 75S", "AFi 5", "AFi 6", "AFi 7", "AFi-II 7", "Aptus-II 7", "", "Aptus-II 6", "AFi-II 10", "", "Aptus-II 10", "Aptus-II 5", "", "DM33", "",
	"", "Aptus-II 10R", "Aptus-II 8", "", "Aptus-II 12", "", "AFi-II 12",
}

// parsePhaseOne reads the directory of a file of a Phase One digital back.
//
// Parameters:
//   - base: the position of the directory header.
func (lr *libRaw) parsePhaseOne(base int64) {
	in, p := lr.source.input, &lr.color.phaseOneData
	*p = ph1{}
	in.seek(base, 0)
	lr.unpacker.order = int16(lr.get4())
	if lr.get4()>>8 != 0x526177 { // The text "Raw".
		return
	}
	offset := lr.get4()
	if offset == 0xbad0bad {
		return
	}
	in.seek(int64(offset)+base, 0)
	hasBody := false
	for t := range lr.phaseOneTags(base, true) {
		lr.parsePhaseOneTag(t, base)
		if t.id == 0x0410 {
			body := stread(min(t.length, 64), in)
			hasBody = body != "" && body[0] != 0xff
		}
	}
	if !hasBody && lr.id.bodySerial == "" {
		lr.readPhaseOneSerial()
	}
	switch {
	case p.format == 6:
		lr.loadRaw = loadPhaseOneS
	case p.format < 3:
		lr.loadRaw = loadPhaseOne
	default:
		lr.loadRaw = loadPhaseOneC
	}
	lr.color.maximum = 0xffff
	lr.id.maker = "Phase One"
	if lr.id.model == "" {
		switch lr.sizes.rawHeight {
		case 2060:
			lr.id.model = "LightPhase"
		case 2682:
			lr.id.model = "H 10"
		case 4128:
			lr.id.model = "H 20"
		case 5488:
			lr.id.model = "H 25"
		}
	}
}

// parsePhaseOneTag reads one entry of the directory of a Phase One file.
//
// Parameters:
//   - t: the entry. The position of the file is at its values.
//   - base: the position that the offsets count from.
func (lr *libRaw) parsePhaseOneTag(t phaseOneTag, base int64) {
	p, s, u, lens := &lr.color.phaseOneData, &lr.sizes, &lr.unpacker, &lr.lens.makernotes
	value := int(int32(t.data))
	switch t.id {
	case 0x0100:
		s.flip = int("0653"[t.data&3] - '0')
	case 0x0102:
		lr.id.bodySerial = stread(min(t.length, 64), lr.source.input)
	case 0x0106:
		var romm [3][3]float32
		for i := range 9 {
			romm[i/3][i%3] = lr.getrealf(exiftagTypeFloat)
		}
		useMatrixTo(&lr.color, &rommCoeffRgbRomm, &romm)
	case 0x0107:
		for c := range 3 {
			lr.color.camMul[c] = lr.getrealf(exiftagTypeFloat)
		}
	case 0x0108:
		s.rawWidth = value
	case 0x0109:
		s.rawHeight = value
	case 0x010a:
		s.leftMargin = value
	case 0x010b:
		s.topMargin = value
	case 0x010c:
		s.width = value
	case 0x010d:
		s.height = value
	case 0x010e:
		p.format = value
	case 0x010f:
		u.dataOffset, u.dataSize = int64(t.data)+base, int64(t.length)
	case 0x0110:
		u.metaOffset, u.metaLength = int64(t.data)+base, uint32(t.length)
	case 0x0112:
		p.keyOff = int(t.at)
	case 0x0210:
		p.tag210 = bitsToFloat(t.data)
	case 0x021a:
		p.tag21a = value
	case 0x021c:
		u.stripOffset = int64(t.data) + base
	case 0x021d:
		p.tBlack = value
	case 0x0222:
		p.splitCol = value
	case 0x0223:
		p.blackCol = int(int32(int64(t.data) + base))
	case 0x0224:
		p.splitRow = value
	case 0x0225:
		p.blackRow = int(int32(int64(t.data) + base))
	case 0x0301:
		lr.readPhaseOneModel()
	case 0x0416:
		if lens.minFocal = lr.phaseOneReal(t); lens.minFocal > 1000 {
			lens.minFocal = 0
		}
	case 0x0417:
		lens.maxFocal = lr.phaseOneReal(t)
	}
}

// readPhaseOneModel finds the name of the digital back in the text about the firmware.
// The text has the name first, and then a letter for the camera body, such as "-H".
func (lr *libRaw) readPhaseOneModel() {
	text := lr.source.input.readText(255)
	lr.notes.phaseOneFirmware = text
	model := clipText(text, 63)
	if name, _, found := strings.Cut(model, " camera"); found {
		model = name
	} else {
		model, _, _ = strings.Cut(model, ",")
	}
	lr.id.model, _, _ = strings.Cut(model, "-")
}

// readPhaseOneSerial reads the serial number from the calibration data of a Phase One file.
func (lr *libRaw) readPhaseOneSerial() {
	in, meta := lr.source.input, lr.unpacker.metaOffset
	in.seek(meta, 0)
	lr.unpacker.order = int16(lr.get2())
	in.seek(6, 1)
	in.seek(meta+int64(lr.get4()), 0)
	for t := range lr.phaseOneTags(meta, false) {
		if t.id == 0x0407 {
			lr.id.bodySerial = stread(min(t.length, 64), in)
		}
	}
}

// parseMos reads the metadata records of Leaf digital backs. A record can have other records.
//
// Parameters:
//   - offset: the position of the first record.
//   - depth: the number of permitted levels.
func (lr *libRaw) parseMos(offset int64, depth int) {
	if depth == 0 {
		panic(errCorrupt)
	}
	in := lr.source.input
	in.seek(offset, 0)
	planes, first := 0, 0                          // The number of samples of a pixel, and the turn of the filter pattern.
	for in.eof() == 0 && lr.get4() == 0x504b5453 { // The text "PKTS".
		lr.get4()
		name := in.readText(40)
		size := lr.get4()
		start := in.tell()
		switch name {
		case "CaptProf_number_of_planes":
			in.scanInt(&planes)
		case "CaptProf_mosaic_pattern":
			for c := range 4 {
				number := 0
				if in.scanInt(&number); number == 1 {
					first = c ^ c>>1
				}
			}
		default:
			lr.parseLeafRecord(name, start, size)
		}
		lr.parseMos(start, depth-1)
		in.seek(start+int64(size), 0)
	}
	if planes != 0 {
		lr.id.filters = 0
		if planes == 1 {
			lr.id.filters = 0x01010101 * uint32("\x94\x61\x16\x49"[(lr.sizes.flip/90+first)&3])
		}
	}
}

// parseLeafRecord reads a metadata record of a Leaf digital back.
//
// Parameters:
//   - name: the name of the record.
//   - start: the position of its data, which is the current position of the file.
//   - size: the length of its data.
func (lr *libRaw) parseLeafRecord(name string, start int64, size uint32) {
	in := lr.source.input
	switch name {
	case "back_serial_number":
		if words := strings.Fields(stread(min(size, 64), in)); len(words) > 0 {
			lr.id.bodySerial = words[0]
		}
	case "JPEG_preview_data":
		lr.source.toffset, lr.thumb.tlength = start, size
	case "icc_camera_profile":
		lr.source.profileOffset, lr.source.profileLength = start, size
	case "ShootObj_back_type":
		number := 0
		if in.scanInt(&number); number >= 0 && number < len(leafModels) {
			lr.id.model = leafModels[number]
		}
	case "icc_camera_to_tone_matrix":
		lr.readLeafMatrix(func() float32 { return math.Float32frombits(lr.get4()) })
	case "CaptProf_color_matrix":
		value := float32(0)
		lr.readLeafMatrix(func() float32 { in.scanFloat(&value); return value })
	case "CaptProf_raw_data_rotation":
		in.scanInt(&lr.sizes.flip)
	case "ImgProf_rotation_angle":
		angle := 0
		in.scanInt(&angle)
		lr.sizes.flip = angle - lr.sizes.flip
	case "NeutObj_neutrals":
		if lr.color.camMul[0] == 0 {
			lr.readLeafBalance()
		}
	case "Rows_data":
		lr.unpacker.loadFlags = lr.get4()
	}
}

// readLeafMatrix reads the color matrix of a Leaf digital back.
//
// Parameters:
//   - read: reads the next number.
func (lr *libRaw) readLeafMatrix(read func() float32) {
	var romm [3][3]float32
	for i := range 9 {
		romm[i/3][i%3] = read()
	}
	useMatrixTo(&lr.color, &rommCoeffRgbRomm, &romm)
}

// readLeafBalance reads the white balance of a Leaf digital back: a sum, and the values of a
// neutral color.
func (lr *libRaw) readLeafBalance() {
	var neutral [4]int
	for c := range neutral {
		lr.source.input.scanInt(&neutral[c])
	}
	for c := range 3 {
		if neutral[c+1] != 0 {
			lr.color.camMul[c] = float32(neutral[0]) / float32(neutral[c+1])
		}
	}
}

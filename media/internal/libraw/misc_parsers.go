// Copyright 2019-2025 LibRaw LLC (info@libraw.org)
// Copyright (dcraw.c) 1997-2018 by Dave Coffin
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from misc_parsers.cpp in LibRaw 0.22.3.

package libraw

import (
	"encoding/binary"
	"fmt"
	"slices"
	"strings"
	"time"
)

// nikonE2100 tells if the first rows have the data of a Nikon E2100. The E2500 has files of the
// same size.
func (lr *libRaw) nikonE2100() bool {
	in := lr.source.input
	in.seek(0, 0)
	for range 1024 {
		if t := in.next(12); t[2]&t[4]&t[7]&t[9]>>4&t[1]&t[6]&t[8]&t[11]&3 != 3 {
			return false
		}
	}
	return true
}

// nikonE995 tells if the usual values of the bytes are the ones of a Nikon E995.
func (lr *libRaw) nikonE995() bool {
	in := lr.source.input
	var counts [256]int
	in.seek(-2000, 2)
	for range 2000 {
		if c := in.getChar(); c >= 0 {
			counts[c]++
		}
	}
	return min(counts[0x00], counts[0x55], counts[0xaa], counts[0xff]) >= 200
}

// nikon3700 finds the camera from the settings of the lens, for cameras that have files of the
// same size.
func (lr *libRaw) nikon3700() {
	in := lr.source.input
	in.seek(3072, 0)
	data := in.next(24)
	id := &lr.id
	switch data[8]&3<<4 | data[20]&3 {
	case 0x00:
		id.maker, id.model, id.makerIndex = "Pentax", "Optio 33WR", cameramakerPentax
	case 0x03:
		id.maker, id.model, id.makerIndex = "Nikon", "E3200", cameramakerNikon
	case 0x32:
		id.maker, id.model, id.makerIndex = "Nikon", "E3700", cameramakerNikon
	case 0x33:
		id.maker, id.model, id.makerIndex = "Olympus", "C-740UZ", cameramakerOlympus
	}
}

// minoltaZ2 tells if the end of the file has the data of a Minolta DiMAGE Z2. The Nikon E4300 has
// files of the same size with zeros at the end.
func (lr *libRaw) minoltaZ2() bool {
	in, count := lr.source.input, 0
	in.seek(-424, 2)
	for _, v := range in.next(424) {
		if v != 0 {
			count++
		}
	}
	return count > 20
}

// canonS2is tells if the first rows are the ones of a Canon PowerShot S2 IS. The PowerShot A610
// has files of the same size.
func (lr *libRaw) canonS2is() bool {
	in := lr.source.input
	for row := range 100 {
		in.seek(int64(row*3340+3284), 0)
		if in.getChar() > 15 {
			return true
		}
	}
	return false
}

// parseCine reads the header of a file of a Phantom high speed camera.
func (lr *libRaw) parseCine() {
	in, s, mul := lr.source.input, &lr.sizes, &lr.color.camMul
	lr.unpacker.order = littleEndian
	in.seek(4, 0)
	version := lr.get2()
	in.seek(14, 1)
	lr.id.rawCount = pick(version == 2, lr.get4(), 0)
	header, setup, images := int64(lr.get4()), int64(lr.get4()), int64(lr.get4())
	lr.other.timestamp = int64(lr.get4())
	if trigger := lr.get4(); trigger != 0 {
		lr.other.timestamp = int64(trigger)
	}
	in.seek(header+4, 0)
	s.rawWidth, s.rawHeight = int(uint16(lr.get4())), int(uint16(lr.get4()))
	lr.get2()
	switch lr.get2() {
	case 8:
		lr.loadRaw = loadEightBit
	case 16:
		lr.loadRaw = loadUnpacked
	}
	in.seek(setup+792, 0)
	lr.id.maker, lr.id.model = "CINE", fmt.Sprint(lr.get4())
	in.seek(12, 1)
	switch lr.get4() & 0xffffff {
	case 3:
		lr.id.filters = 0x94949494
	case 4:
		lr.id.filters = 0x49494949
	default:
		lr.id.rawCount = 0
	}
	in.seek(72, 1)
	switch (lr.get4() + 3600) % 360 {
	case 270:
		s.flip = 4
	case 180:
		s.flip = 1
	case 90:
		s.flip = 7
	case 0:
		s.flip = 2
	}
	mul[0], mul[2] = lr.getrealf(exiftagTypeFloat), lr.getrealf(exiftagTypeFloat)
	lr.color.maximum = 1<<max(1, min(lr.get4(), 31)) - 1
	in.seek(668, 1)
	lr.other.shutter = float32(lr.get4()) / 1000000000
	in.seek(images, 0)
	lr.unpacker.dataOffset = int64(lr.get4()) + 8 + int64(lr.get4())<<32
}

// parseSmal reads the header of a file of a camera with a SMaL sensor.
//
// Parameters:
//   - offset: the position of the header.
//   - size: the size of the file, which the header must also have.
func (lr *libRaw) parseSmal(offset, size int64) {
	in, s := lr.source.input, &lr.sizes
	in.seek(offset+2, 0)
	lr.unpacker.order = littleEndian
	version := in.getChar()
	if version == 6 {
		in.seek(5, 1)
	}
	if int64(lr.get4()) != size {
		return
	}
	if version > 6 {
		lr.unpacker.dataOffset = int64(lr.get4())
	}
	s.height, s.width = int(lr.get2()), int(lr.get2())
	s.rawHeight, s.rawWidth = s.height, s.width
	lr.id.maker, lr.id.model = "SMaL", fmt.Sprintf("v%d %dx%d", version, s.width, s.height)
	switch version {
	case 6:
		lr.loadRaw = loadSmalV6
	case 9:
		lr.loadRaw = loadSmalV9
	}
}

// parseRollei reads the text header of a Rollei d530flex file.
func (lr *libRaw) parseRollei() {
	in := lr.source.input
	var year, month, day, hour, minute, second int
	in.seek(0, 0)
	for line := make([]byte, 128); in.getLine(line, 128) && line[0] != 0; {
		text := cString(line)
		key, val, _ := strings.Cut(text, "=")
		switch key {
		case "DAT":
			fmt.Sscanf(val, "%d.%d.%d", &day, &month, &year)
		case "TIM":
			fmt.Sscanf(val, "%d:%d:%d", &hour, &minute, &second)
		case "HDR":
			lr.source.toffset = int64(atoi(val))
		case "X  ":
			lr.sizes.rawWidth = int(uint16(atoi(val)))
		case "Y  ":
			lr.sizes.rawHeight = int(uint16(atoi(val)))
		case "TX ":
			lr.thumb.twidth = uint16(atoi(val))
		case "TY ":
			lr.thumb.theight = uint16(atoi(val))
		case "APT":
			lr.other.aperture = float32(atof(val))
		case "SPE":
			lr.other.shutter = float32(atof(val))
		case "FOCLEN":
			lr.other.focalLen = float32(atof(val))
		case "BLKOFS":
			lr.color.black = uint32(atoi(val) + 1)
		case "ORI":
			switch atoi(val) {
			case 1:
				lr.sizes.flip = 6
			case 2:
				lr.sizes.flip = 3
			case 3:
				lr.sizes.flip = 5
			}
		}
		if strings.HasPrefix(key, "EOHD") {
			break
		}
	}
	lr.unpacker.dataOffset = lr.source.toffset + int64(lr.thumb.twidth)*int64(lr.thumb.theight)*2
	lr.setTime(year, month, day, hour, minute, second)
	lr.id.maker = "Rollei"
	lr.id.model = "d530flex"
	lr.unpacker.thumbFormat = internalThumbnailRollei
}

// parseSinarIa reads the directory of a file of a Sinar digital back.
func (lr *libRaw) parseSinarIa() {
	in, u := lr.source.input, &lr.unpacker
	u.order = littleEndian
	in.seek(4, 0)
	count := int(int32(lr.get4()))
	if count < 1 || count > 8192 {
		return
	}
	in.seek(int64(lr.get4()), 0)
	for range count {
		offset := int64(int32(lr.get4()))
		lr.get4()
		switch cString(in.next(8)) {
		case "META":
			u.metaOffset = offset
		case "THUMB":
			lr.source.toffset = offset
		case "RAW0":
			u.dataOffset = offset
		}
	}
	in.seek(u.metaOffset+20, 0)
	lr.id.maker, lr.id.model, _ = strings.Cut(clipText(in.readText(64), 63), " ")
	lr.sizes.rawWidth, lr.sizes.rawHeight = int(lr.get2()), int(lr.get2())
	lr.loadRaw = loadUnpacked
	lr.get4()
	lr.thumb.twidth, lr.thumb.theight = lr.get2(), lr.get2()
	u.thumbFormat = internalThumbnailPPM
	lr.color.maximum = 0x3fff
}

// parseKyocera reads the header of a file of a Contax N Digital.
func (lr *libRaw) parseKyocera() {
	in, other := lr.source.input, &lr.other
	speeds := [...]float32{25, 32, 40, 50, 64, 80, 100, 125, 160, 200, 250, 320, 400}
	in.seek(33, 0)
	lr.getTimestamp(true)
	in.seek(52, 0)
	if c := int(lr.get4()) - 7; c >= 0 && c < len(speeds) {
		other.isoSpeed = speeds[c]
	}
	other.shutter = pow64(2, float32(lr.get4())/8) / 16000
	for c := range 4 {
		lr.color.camMul[c^c>>1] = float32(lr.get4())
	}
	in.seek(88, 0)
	other.aperture = pow64(2, float32(lr.get4())/16)
	in.seek(112, 0)
	other.focalLen = float32(lr.get4())
}

// parseJpeg reads the size and the metadata of a JPEG file.
//
// Parameters:
//   - offset: the position of the file.
func (lr *libRaw) parseJpeg(offset int64) {
	in := lr.source.input
	in.seek(offset, 0)
	if in.getChar() != 0xff || in.getChar() != 0xd8 {
		return
	}
	for in.getChar() == 0xff {
		mark := in.getChar()
		if mark == 0xda {
			return
		}
		lr.unpacker.order = bigEndian
		length, start := int64(lr.get2())-2, in.tell()
		if mark == 0xc0 || mark == 0xc3 || mark == 0xc9 {
			in.getChar()
			lr.sizes.rawHeight, lr.sizes.rawWidth = int(lr.get2()), int(lr.get2())
		}
		lr.unpacker.order = int16(lr.get2())
		header := int64(int32(lr.get4()))
		if lr.get4() == 0x48454150 && start+header >= 0 && start+header <= in.size() { // HEAP
			lr.parseCiff(start+header, int(length-header), 0)
		}
		if lr.parseTiff(start + 6) {
			lr.applyTiff()
		}
		in.seek(start+length, 0)
	}
}

// parseBroadcom reads the header of the raw data of a Raspberry Pi camera. The position in the file
// is 32 bytes after the start of the data.
func (lr *libRaw) parseBroadcom() {
	in, s := lr.source.input, &lr.sizes
	in.seek(0xb0, 1) // The header starts with a name of 32 bytes.
	data := in.next(37)
	word := func(at int) int { return int(binary.LittleEndian.Uint16(data[at:])) }
	s.width, s.height = word(0), word(2)
	s.rawWidth, s.rawHeight = s.width, s.height
	lr.unpacker.rawStride = uint16(((s.width+word(4))*5+3)>>2+31) &^ 31
	switch data[36] {
	case 0:
		lr.id.filters = 0x94949494
	case 1:
		lr.id.filters = 0x49494949
	case 3:
		lr.id.filters = 0x61616161
	default:
		lr.id.filters = 0x16161616
	}
}

// getTimestamp reads a date such as "2003:03:10 15:04:43".
//
// Parameters:
//   - reversed: true if the bytes are in the opposite sequence.
func (lr *libRaw) getTimestamp(reversed bool) {
	text := make([]byte, 19)
	lr.source.input.read(text)
	if reversed {
		slices.Reverse(text)
	}
	var year, month, day, hour, minute, second int
	n, _ := fmt.Sscanf(cString(text), "%d:%d:%d %d:%d:%d", &year, &month, &day, &hour, &minute, &second)
	if n == 6 {
		lr.setTime(year, month, day, hour, minute, second)
	}
}

// setTime sets the time of the picture, if the date is after 1970.
//
// Parameters:
//   - year, month, day, hour, minute, second: the date in the time zone of the computer.
func (lr *libRaw) setTime(year, month, day, hour, minute, second int) {
	t := time.Date(year, time.Month(month), day, hour, minute, second, 0, time.Local).Unix()
	if t > 0 {
		lr.other.timestamp = t
	}
}

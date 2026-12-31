// Copyright 2019-2025 LibRaw LLC (info@libraw.org)
// Copyright (dcraw.c) 1997-2018 by Dave Coffin
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from identify.cpp in LibRaw 0.22.3.

package libraw

import (
	"slices"
	"strings"
)

// The numbers of the cameras that need special steps.
const (
	canonEOS40D = canonBase + 0x190

	pentaxOptioS101 = 0x12971
	pentaxIstD      = 0x12994
	pentaxOptio33WR = 0x129c6
	pentaxIstDS     = 0x12aa2
	samsungGX1S     = 0x12b62
	samsungGX1L     = 0x12b80
	samsungGX10     = 0x12c20
	samsungGX20     = 0x12cd4
	pentaxK7        = 0x12db8
	pentaxKx        = 0x12dfe
	pentax645D      = 0x12e08
	pentaxKr        = 0x12e6c
	pentaxK5        = 0x12e76
	pentaxK5II      = 0x12f70
	pentaxK5IIs     = 0x12f71
	pentaxK3        = 0x12fc0
	pentaxK1        = 0x13092
	pentaxK3II      = 0x1309c
	pentaxK70       = 0x13222
	pentaxKP        = 0x1322c
	pentaxK1II      = 0x13240
	pentaxK3III     = 0x13254
	pentaxKF        = 0x132b8
	pentaxK3IIIMono = 0x132d6
	sonySLTA99      = 294
	sonyILCE1       = 384
	sonyILCE7M4     = 388
	sonyILCE7RM5    = 390
	sonyILMEFX30    = 391
	sonyILCE9M3     = 392
	sonyZVE1        = 393
	sonyILCE6700    = 394
	sonyILCE7CR     = 396
	sonyILCE7CM2    = 397
	sonyILXLR1      = 398
	sonyZVE10M2     = 399
	sonyILMEFX2     = 406
)

// The numbers of the Olympus cameras that need special steps.
var (
	olympusC740UZ  = olyCode("SX754")
	olympusC770UZ  = olyCode("SX772")
	olympusE300    = olyCode("D4041")
	olympusE330    = olyCode("S0003")
	olympusE500    = olyCode("S0004")
	olympusSP550UZ = olyCode("D4321")
	olympusStylus1 = olyCode("D4572")
	olympusTG4     = olyCode("D4586")
	olympusTG5     = olyCode("D4593")
	olympusTG6     = olyCode("D4603")
	olympusTG7     = olyCode("D4605")
)

// setArea sets the position and the size of the picture on the sensor.
//
// Parameters:
//   - left, top: the margins.
//   - width, height: the size of the picture.
func (s *imageSizes) setArea(left, top, width, height int) {
	s.leftMargin, s.topMargin, s.width, s.height = left, top, width, height
}

// setPentaxSize sets the size and the filters for the cameras of Pentax and Ricoh, and for the
// Samsung cameras that Pentax made.
func (lr *libRaw) setPentaxSize() {
	s, filters := &lr.sizes, &lr.id.filters
	if d := lr.findIfd(lr.unpacker.dataOffset); lr.id.dngVersion != 0 && lr.unpacker.dataOffset != 0 && d != nil &&
		d.phint == photometricLinearRaw {
		return
	}
	pentax := lr.madeBy(cameramakerPentax)
	if pentax || lr.madeBy(cameramakerSamsung) {
		switch {
		case s.height == 2624 && s.width == 3936: // K10D and GX10
			s.height, s.width = 2616, 3896
		case s.height == 3136 && s.width == 4864: // K20D and GX20
			s.height, s.width, *filters = 3124, 4688, 0x16161616
		}
	}
	if !pentax {
		if lr.madeBy(cameramakerRicoh) && s.height == 3014 && s.width == 4096 { // GX200
			s.width = 4014
		}
		return
	}
	switch id := lr.ident.uniqueId; {
	case s.width == 4352 && (id == pentaxKr || id == pentaxKx):
		s.width, *filters = 4309, 0x16161616
	case s.width >= 4960 && (id == pentaxK5 || id == pentaxK5II || id == pentaxK5IIs):
		s.leftMargin, s.width, *filters = 10, 4950, 0x16161616
	case s.width == 6080 && id == pentaxK70:
		s.setArea(60, 32, 6020, 4016)
	case s.width == 4736 && id == pentaxK7:
		s.height, s.width, s.topMargin, *filters = 3122, 4684, 2, 0x16161616
	case s.width == 6080 && (id == pentaxK3II || id == pentaxK3):
		s.leftMargin, s.width = 4, 6040
	case id == pentaxK3III || id == pentaxK3IIIMono:
		if s.width == 6304 {
			s.setArea(26, 34, 6224, 4160)
		}
		if id == pentaxK3IIIMono {
			*filters, lr.id.colors = 0, 1
		}
	case s.width == 6080 && id == pentaxKF:
		s.setArea(56, 28, 6024, 4024)
	case s.width == 6112 && id == pentaxKP:
		s.setArea(54, 28, 6028, s.rawHeight-28)
	case s.width == 7424 && id == pentax645D:
		s.setArea(48, 29, 7328, 5502)
		*filters = 0x61616161
	}
}

// setCanonSize sets the size of the picture from the size of the raw data.
func (lr *libRaw) setCanonSize() {
	s, notes := &lr.sizes, &lr.notes.canon
	if lr.loadRaw == loadNone {
		lr.loadRaw = loadLosslessJpeg
	}
	found := false
	for _, c := range canonSizes {
		if s.rawWidth == c.width && s.rawHeight == c.height {
			s.setArea(c.left, c.top, c.width-c.left-c.right, c.height-c.top-c.bottom)
			s.mask[0][1], s.mask[0][3] = c.mask0Left, -c.mask0End
			s.mask[1][1], s.mask[1][3] = c.mask1Left, -c.mask1End
			if c.filters != 0 {
				lr.id.filters = c.filters * 0x01010101
			}
			found = true
		}
	}
	if lr.ident.uniqueId|0x20000 == 0x2720000 { // PowerShot G11 and S90
		s.leftMargin, s.topMargin = 8, 16
	}
	if found || notes.averageBlackLevel == 0 {
		return
	}
	copy(lr.color.cblack[:], notes.channelBlackLevel[:])
	lr.color.black, lr.color.cblack[4], lr.color.cblack[5] = 0, 0, 0
	s.mask[0][3], s.mask[0][1] = 1, 2 // An area without samples, so that the program does not measure the black level.
	if crop := notes.defaultCropAbsolute; int(notes.sensorWidth) == s.rawWidth && int(notes.sensorHeight) == s.rawHeight {
		left, top := (int(crop.l)+1)&^1, (int(crop.t)+1)&^1
		s.setArea(left, top, int(crop.r)-left, int(crop.b)-top)
	}
}

// distinguishBySize finds the camera if several cameras have files of the same size.
//
// Parameters:
//   - size: the size of a file that has no name of a camera, or 0.
func (lr *libRaw) distinguishBySize(size int64) {
	if lr.other.timestamp != 0 {
		return
	}
	switch size {
	case 4771840:
		if lr.nikonE995() {
			lr.id.model = "E995"
		}
	case 2940928:
		if !lr.nikonE2100() {
			lr.id.model = "E2500"
		}
	case 4775936:
		lr.nikon3700()
	case 5869568:
		if lr.minoltaZ2() {
			lr.id.makerIndex, lr.id.maker, lr.id.model = cameramakerMinolta, "Minolta", "DiMAGE Z2"
		}
	}
}

// setCameraSize sets the size, the levels and the decoder for the cameras whose files do not have
// all the information.
//
// Parameters:
//   - head: the first bytes of the file.
//   - unknownSize: the size of a file that has no name of a camera, or 0.
func (lr *libRaw) setCameraSize(head []byte, unknownSize int64) {
	s := &lr.sizes
	if lr.loadRaw == loadSinar4shot && lr.id.rawCount > 1 {
		lr.id.filters = 0
	}
	switch lr.id.makerIndex {
	case cameramakerPentax:
		lr.setPentaxCamera()
	case cameramakerCanon:
		lr.setCanonCamera()
	case cameramakerNikon:
		lr.setNikonCamera(unknownSize)
	case cameramakerOlympus:
		lr.setOlympusSize()
	case cameramakerRoverShot:
		lr.setRoverShot(unknownSize)
	case cameramakerFujifilm:
		lr.setFujiSize()
	case cameramakerKonica, cameramakerMinolta:
		lr.setMinoltaSize(unknownSize)
	case cameramakerSamsung:
		lr.setSamsungSize()
	case cameramakerHasselblad:
		lr.setHasselbladSize()
	case cameramakerSinar:
		if lr.loadRaw == loadNone {
			lr.loadRaw = loadUnpacked
		}
		if lr.id.rawCount > 1 {
			lr.id.filters = 0
		}
		lr.color.maximum = 0x3fff
	case cameramakerLeaf:
		if lr.loadRaw != loadSinar4shot {
			lr.setLeafSize()
		}
	case cameramakerPanasonic:
		lr.setPanasonicSize()
	case cameramakerSony:
		lr.setSonySize()
	case cameramakerKodak:
		lr.setKodakCamera()
	case cameramakerRollei:
		if lr.loadRaw == loadNone {
			lr.setRolleiSize()
		}
	}
	switch model := lr.id.model; {
	case lr.madeBy(cameramakerSTMicro) && model == "STV680 VGA":
		lr.color.black = 16
	case model == "N95":
		s.topMargin, s.height = 2, s.rawHeight-2
	case model == "640x480":
		lr.gammaCurve(0.45, 4.5, decodeGamma, 255)
	case lr.madeBy(cameramakerContax) && model == "N Digital":
		s.height, s.width, lr.id.filters = 2047, 3072, 0x61616161
		lr.unpacker.dataOffset = 0x1a00
		lr.loadRaw = loadPacked
	case model == "PIXL":
		s.topMargin, s.leftMargin = 4, 32
		s.height -= 4
		s.width -= 32
		lr.gammaCurve(0, 7, decodeGamma, 255)
	case lr.madeBy(cameramakerLogitech) && model == "Fotoman Pixtura":
		s.height, s.width, lr.id.filters = 512, 768, 0x61616161
		lr.unpacker.dataOffset = 3632
		lr.loadRaw = loadKodakRadc
		lr.simpleCoeff(coeffPixtura)
	case lr.madeBy(cameramakerApple) && strings.HasPrefix(model, "QuickTake"):
		lr.setQuickTake(head[5] != 0)
	default:
		for _, c := range machineCameras {
			if model == c.model {
				s.height, s.width, lr.id.filters, lr.color.maximum = c.height, c.width, c.filters, c.maximum
				lr.unpacker.dataOffset, lr.unpacker.order = 0, littleEndian
				lr.loadRaw = loadUnpacked
			}
		}
	}
}

// machineCameras has the cameras for machines that write 16-bit samples without a header.
var machineCameras = []struct {
	model            string
	height, width    int
	filters, maximum uint32
}{
	{"GRAS-50S5C", 2048, 2440, 0x49494949, 0xfffc},
	{"BB-500CL", 2058, 2448, 0x94949494, 0x3fff},
	{"BB-500GE", 2058, 2456, 0x94949494, 0x3fff},
	{"SVS625CL", 2050, 2448, 0x94949494, 0x0fff},
}

// setQuickTake sets the size for the QuickTake cameras of Apple.
//
// Parameters:
//   - is200: true for the QuickTake 200.
func (lr *libRaw) setQuickTake(is200 bool) {
	in, s, u := lr.source.input, &lr.sizes, &lr.unpacker
	if is200 {
		lr.id.model = clipText(lr.id.model, 10) + "200"
		lr.id.normalizedModel = lr.id.model
	}
	in.seek(544, 0)
	s.height, s.width = int(lr.get2()), int(lr.get2())
	lr.get4()
	u.dataOffset = pick[int64](lr.get2() == 30, 738, 736)
	if s.height > s.width {
		s.height, s.width = s.width, s.height
		in.seek(u.dataOffset-6, 0)
		s.flip = pick(lr.get2()&3 != 3, 5, 6)
	}
	lr.id.filters = 0x61616161
}

// setRolleiSize sets the size for the Rollei d530flex.
func (lr *libRaw) setRolleiSize() {
	switch lr.sizes.rawWidth {
	case 1316:
		lr.sizes.setArea(6, 1, 1300, 1030)
	case 2568:
		lr.sizes.setArea(8, 2, 2560, 1960)
	}
	lr.id.filters = 0x16161616
	lr.loadRaw = loadRollei
}

// setRoverShot sets the size for the RoverShot 3320AF.
//
// Parameters:
//   - unknownSize: the size of a file that has no name of a camera, or 0.
func (lr *libRaw) setRoverShot(unknownSize int64) {
	if unknownSize != 6291456 {
		return
	}
	lr.source.input.seek(0x300000, 0)
	lr.unpacker.order = lr.guessByteOrder(0x10000)
	if lr.unpacker.order == bigEndian {
		s := &lr.sizes
		s.setArea(28, 16, s.width-28, s.height-16)
		lr.color.maximum = 0xf5c0
		lr.id.maker, lr.id.makerIndex, lr.id.model = "ISG", cameramakerISG, ""
	}
}

// setPentaxCamera sets the size and the decoder for the Pentax cameras.
func (lr *libRaw) setPentaxCamera() {
	s := &lr.sizes
	switch lr.ident.uniqueId {
	case pentaxK1, pentaxK1II:
		s.topMargin, s.height = 18, s.rawHeight-18
		if s.rawWidth == 7392 {
			s.leftMargin, s.width = 6, 7376
		}
	case pentaxOptioS101:
		lr.color.camMul[0] *= 4
		lr.color.camMul[2] *= 4
	case pentaxOptio33WR:
		s.flip = 1
		lr.id.filters = 0x16161616
	case pentaxIstD:
		lr.loadRaw = loadUnpacked
	case pentaxIstDS:
		s.height -= 2
	}
}

// setCanonCamera sets the size and the filters for the Canon cameras.
func (lr *libRaw) setCanonCamera() {
	s, id := &lr.sizes, &lr.id
	if flip := lr.notes.canon.makernotesFlip; flip != 0 && (lr.ident.tiffFlip == 0 || lr.ident.uniqueId == canonEOS40D) {
		lr.ident.tiffFlip = flip
	}
	if lr.unpacker.tiffBps == 15 { // These files do not have the samples of the sensor.
		switch s.width {
		case 3344:
			s.width = 3272
		case 3872:
			s.width = 3866
		}
		if s.height > s.width {
			s.height, s.width = s.width, s.height
			s.rawHeight, s.rawWidth = s.rawWidth, s.rawHeight
		}
		if s.width == 7200 && s.height == 3888 { // EOS 5DS
			s.rawWidth, s.width, s.rawHeight, s.height = 6480, 6480, 4320, 4320
		}
		id.filters, id.colors, lr.unpacker.tiffSamples = 0, 3, 3
		lr.loadRaw = loadCanonSraw
	}
	model, ok := strings.CutPrefix(id.normalizedModel, "PowerShot ")
	if !ok {
		return
	}
	// packed sets the parameters of the first PowerShot cameras.
	packed := func(filters uint32) {
		id.filters, id.colors = filters, 4
		lr.unpacker.tiffBps, lr.unpacker.loadFlags = 10, 40
		lr.loadRaw = loadPacked
	}
	switch model {
	case "600":
		s.height, s.width, s.rawWidth = 613, 854, 896
		id.colors, id.filters = 4, 0xe1e4e1e4
		lr.loadRaw = loadCanon600
	case "A5", "A5 Zoom":
		s.height, s.width, s.rawWidth = 773, 960, 992
		s.pixelAspect = 256 / 235.0
		packed(0x1e4e1e4e)
	case "A50":
		s.height, s.width, s.rawWidth = 968, 1290, 1320
		packed(0x1b4e4b1e)
	case "Pro70":
		s.height, s.width = 1024, 1552
		packed(0x1e4b4e1b)
	case "Pro90 IS", "G1":
		id.colors, id.filters = 4, 0xb4b4b4b4
	case "A610":
		if lr.canonS2is() {
			id.normalizedModel = "PowerShot S2 IS"
			id.model = clipText(id.model, 10) + "S2 IS"
		}
	case "SX220 HS":
		s.mask[1][3] = -4
		s.topMargin, s.leftMargin = 16, 92
	case "S120":
		s.rawWidth, s.rawHeight = 4192, 3062
		s.setArea(120, 31, 4022, 3016)
		s.mask[0] = [4]int{31, 23, 31 + 3016, 72}
	case "G16":
		s.mask[0] = [4]int{0, 0, 80, 16}
		s.setArea(120, 29, s.rawWidth-120-48, s.rawHeight-29-14)
	case "SX50 HS":
		s.topMargin = 17
	}
}

// nikonSizes has the changes of the size for the Nikon cameras.
var nikonSizes = []struct {
	models    []string
	width     int // the number of columns to remove
	left, top int // the left margin, and the number of rows to remove
}{
	{[]string{"D40X", "D60", "D80", "D3000"}, 4, 0, 3},
	{[]string{"D3", "D3S", "D700"}, 4, 2, 0},
	{[]string{"D3100"}, 28, 6, 0},
	{[]string{"D5000", "D90"}, 42, 0, 0},
	{[]string{"D5100", "D7000", "COOLPIX A"}, 44, 0, 0},
	{[]string{"D3200", "D600", "D610"}, 46, 0, 0},
	{[]string{"D4", "Df"}, 52, 2, 0},
	{[]string{"D500"}, 0, 0, 0},
}

// setNikonCamera sets the size, the filters and the decoder for the Nikon cameras.
//
// Parameters:
//   - unknownSize: the size of a file that has no name of a camera, or 0.
func (lr *libRaw) setNikonCamera(unknownSize int64) {
	s, u, model, filters := &lr.sizes, &lr.unpacker, lr.id.model, &lr.id.filters
	if lr.loadRaw == loadNone {
		lr.loadRaw = loadPacked
	}
	if strings.HasPrefix(model, "E") {
		u.loadFlags |= pick[uint32](u.dataOffset == 0, 6, 2)
	}
	for _, c := range nikonSizes {
		if slices.Contains(c.models, model) {
			s.width -= c.width
			s.height -= c.top
			if c.left != 0 {
				s.leftMargin = c.left
			}
			return
		}
	}
	starts := func(text string) bool { return strings.HasPrefix(model, text) }
	switch {
	case model == "D1":
		mul := &lr.color.camMul
		mul[0], mul[1], mul[2] = 1, 1, 1
	case model == "D1X":
		s.width -= 4
		s.pixelAspect = 0.5
	case starts("D800"):
		s.width -= 46
	case starts("D40"), starts("D50"), starts("D70"):
		s.width--
	case model == "D100":
		if u.loadFlags != 0 { // This is a file with compression.
			s.width += 3
			s.rawWidth = s.width + 3
		}
	case model == "D200":
		s.leftMargin, *filters = 1, 0x94949494
		s.width -= 4
	case starts("D2H"):
		s.leftMargin = 6
		s.width -= 14
	case starts("D2X"):
		s.width -= pick(s.width == 3264, 32, 8) // 3264 columns are a part of the sensor.
	case starts("D300"):
		s.width -= 32
	case s.rawWidth == 4032:
		if name := lr.id.normalizedModel; name == "COOLPIX P7700" || name == "COOLPIX P7800" {
			lr.color.maximum, u.loadFlags = 65504, 0
		} else if model == "COOLPIX P340" {
			u.loadFlags = 0
		}
	case starts("COOLPIX P"):
		u.loadFlags, *filters = 24, 0x94949494
		if starts("COOLPIX P7") && (lr.other.isoSpeed >= 400 || lr.other.isoSpeed == 0) && !strings.Contains(lr.id.software, "V1.2") {
			lr.color.black = 255
		}
	case starts("COOLPIX B700"):
		u.loadFlags = 24
	case starts("1 "):
		s.height -= 2
	case unknownSize == 1581060: // E900
		lr.simpleCoeff(coeffNikon)
		lr.color.preMul[0], lr.color.preMul[1], lr.color.preMul[3] = 1.2085, 1.0943, 1.1103
	case unknownSize == 4771840 && model != "E995": // E880, E885 and E990
		*filters = 0xb4b4b4b4
		lr.simpleCoeff(coeffNikon)
		lr.color.preMul[0], lr.color.preMul[1], lr.color.preMul[2] = 1.196, 1.246, 1.018
	case unknownSize == 4775936 && atoi(tail(model, 1)) < 3700: // E3100, E3200 and E3500
		*filters = 0x49494949
	case unknownSize == 5869568: // E4300
		u.loadFlags = 6
	case model == "E2500":
		s.height -= 2
		u.loadFlags = 6
		lr.id.colors, *filters = 4, 0x4b4b4b4b
	}
}

// setOlympusSize sets the size, the levels and the decoder for the Olympus cameras.
func (lr *libRaw) setOlympusSize() {
	s, u, color, id := &lr.sizes, &lr.unpacker, &lr.color, lr.ident.uniqueId
	switch id {
	case olympusC740UZ:
		even, odd := lr.findGreen(12, 32, 1188864, 3576832), lr.findGreen(12, 32, 2383920, 2387016)
		if abs(int(even)) < abs(int(odd)) {
			even = odd
			u.loadFlags = 24
		}
		if int(even) < 0 {
			lr.id.filters = 0x61616161
		}
		return
	case olympusC770UZ:
		s.height, s.width, lr.id.filters = 1718, 2304, 0x16161616
		lr.loadRaw, u.loadFlags = loadPacked, 30
		return
	}
	s.height += s.height & 1
	if lr.ident.olympusExifCfa != 0 {
		lr.id.filters = lr.ident.olympusExifCfa
	}
	// Some columns at the right side do not have a picture.
	if s.width == 9280 { // E-M5 Mark II
		s.height -= 6
	}
	s.width -= map[int]int{4100: 4, 4080: 24, 10400: 12, 8200: 30, 8180: 10, 9280: 6}[s.width]
	bits := lr.notes.olympus.validBits
	if lr.loadRaw == loadUnpacked {
		u.loadFlags = pick[uint32](bits == 10, 6, 4)
	}
	if u.tiffBps = uint32(bits); bits == 14 {
		color.black *= 4
		for i := range 4 {
			color.cblack[i] *= 4
		}
	}
	switch id {
	case olympusE300, olympusE500:
		s.width -= 20
		if lr.loadRaw == loadUnpacked {
			color.maximum = 0xfc3
			clear(color.cblack[:])
		}
	case olympusStylus1:
		s.width -= 16
		color.maximum = 0xfff
	case olympusE330:
		s.width -= 30
		if lr.loadRaw == loadUnpacked {
			color.maximum = 0xf79
		}
	case olympusSP550UZ:
		lr.source.toffset = 0xa39800
		lr.thumb.tlength = uint32(lr.source.input.size() - 0xa39800)
		lr.thumb.theight, lr.thumb.twidth = 480, 640
	case olympusTG4:
		s.width -= 16
	case olympusTG5, olympusTG6, olympusTG7:
		s.width -= 26
	}
}

// setMinoltaSize sets the size and the decoder for the Konica and the Minolta cameras.
//
// Parameters:
//   - unknownSize: the size of a file that has no name of a camera, or 0.
func (lr *libRaw) setMinoltaSize(unknownSize int64) {
	s, u, notes := &lr.sizes, &lr.unpacker, &lr.notes.sony
	konica := func(width, height int) {
		s.width, s.height = width, height
		lr.loadRaw, lr.color.maximum, u.order = loadUnpacked, 0x3df, bigEndian
	}
	if lr.madeBy(cameramakerKonica) {
		switch lr.id.model {
		case "KD-400Z":
			s.rawWidth = 2336
			konica(2312, 1711)
		case "KD-510Z":
			s.rawWidth = 2624
			u.dataOffset += 14
			lr.id.filters = 0x61616161
			konica(2607, 1956)
		}
		return
	}
	if unknownSize == 5869568 { // DiMAGE Z2
		u.loadFlags = 30
	}
	switch {
	case notes.prdStorageMethod == minoltaUnpacked:
		lr.loadRaw = loadUnpacked
	case notes.prdStorageMethod == minoltaPacked:
		lr.loadRaw = loadPacked
	case lr.loadRaw == loadNone:
		lr.color.maximum = 0xfff
		lr.loadRaw = loadUnpacked
	}
	switch notes.prdBayerPattern {
	case minoltaGBRG:
		lr.id.filters = 0x49494949
	case minoltaRGGB:
		lr.id.filters = 0x94949494
	}
	if notes.prdActiveBps != 0 && notes.prdTotalBps != 0 {
		u.tiffBps = uint32(notes.prdActiveBps)
	}
	if rest, ok := strings.CutPrefix(lr.id.model, "DiMAGE G"); ok { // G400, G500, G530 and G600
		width, height := s.width, s.height
		switch charAt(rest, 0) {
		case '4':
			width, height = 2304, 1716
		case '5':
			width, height, s.rawWidth = 2607, 1956, 2624
		case '6':
			width, height = 2848, 2136
		}
		u.dataOffset += 14
		lr.id.filters = 0x61616161
		konica(width, height)
	}
}

// The values about the raw data in the notes of the Minolta cameras.
const (
	minoltaUnpacked = 0x52
	minoltaPacked   = 0x59
	minoltaRGGB     = 1
	minoltaGBRG     = 4
)

// setSamsungSize sets the size and the filters for the Samsung cameras.
func (lr *libRaw) setSamsungSize() {
	s, u, model, filters := &lr.sizes, &lr.unpacker, lr.id.model, &lr.id.filters
	// trim removes the rows and the columns of a compact camera that do not have a picture.
	trim := func(rows, cols, widest, moreRows, moreCols int) {
		u.order = littleEndian
		s.topMargin = 2
		s.height -= rows
		if s.width -= cols; s.width > widest {
			s.height -= moreRows
			s.width -= moreCols
			s.topMargin = 8
		}
	}
	switch {
	case s.rawWidth == 4704: // NX10, NX11 and NX100
		s.setArea(8, 8, s.width-16, s.height-8)
		u.loadFlags = 32
	case model == "NX3000":
		s.setArea(92, 38, 5456, 3634)
		*filters, lr.id.colors = 0x61616161, 3
	case s.rawHeight == 3714: // NX30, NX300, NX2000 and Galaxy NX
		s.setArea(s.rawWidth-5536, 18, 5536, s.height-18)
		if s.rawWidth != 5600 {
			s.leftMargin, s.topMargin = 0, 0
		}
		*filters, lr.id.colors = 0x61616161, 3
	case s.rawWidth == 5632: // NX20, NX200, NX210 and NX1000
		u.order = littleEndian
		left := 32 + int(u.tiffBps)
		s.setArea(left, 2, 5574-left, 3694)
		if u.tiffBps == 12 {
			u.loadFlags = 80
		}
	case s.rawWidth == 5664: // NX mini
		s.setArea(96, 17, 5544, s.height-17)
		*filters = 0x49494949
	case s.rawWidth == 6496: // NX1 and NX500
		*filters = 0x61616161
		if lr.color.black == 0 && slices.Max(lr.color.cblack[:4]) == 0 {
			lr.color.black = 1 << (u.tiffBps - 7)
		}
	case lr.id.normalizedModel == "EX1":
		trim(20, 6, 3682, 10, 46)
	case lr.id.normalizedModel == "WB2000":
		trim(3, 10, 3718, 28, 56)
	case model == "WB550":
		u.order = littleEndian
	case model == "EX2F":
		s.setArea(24, 15, 4040, 3030)
		u.order = littleEndian
		*filters = 0x49494949
		lr.loadRaw = loadUnpacked
	}
}

// setHasselbladSize sets the size, the levels and the decoder for the Hasselblad cameras.
func (lr *libRaw) setHasselbladSize() {
	s, notes, color, filters := &lr.sizes, &lr.notes.hasselblad, &lr.color, &lr.id.filters
	if lr.loadRaw == loadLosslessJpeg {
		lr.loadRaw = loadHasselblad
	}
	if notes.sensorCode == 4 && strings.HasPrefix(lr.id.model, "V96C") {
		lr.id.model, lr.id.normalizedModel = "V96C", "V96C"
		s.setArea(3, 6, s.width-10, s.height-6)
		*filters = 0x61616161
	} else if notes.uncropped {
		switch notes.sensorCode {
		case 9: // The cameras with 39 million pixels
			s.setArea(7, 4, 7248, 5444)
			*filters = 0x61616161
		case 11, 13: // H4D-40, H5D-40 and H5D-50
			s.setArea(41, 4, s.width-82, s.height-84)
			*filters = 0x61616161
		case 12: // H4D-60
			if color.black > 500 {
				s.setArea(44, 12, 8956, 6708)
				clear(color.cblack[:])
				color.black = 512
			} else {
				s.setArea(40, 8, 8964, 6716)
				lr.unpacker.loadFlags = 256
				color.black += 256
				color.maximum = 0x8101
			}
		case 15:
			switch notes.sensorSubCode {
			case 0: // H5D-50c and CFV-50c
				s.setArea(52, 100, 8272, 6200)
				color.black = 256
			case 2: // X1D
				s.setArea(48, 96, s.width-106, s.height-96)
				color.maximum, lr.unpacker.tiffBps = 0xffff, 16
			}
		case 17: // H6D-100c and A6D-100c
			s.setArea(64, 108, 11608, s.rawHeight-108)
		case 20: // X2D-100c and CFV-100c
			s.setArea(124, 92, 11664, s.rawHeight-92)
		}
	}
	if n := lr.unpacker.tiffSamples; n > 1 {
		lr.id.rawCount = n + 1
		*filters = 0
	}
}

// setLeafSize sets the size, the filters and the decoder for the Leaf digital backs.
func (lr *libRaw) setLeafSize() {
	s, u, filters := &lr.sizes, &lr.unpacker, &lr.id.filters
	rename := func(model string) { lr.id.model, lr.id.normalizedModel = model, model }
	lr.color.maximum = 0x3fff
	lr.source.input.seek(u.dataOffset, 0)
	var jh jhead
	if lr.ljpegStart(&jh, true) && jh.bits == 15 {
		lr.color.maximum = 0x1fff
	}
	if u.tiffSamples > 1 {
		*filters = 0
	}
	if u.tiffSamples > 1 || int(u.tileLength) < s.rawHeight {
		lr.loadRaw = loadLeafHdr
		s.rawWidth = int(uint16(u.tileWidth))
	}
	switch {
	case s.width|s.height == 2048:
		if u.tiffSamples == 1 {
			*filters, lr.id.cdesc = 1, "RBTG"
			rename("CatchLight")
			s.setArea(18, 8, 2016, 2032)
		} else {
			rename("DCB2")
			s.setArea(16, 10, 2022, 2028)
		}
	case s.width+s.height == 3144+2060:
		if lr.id.model == "" {
			rename("Cantare")
		}
		if s.width > s.height {
			s.setArea(32, 6, 3072, 2048)
			*filters = 0x61616161
		} else {
			s.setArea(6, 32, 2048, 3072)
			*filters = 0x16161616
		}
		if lr.color.camMul[0] == 0 || strings.HasPrefix(lr.id.model, "V") {
			*filters = 0
		} else {
			lr.id.rawCount = u.tiffSamples
		}
	case s.width == 2116:
		rename("Valeo 6")
		s.setArea(55, 30, s.width-110, s.height-60)
		*filters = 0x49494949
	case s.width == 3171:
		rename("Valeo 6")
		s.setArea(24, 24, s.width-48, s.height-48)
		*filters = 0x16161616
	}
}

// setPanasonicSize sets the size, the filters and the decoder for the Panasonic cameras.
func (lr *libRaw) setPanasonicSize() {
	s, u := &lr.sizes, &lr.unpacker
	if stride := int64(s.rawWidth * 8 / 7); stride > 0 && (lr.source.input.size()-u.dataOffset)/stride == int64(s.rawHeight) {
		lr.loadRaw = loadPanasonic
	}
	if lr.loadRaw == loadNone {
		lr.loadRaw, u.loadFlags = loadUnpacked, 4
	}
	lr.out.zeroIsBad = true
	s.height = min(s.height+12, s.rawHeight)
	for _, p := range panasonicSizes {
		if s.rawWidth == p.width && s.rawHeight == p.height {
			s.setArea(p.left, p.top, s.width+p.addWidth, s.height+p.addHeight)
		}
	}
	if u.tiffBps == 0 && u.panaBpp >= 12 && u.panaBpp <= 14 {
		u.tiffBps = uint32(u.panaBpp)
	}
	pattern := lr.id.filters
	if pattern == 3 && lr.id.model == "DC-LX100M2" && s.rawHeight == 3568 && s.rawWidth == 4816 {
		pattern = 4
	}
	pattern = (pattern - 1) ^ uint32(s.leftMargin&1) ^ uint32(s.topMargin<<1)
	lr.id.filters = [4]uint32{0x94949494, 0x61616161, 0x49494949, 0x16161616}[pattern&3]
}

// setKodakCamera sets the size, the levels and the decoder for the Kodak cameras.
func (lr *libRaw) setKodakCamera() {
	s, u, id := &lr.sizes, &lr.unpacker, &lr.id
	model := id.model
	starts := func(text string) bool { return strings.HasPrefix(model, text) }
	switch {
	case hasPrefixFold(model, "EasyShare"):
		u.dataOffset = pick[int64](u.dataOffset < 0x15000, 0x15000, 0x17000)
		lr.loadRaw = loadPacked
		return
	case model == "C603" || model == "C330" || model == "12MP":
		u.order = littleEndian
		if id.filters != 0 && u.dataOffset != 0 {
			lr.source.input.seek(pick[int64](u.dataOffset < 4096, 168, 5252), 0)
			lr.readShorts(lr.color.curve[:256])
		} else {
			lr.gammaCurve(0, 3.875, decodeGamma, 255)
		}
		lr.loadRaw = pick(id.filters != 0, loadEightBit, pick(model == "C330", loadKodakC330, loadKodakC603))
		u.loadFlags = pick[uint32](u.tiffBps > 16, 1, 0)
		u.tiffBps = 8
		return
	case starts("NC2000"), starts("EOSDCS"), starts("DCS4"):
		s.width -= 4
		s.leftMargin = 2
	case model == "DCS660M":
		lr.color.black = 214
	case model == "EOS D2000C":
		id.filters = 0x61616161
		if lr.color.black == 0 {
			lr.color.black = uint32(lr.color.curve[200])
		}
	}
	if id.filters == unknownFilters {
		id.filters = 0x61616161
	}
	if tail(model, 4) == "20X" {
		id.cdesc = "MYCY"
	}
	if model == "DC25" {
		u.dataOffset = 15424
	}
	switch {
	case starts("DC2"):
		lr.setKodakDC2()
	case model == "DC40" || model == "DC50":
		s.height, s.width = 512, 768
		if u.dataOffset = 1152; model == "DC50" {
			u.dataOffset, lr.other.isoSpeed = 19712, 84
		} else {
			u.tiffBps = 12
		}
		lr.loadRaw = loadKodakRadc
		lr.color.camMul = [4]float32{1, 1, 1, 1}
	case model == "DC120":
		s.rawHeight, s.height, s.rawWidth, s.width = 976, 976, 848, 848
		lr.other.isoSpeed = 160
		s.pixelAspect = 976 / 0.75 / 848
		lr.loadRaw = pick(u.tiffCompress == 7, loadKodakJpeg, loadKodakDc120)
	case model == "DCS200":
		lr.thumb.theight, lr.thumb.twidth, lr.source.toffset = 128, 192, 6144
		u.thumbMisc, u.thumbFormat = 360, internalThumbnailLayer
		lr.other.isoSpeed, lr.color.black = 140, 17
	}
}

// setKodakDC2 sets the size and the colors for the Kodak DC20, DC25, DC280 and DC290.
func (lr *libRaw) setKodakDC2() {
	s := &lr.sizes
	switch {
	case strings.HasPrefix(lr.id.model, "DC290"):
		lr.other.isoSpeed = 100
	case strings.HasPrefix(lr.id.model, "DC280"):
		lr.other.isoSpeed = 70
	}
	s.rawHeight = 244
	if lr.source.input.size() < 100000 {
		s.rawWidth = 256
		s.setArea(1, 1, 249, 242)
		s.pixelAspect = (4.0 * 242) / (3.0 * 249)
	} else {
		s.rawWidth = 512
		s.setArea(1, 1, 501, 242)
		s.pixelAspect = (493.0 * 242) / (373.0 * 501)
	}
	lr.id.colors, lr.id.filters = 4, 0x8d8d8d8d
	lr.simpleCoeff(coeffKodak)
	mul := &lr.color.preMul
	mul[1], mul[2], mul[3] = 1.179, 1.209, 1.036
	lr.loadRaw = loadEightBit
}

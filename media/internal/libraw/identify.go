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
	"bytes"
	"fmt"
	"strings"
)

// identify finds the camera and the format of the file, and reads the metadata. It stops if the
// file is not a raw file.
func (lr *libRaw) identify() {
	in := lr.source.input
	head := make([]byte, 64)
	if in.size() < int64(len(head)) {
		panic(errCorrupt)
	}
	lr.unpacker.order = int16(lr.get2())
	offset := int64(int32(lr.get4()))
	in.seek(0, 0)
	in.read(head)
	lr.readFormat(head, offset)

	unknownSize := int64(0) // The size of a file that has no name of a camera, or 0.
	if lr.id.maker == "" {
		unknownSize = in.size()
		lr.identifyBySize(unknownSize)
	}
	if lr.id.maker == "" && unknownSize < 25000000 {
		lr.parseSmal(0, unknownSize)
	}
	if lr.id.maker == "" {
		lr.parseJpeg(0)
		lr.identifyRaspberry()
	}
	index := cameramakerUnknown
	if lr.id.maker, lr.id.model, index = simplifyMakeModel(lr.id.maker, lr.id.model); index != cameramakerUnknown {
		lr.id.makerIndex = index
	}
	if lr.id.rawCount == 0 {
		panic(errUnsupported)
	}
	if lr.sizes.height == 0 {
		lr.sizes.height = lr.sizes.rawHeight
	}
	if lr.sizes.width == 0 {
		lr.sizes.width = lr.sizes.rawWidth
	}
	lr.setPentaxSize()
	if lr.id.dngVersion != 0 {
		lr.selectDNGLoader()
		lr.normalizeModel()
		lr.setDNGSize()
		lr.checkFormat()
		lr.useDNGFields()
	} else {
		lr.identifyRaw(head, unknownSize)
	}
	lr.checkFormat()
	lr.setCameraColor()
	lr.setFinalSize()
	lr.setFlip()
}

// readFormat finds the format of the file from its first bytes, and reads its metadata.
//
// Parameters:
//   - head: the first bytes.
//   - offset: the number at the position 2.
func (lr *libRaw) readFormat(head []byte, offset int64) {
	in, u := lr.source.input, &lr.unpacker
	starts := func(text string) bool { return strings.HasPrefix(string(head), text) }
	phaseOne := bytes.Index(head[:32], []byte("MMMM"))
	if phaseOne < 0 {
		phaseOne = bytes.Index(head[:32], []byte("IIII"))
	}
	switch name := cString(head); {
	case phaseOne >= 0:
		lr.parsePhaseOne(int64(phaseOne))
		if phaseOne > 0 && lr.parseTiff(0) {
			lr.applyTiff()
		}
	case u.order == littleEndian || u.order == bigEndian:
		if string(head[6:14]) == "HEAPCCDR" {
			u.dataOffset = offset
			lr.parseCiff(offset, int(in.size()-offset), 0)
			lr.loadRaw = loadCanon
		} else if lr.parseTiff(0) {
			lr.applyTiff()
		}
	case starts("\xff\xd8\xff\xe1") && string(head[6:10]) == "Exif":
		in.seek(4, 0)
		u.dataOffset = 4 + int64(lr.get2())
		in.seek(u.dataOffset, 0)
		if in.getChar() != 0xff {
			lr.parseTiff(12)
		}
		lr.source.toffset = 0
	case string(head[25:32]) == "ARECOYK": // KYOCERA from right to left
		lr.id.maker, lr.id.model = "Contax", "N Digital"
		lr.parseKyocera()
	case name == "PXN":
		lr.id.maker, lr.id.model = "Logitech", "Fotoman Pixtura"
	case name == "qktk":
		lr.id.maker, lr.id.model, lr.loadRaw = "Apple", "QuickTake 100", loadQuicktake100
	case name == "qktn":
		lr.id.maker, lr.id.model, lr.loadRaw = "Apple", "QuickTake 150", loadKodakRadc
	case starts("FUJIFILM"):
		lr.id.model = cString(head[0x1c:0x3c])
		lr.readFujifilm()
	case starts("\x00\x01\x00\x01\x00@"):
		in.seek(6, 0)
		lr.id.maker, lr.id.model = cString(in.next(8)), cString(in.next(8))
		lr.color.model2 = cString(in.next(16))
		u.dataOffset = int64(lr.get2())
		lr.get2()
		lr.sizes.rawWidth, lr.sizes.rawHeight = int(lr.get2()), int(lr.get2())
		lr.loadRaw, lr.id.filters = loadNokia, 0x61616161
	case starts("NOKIARAW"):
		lr.id.maker = "NOKIA"
		lr.readNokia()
	case starts("DSC-Image"):
		lr.parseRollei()
	case starts("PWAD"):
		lr.parseSinarIa()
	case starts("\x00MRM"):
		lr.parseMinolta(0)
	case starts("CI"):
		lr.parseCine()
	case string(head[4:12]) == "ftypcrx ":
		lr.parseCR3()
	case starts("FOVb"), starts("RIFF"), string(head[4:13]) == "ftypqt   ": // Sigma X3F, and movies
		panic(errUnsupported)
	}
}

// readFujifilm reads the parts of a RAF file.
func (lr *libRaw) readFujifilm() {
	in := lr.source.input
	in.seek(84, 0)
	lr.source.toffset, lr.thumb.tlength = int64(int32(lr.get4())), lr.get4()
	lr.parseFuji(int64(int32(lr.get4())))
	if lr.source.toffset > 120 {
		in.seek(120, 0)
		if lr.get4() != 0 { // The sensor has a second picture with a different sensitivity.
			lr.id.rawCount++
		}
	}
	lr.loadRaw = loadUnpacked
	in.seek(100, 0)
	lr.unpacker.dataOffset = int64(int32(lr.get4()))
	lr.parseTiff(lr.unpacker.dataOffset)
	lr.parseTiff(lr.source.toffset + 12)
	lr.parseFujiThumbnail(lr.source.toffset)
	lr.applyTiff()
}

// readNokia reads the header of a raw file of a Nokia telephone.
func (lr *libRaw) readNokia() {
	s, u := &lr.sizes, &lr.unpacker
	u.order = littleEndian
	lr.source.input.seek(300, 0)
	u.dataOffset = int64(int32(lr.get4()))
	size := int(int32(lr.get4()))
	s.width, s.height = int(lr.get2()), int(lr.get2())
	pixels := s.width * s.height
	if s.width < 1 || s.width > 16000 || s.height < 1 || s.height > 16000 || size < pixels || size > 2*pixels {
		panic(errCorrupt)
	}
	u.tiffBps = uint32(size * 8 / pixels)
	switch u.tiffBps {
	case 8:
		lr.loadRaw = loadEightBit
	case 10:
		lr.loadRaw = loadNokia
	}
	s.rawHeight = size / (s.width * int(u.tiffBps) / 8)
	s.topMargin = s.rawHeight - s.height
	s.mask[0][3] = 1
	lr.id.filters = 0x61616161
}

// identifyBySize finds a camera whose files have no description.
//
// Parameters:
//   - size: the size of the file.
func (lr *libRaw) identifyBySize(size int64) {
	for i := range sizedCameras {
		if c := &sizedCameras[i]; c.size == size {
			lr.useSizedCamera(c)
			return
		}
	}
}

// useSizedCamera sets the format of the data for a camera whose files have no description.
//
// Parameters:
//   - camera: the camera.
func (lr *libRaw) useSizedCamera(camera *sizedCamera) {
	s, u, c := &lr.sizes, &lr.unpacker, *camera
	reversed := c.offset == offsetReversed
	if reversed {
		c.offset = 0
	}
	lr.id.maker, lr.id.model = c.maker, c.model
	s.flip = int(c.flags >> 2)
	lr.out.zeroIsBad = c.flags&2 != 0
	u.dataOffset = c.offset
	s.rawWidth, s.rawHeight, s.leftMargin, s.topMargin = c.width, c.height, c.left, c.top
	s.width, s.height = c.width-c.left-c.right, c.height-c.top-c.bottom
	lr.id.filters = 0x1010101 * c.filters
	lr.id.colors = pick(lr.id.filters&(lr.id.filters>>1)&0x5555 != 0, 4, 3)
	u.loadFlags = c.load & 0xff
	if c.load&0x100 != 0 {
		lr.id.colors, lr.id.filters = 1, 0
	}
	data := c.size - c.offset
	u.tiffBps = uint32(data * 8 / (int64(c.width) * int64(c.height)))
	switch u.tiffBps {
	case 6:
		lr.loadRaw = loadMinoltaRd175
	case 8:
		lr.loadRaw = loadEightBit
	case 10, 12:
		switch {
		case u.tiffBps == 10 && data/int64(c.height)*3 >= int64(c.width)*4:
			lr.loadRaw = loadAndroidLoose
		case u.tiffBps == 10 && u.loadFlags&1 != 0:
			lr.loadRaw = loadAndroidTight
		default:
			u.loadFlags |= 128
			lr.loadRaw = loadPacked
		}
	case 16:
		u.order = pick[int16](u.loadFlags&1 != 0, bigEndian, littleEndian)
		u.tiffBps -= u.loadFlags >> 4
		u.loadFlags = u.loadFlags >> 1 & 7
		u.tiffBps -= u.loadFlags
		lr.loadRaw = pick(reversed, loadUnpackedReversed, loadUnpacked)
	}
	lr.color.maximum = 1<<u.tiffBps - 1<<c.black
}

// identifyRaspberry finds the raw data that a Raspberry Pi camera adds after a JPEG file. Other
// JPEG files are not raw files.
func (lr *libRaw) identifyRaspberry() {
	in, model := lr.source.input, lr.id.model
	start, name, black := int64(0), "", uint32(0)
	switch {
	case strings.HasPrefix(model, "RP_imx219"):
		start, name, black = in.size()-0x9cb600, "RPi IMX219", 66
	case strings.HasPrefix(model, "ov5647"):
		start, name, black = in.size()-0x61b800, "RPi OV5647 v.1", 16
	case strings.HasPrefix(model, "RP_OV5647"):
		start, name, black = in.size()-0x61b800, "RPi OV5647 v.2", 16
	default:
		panic(errUnsupported)
	}
	if start < 0 {
		panic(errUnsupported)
	}
	in.seek(start, 0)
	if string(in.next(4)) != "BRCM" {
		panic(errUnsupported)
	}
	in.seek(start+0x20, 0)
	lr.id.maker, lr.id.model = "Broadcom", name
	if lr.sizes.rawHeight > lr.sizes.rawWidth {
		lr.sizes.flip = 5
	}
	lr.unpacker.dataOffset = start + 0x8000
	lr.parseBroadcom()
	lr.color.black, lr.color.maximum = black, 0x3ff
	lr.loadRaw = loadBroadcom
	lr.source.toffset, lr.thumb.tlength = 0, uint32(start-1)
}

// identifyRaw finds the camera and the size of the picture in a file that is not a DNG file.
//
// Parameters:
//   - head: the first bytes of the file.
//   - unknownSize: the size of a file that has no name of a camera, or 0.
func (lr *libRaw) identifyRaw(head []byte, unknownSize int64) {
	in, s := lr.source.input, &lr.sizes
	if lr.madeBy(cameramakerCanon) && unknownSize == 0 && lr.unpacker.tiffBps != 15 {
		lr.setCanonSize()
	}
	lr.distinguishBySize(unknownSize)
	if lr.id.model == "KAI-0340" && lr.findGreen(16, 16, 3840, 5120) < 25 {
		s.height, s.topMargin = 480, 0
		lr.id.filters, lr.id.model = 0, "C603"
	}
	lr.normalizeModel()
	lr.setCameraSize(head, unknownSize)
	lr.checkFormat()
	if s.width+s.leftMargin > 65535 || s.height+s.topMargin > 65535 {
		panic(errUnsupported)
	}
	if lr.id.model == "" {
		lr.id.model = fmt.Sprintf("%dx%d", s.width, s.height)
		lr.id.normalizedModel = lr.id.model
	}
	if lr.id.filters == unknownFilters {
		lr.id.filters = 0x94949494
	}
	if lr.source.toffset != 0 && lr.thumb.theight == 0 {
		in.seek(lr.source.toffset, 0)
		var jh jhead
		if lr.ljpegStart(&jh, true) {
			lr.thumb.twidth, lr.thumb.theight = uint16(jh.wide), uint16(jh.high)
		}
	}
}

// checkFormat stops if the program has no decoder for the data, or if the size of the picture is
// not possible.
func (lr *libRaw) checkFormat() {
	u, s := &lr.unpacker, &lr.sizes
	float := lr.loadRaw == loadDeflateDng || lr.loadRaw == loadUncompressedFpDng
	if lr.loadRaw == loadNone || s.height < 22 || s.width < 22 || !float && u.tiffBps > 16 ||
		u.tiffSamples > 4 || lr.id.colors > 4 || lr.id.colors < 1 {
		panic(errUnsupported)
	}
}

// setCameraColor checks the white balance, and sets the color matrix of the camera.
func (lr *libRaw) setCameraColor() {
	color := &lr.color
	mul := color.camMul[:lr.id.colors]
	smallest, largest := mul[0], mul[0]
	for _, v := range mul {
		smallest, largest = min(smallest, v), max(largest, v)
	}
	if !(smallest > 0.001) || largest/smallest > 100 {
		color.camMul[0], color.camMul[3] = min(color.camMul[0], 0), 0
	}
	if lr.id.dngVersion != 0 && color.cmatrix[0][0] > 0.125 {
		color.rgbCam = color.cmatrix
		lr.out.rawColor = false
	}
	if !lr.color.hasMatrix {
		if lr.out.rawColor {
			color.hasMatrix = lr.adobeCoeff(lr.id.makerIndex, lr.id.normalizedModel, true)
		} else if color.camXyz[0][0] < 0.01 {
			color.hasMatrix = lr.adobeCoeff(lr.id.makerIndex, lr.id.normalizedModel, false)
		}
	}
	if lr.loadRaw == loadKodakRadc && lr.out.rawColor && !color.hasMatrix {
		color.hasMatrix = lr.adobeCoeff(cameramakerApple, "Quicktake", true)
	}
}

// setFinalSize sets the size for the sensors with diagonal rows, the largest value and the
// pattern of the filters. It stops if a value is not possible.
func (lr *libRaw) setFinalSize() {
	s, u, color := &lr.sizes, &lr.unpacker, &lr.color
	dng := lr.id.dngVersion != 0
	if !dng && !lr.notes.fuji.hasDirectory {
		lr.out.fujiWidth = 0
	}
	if lr.out.fujiWidth != 0 {
		diagonal := pick(u.fujiLayout == 0, s.width>>1, s.width)
		lr.out.fujiWidth = uint16(diagonal)
		lr.id.filters = pick[uint32](diagonal&1 != 0, 0x94949494, 0x49494949)
		s.width = s.height>>u.fujiLayout + diagonal
		s.height = s.width - 1
		s.pixelAspect = 1
		// The sensors with diagonal rows have a maximum of 6 million pixels.
		if s.width*s.height > s.rawWidth*s.rawHeight*8 || max(s.width, s.height, s.rawWidth, s.rawHeight) > 8192 {
			panic(errUnsupported)
		}
	} else {
		s.rawHeight, s.rawWidth = max(s.rawHeight, s.height), max(s.rawWidth, s.width)
	}
	if u.tiffBps == 0 {
		u.tiffBps = 12
	}
	if color.maximum == 0 {
		color.maximum = 1<<(u.tiffBps&31) - 1 // With 32-bit samples, the largest sample gives the level.
		if lr.loadRaw == loadSonyArw2 && color.maximum < 0x10000 && color.curve[color.maximum] > 0 {
			color.maximum = uint32(color.curve[color.maximum])
		}
	}
	color.maximum = min(color.maximum, 0xffff)
	lr.checkFormat()
	if lr.id.colors == 2 || s.rawWidth < 22 || s.rawWidth > 64000 || s.rawHeight < 22 || s.rawHeight > 64000 ||
		s.pixelAspect < 0.1 || s.pixelAspect > 10 || s.rawWidth <= s.leftMargin || s.rawHeight <= s.topMargin ||
		dng && u.tiffSamples < 1 {
		panic(errUnsupported)
	}
	if lr.id.cdesc == "" {
		lr.id.cdesc = pick(lr.id.colors == 3, "RGBG", "GMCY")
	}
	if lr.id.filters > 999 && lr.id.colors == 3 {
		lr.id.filters = separateGreen(lr.id.filters)
	}
}

// separateGreen gives the green filters of the second row the color number 3.
//
// Parameters:
//   - filters: the pattern of the filters.
func separateGreen(filters uint32) uint32 {
	return filters | (filters>>2&0x22222222|filters<<2&0x88888888)&(filters<<1)
}

// setFlip sets the orientation of the picture. The value 3 is a rotation of 180 degrees, 5 and 6
// are 90 degrees to the left and to the right.
func (lr *libRaw) setFlip() {
	flip := lr.sizes.flip
	if flip == unknownFlip {
		flip = lr.ident.tiffFlip
	}
	if flip == unknownFlip {
		flip = 0
	}
	if flip > 89 || flip < -89 {
		switch (flip + 3600) % 360 {
		case 270:
			flip = 5
		case 180:
			flip = 3
		case 90:
			flip = 6
		}
	}
	lr.sizes.flip = flip
}

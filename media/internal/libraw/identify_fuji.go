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

import "strings"

// useCrop uses the area of the picture that the file has, if it is correct.
func (s *imageSizes) useCrop() {
	left, top, width, height := int(s.crop.cleft), int(s.crop.ctop), int(s.crop.cwidth), int(s.crop.cheight)
	if width > 0 && width <= s.rawWidth && height > 0 && height <= s.rawHeight {
		s.setArea(left, top, width, height)
	}
}

// setFujiSize sets the size and the filters for the Fujifilm cameras.
func (lr *libRaw) setFujiSize() {
	s, notes := &lr.sizes, &lr.notes.fuji
	generation, model := notes.rafDataGeneration, lr.id.model
	known := generation != 0 && generation != fujiCompact
	if generation == 0 && s.rawWidth == 2944 { // S2Pro
		s.height, s.width, s.flip = 2144, 2880, 6
	} else if lr.loadRaw != loadPacked && !strings.HasPrefix(model, "X-") && lr.id.filters >= 1000 {
		lr.color.maximum = 0x3e00
	}
	switch {
	case notes.cropMode == 0 && known:
		s.width, s.height = int(uint16(notes.rawWidth)), int(uint16(notes.rawHeight))
	case notes.cropMode == 1: // A GFX camera uses the area of a full frame sensor.
		s.width, s.height = s.rawWidth, s.rawHeight
	case notes.cropMode == 4: // The electronic shutter with the high speed
		s.height = s.rawHeight
	}
	s.topMargin, s.leftMargin = max(s.rawHeight-s.height, 0)>>2<<1, max(s.rawWidth-s.width, 0)>>2<<1
	if known {
		lr.setNewFujiSize()
	} else if generation == 0 {
		lr.setOldFujiSize()
	}
	if lr.unpacker.fujiLayout != 0 {
		s.rawWidth *= int(lr.id.rawCount)
	}
	if lr.id.filters == xtransFilters {
		for i := range 36 {
			lr.id.xtrans[i/6][i%6] = lr.id.xtransAbs[(i/6+s.topMargin)%6][(i+s.leftMargin)%6]
		}
	}
}

// setNewFujiSize sets the size for the cameras that have the generation of the sensor in the file.
func (lr *libRaw) setNewFujiSize() {
	s, cropMode := &lr.sizes, lr.notes.fuji.cropMode
	switch s.rawWidth {
	case 2944: // X-S1, X10 and XF1
		lr.id.filters = 0x16161616
	case 4096, 5120, 6048, 6160: // X20, X30, X-Pro1, X-Pro2, X-T2 and others
		s.leftMargin = 0
	case 4992: // X-T1, X-T10, X-E2, X100S and others
		s.leftMargin = 4
	case 7872: // X-H2
		if cropMode == 0 {
			s.setArea(0, 6, 7752, 5178)
		} else {
			s.useCrop()
		}
	case 6336: // X-H2S and X-S20
		switch cropMode {
		case 0:
			s.setArea(0, 6, pick(strings.EqualFold(lr.id.model, "X-S20"), 6252, 6264), 4176)
		case 2, 4:
			s.setArea(630, 0, 5004, 3348)
		default:
			s.useCrop()
		}
	case 6384: // X-T3, X-T4, X100V and others
		s.topMargin = 0
		switch cropMode {
		case 0:
			s.setArea(0, 6, 6246, 4170)
		case 2:
			s.setArea(624, 0, 5004, s.rawHeight)
		case 4:
			s.leftMargin, s.width = 624, 5004
		}
	case 6912, 9216: // GFX 50S and 50R
		s.leftMargin, s.topMargin = 0, 0
	case 8472: // GFX 50S II
		s.leftMargin, s.topMargin, s.width = 0, 0, s.rawWidth-192
	case 9696, 11808: // GFX 100
		s.setArea(0, 2, s.rawWidth-146, s.rawHeight-8)
		if lr.unpacker.tiffBps == 16 {
			lr.color.maximum = 0xffff
		}
	}
}

// setOldFujiSize sets the size for the cameras that do not have the generation of the sensor in
// the file.
func (lr *libRaw) setOldFujiSize() {
	s, model := &lr.sizes, lr.id.model
	switch s.rawWidth {
	case 2304: // S5100
		s.topMargin = 6
		s.height -= 6
	case 3328: // F550EXR, F600EXR, HS20EXR and others
		s.leftMargin, s.width = 34, s.rawWidth-66
		if s.crop.cleft == 8 { // HS50EXR and F900EXR
			s.leftMargin, lr.id.filters = 0, 0x16161616
			s.width += 2
		}
	case 3664: // HS10
		lr.id.filters = 0x16161616
	case 5504: // The digital back for the GX680
		s.setArea(32, 8, s.rawWidth-64, s.rawHeight-16)
		s.flip = 6
		lr.loadRaw, lr.unpacker.loadFlags = loadUnpackedFujiDBP, 0
		lr.id.filters = 0x16161616
	default:
		if !strings.HasPrefix(model, "S6000") && !strings.HasPrefix(model, "S6500") {
			s.useCrop()
		}
	}
}

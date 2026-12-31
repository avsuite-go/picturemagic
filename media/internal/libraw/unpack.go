// Copyright 2019-2025 LibRaw LLC (info@libraw.org)
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from unpack.cpp and raw2image.cpp in LibRaw 0.22.3.

package libraw

import "strings"

// unpack reads the raw samples.
func (lr *libRaw) unpack() {
	s := &lr.sizes
	width, height := s.rawWidth, s.rawHeight
	if lr.out.fujiWidth == 0 {
		width = max(width, s.width+s.leftMargin)
		height = max(height, s.height+s.topMargin)
	}
	if width > 0xffff || height > 0xffff {
		panic(errCorrupt)
	}
	l := lr.loadRaw
	colors := false // The decoder writes pixels with four samples.
	switch {
	case l.has(ownBuffer):
	case l != loadSinar4shot && lr.mosaic():
		lr.checkMemory(int64(width) * int64(height+8) * 2)
		lr.rawData.rawImage = make([]uint16, width*(height+8))
		if s.rawPitch == 0 {
			s.rawPitch = uint32(s.rawWidth * 2)
		}
	default:
		colors = true
		// The decoders use the size of the picture or the size of the sensor.
		width, height = max(s.width, s.rawWidth), max(s.height, s.rawHeight)+8
		lr.checkMemory(int64(width) * int64(height) * 8)
		if l == loadSinar4shot || l.has(directColors) {
			s.rawPitch = uint32(s.rawWidth * 8)
		} else if s.rawPitch == 0 {
			s.rawPitch = uint32(pick(l.has(fullRows), s.rawWidth, s.width) * 8)
		}
		lr.image = make([][4]uint16, width*height)
		lr.rawData.color4Image = lr.image
	}
	lr.source.input.seek(lr.unpacker.dataOffset, 0)
	maximum := lr.color.maximum
	full := l == loadUnpacked && (strings.EqualFold(lr.id.maker, "Nikon") || strings.EqualFold(lr.id.maker, "Hasselblad"))
	if full {
		// These cameras can have samples above the white level.
		lr.color.maximum = 0xffff
	}
	lr.load(l)
	if full {
		lr.color.maximum = maximum
	}
	lr.image = nil
	if colors && l != loadSinar4shot && !l.has(directColors|fullRows) && lr.unpacker.loadFlags&256 == 0 {
		s.rawWidth, s.leftMargin = s.width, 0
		s.rawHeight, s.topMargin = s.height, 0
	}
	if lr.rawData.rawImage != nil {
		lr.cropMaskedPixels()
	}
	lr.color.black += takeSmallest(lr.color.cblack[:4])
}

// findMasks finds the areas of the sensor that get no light.
func (lr *libRaw) findMasks() {
	s, l := &lr.sizes, lr.loadRaw
	mask := &s.mask
	if mask[0][3] > 0 {
		return
	}
	masked := l == loadCanon || l == loadLosslessJpeg || l == loadCRX
	if masked {
		mask[1][1] += 2
		mask[0][1] = mask[1][1]
		mask[0][3] -= 2
	}
	switch {
	case masked, l == loadCanon600, l == loadSony, l == loadKodak262,
		l == loadEightBit && !strings.HasPrefix(lr.id.model, "DC2"),
		l == loadPacked && lr.unpacker.loadFlags&32 != 0:
		mask[0][0], mask[1][0] = s.topMargin, s.topMargin
		mask[0][2], mask[1][2] = s.topMargin+s.height, s.topMargin+s.height
		mask[0][3] += s.leftMargin
		mask[1][1] += s.leftMargin + s.width
		mask[1][3] += s.rawWidth
	case l == loadNokia, l == loadBroadcom:
		mask[0][2], mask[0][3] = s.topMargin, s.width
	}
}

// cropMaskedPixels calculates the black levels from the areas of the sensor that get no light.
func (lr *libRaw) cropMaskedPixels() {
	lr.findMasks()
	var sum, count [4]uint32
	zeros := uint32(0)
	s := &lr.sizes
	for _, mask := range s.mask {
		for row := max(mask[0], 0); row < min(mask[2], s.rawHeight); row++ {
			for col := max(mask[1], 0); col < min(mask[3], s.rawWidth); col++ {
				c, v := lr.fc(row, col), lr.rawData.rawImage[row*int(s.rawPitch/2)+col]
				sum[c] += uint32(v)
				count[c]++
				if v == 0 {
					zeros++
				}
			}
		}
	}
	if lr.loadRaw == loadCanon600 && s.width < s.rawWidth {
		lr.color.black = (sum[0]+sum[1]+sum[2]+sum[3])/max(1, count[0]+count[1]+count[2]+count[3]) - 4
	} else if zeros < count[0] && count[1] != 0 && count[2] != 0 && count[3] != 0 {
		for c := range sum {
			lr.color.cblack[c] = sum[c] / max(1, count[c])
		}
		lr.color.black = 0
		clear(lr.color.cblack[4:7])
	}
}

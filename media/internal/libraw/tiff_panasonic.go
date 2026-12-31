// Copyright 2019-2025 LibRaw LLC (info@libraw.org)
// Copyright (dcraw.c) 1997-2018 by Dave Coffin
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from tiff.cpp in LibRaw 0.22.3.

package libraw

// parsePanasonicTag reads an entry of a Panasonic raw file, which uses the low entry numbers for
// its own information. It gives false if the entry is not one of them.
//
// Parameters:
//   - t: the entry.
func (r *ifdReader) parsePanasonicTag(t tiffTag) bool {
	in, d, u, mul := r.source.input, r.d, &r.unpacker, &r.color.camMul
	switch t.id {
	case 0x0002: // ImageWidth
		d.tWidth = int(int32(r.getint(t.typ)))
	case 0x0003: // ImageHeight
		d.tHeight = int(int32(r.getint(t.typ)))
	case 0x0005: // SensorLeftBorder
		r.sizes.width = int(r.get2())
	case 0x0006: // SensorBottomBorder
		r.sizes.height = int(r.get2())
	case 0x0007: // SensorRightBorder
		r.sizes.width += int(r.get2())
	case 0x0009: // CFAPattern
		if v := r.get2(); v != 0 {
			r.id.filters = uint32(v)
		}
	case 0x000a: // BitsPerSample
		u.panaBpp = min(max(int(r.get2()), 8), 16)
	case 0x000e, 0x000f, 0x0010: // LinearityLimit
		limit := uint32(r.get2())
		switch limit {
		case 16383:
			limit -= 64
		case 4095:
			limit -= 16
		}
		r.color.linearMax[t.id-0x000e] = limit
	case 0x0011, 0x0012: // RedBalance and BlueBalance
		if t.typ == exiftagTypeShort && t.length == 1 {
			mul[(t.id-0x0011)*2] = float32(r.get2()) / 256
		}
	case 0x0017: // ISO
		if t.typ == exiftagTypeShort {
			r.other.isoSpeed = float32(r.get2())
		}
	case 0x001c, 0x001d, 0x001e: // BlackLevel
		r.source.panaBlack[t.id-0x001c] = uint32(r.get2())
	case 0x0024, 0x0025, 0x0026: // The white balance
		mul[t.id-0x0024] = float32(r.get2())
	case 0x0027: // The list of white balances
		r.readPanasonicBalance()
	case 0x002d: // RawFormat
		u.panaEncoding = int(r.get2())
	case 0x002e: // JpgFromRaw
		if t.typ == exiftagTypeUndefined && in.getChar() == 0xff && in.getChar() == 0xd8 {
			r.source.toffset, r.thumb.tlength = in.tell()-2, uint32(t.length)
		}
	case 0x0037: // The ISO speed, if the other entries have the largest 16-bit number.
		if r.other.isoSpeed == 65535 {
			r.other.isoSpeed = float32(r.get4())
		}
	case 0x0111, 0x0118: // The position of the raw data
		if t.id == 0x0118 {
			if t.typ != exiftagTypeLong {
				break
			}
			r.loadRaw, u.loadFlags = loadPanasonic, 0x2008
		}
		r.readPictureOffset(t)
	case 0x0120: // The directory of the camera
		start, order := in.tell(), u.order
		u.order = int16(r.get2())
		in.seek(2, 1)
		in.seek(int64(r.get4())-8, 1)
		r.parseTiffIfd(start)
		u.order = order
	case 0x1203: // FocalLengthIn35mmFormat
		if r.lens.focalLengthIn35mmFormat == 0 {
			r.lens.focalLengthIn35mmFormat = r.get2()
		}
	default:
		return r.parsePana8Tag(t)
	}
	return true
}

// readPanasonicBalance uses the second white balance of the list if the file has no other one.
func (r *ifdReader) readPanasonicBalance() {
	count, mul := int(r.get2()), &r.color.camMul
	if count > 0x100 {
		return
	}
	for i := range count {
		if source := r.get2(); source >= 0x100 {
			r.source.input.seek(6, 1)
			continue
		}
		red, green, blue := float32(r.get2()), float32(r.get2()), float32(r.get2())
		if i == 1 && count > 6 && mul[0] <= 0.001 {
			*mul = [4]float32{red, green, blue, green}
		}
	}
}

// parsePana8Tag reads the entries about the compression of the encoding 8. It gives false if the
// entry is not one of them.
//
// Parameters:
//   - t: the entry.
func (r *ifdReader) parsePana8Tag(t tiffTag) bool {
	p := &r.unpacker.pana8
	if t.id < 0x0039 || t.id > 0x0048 {
		return false
	}
	// The other entries have a list. The length of the list is constant for each entry.
	size := map[int]int{0x39: 26, 0x3a: 26, 0x40: 70, 0x41: 36, 0x44: 50, 0x45: 50, 0x46: 50, 0x47: 26, 0x48: 26}[t.id]
	count := 0
	if size == 0 {
		if t.typ != exiftagTypeShort || t.length != 1 {
			return true
		}
	} else {
		if t.typ != exiftagTypeUndefined || t.length != size {
			return true
		}
		count = int(r.get2())
	}
	switch t.id {
	case 0x39:
		for i := range min(count, len(p.tag39)) {
			p.tag39[i] = r.get4()
		}
	case 0x3a:
		for i := range min(count, len(p.tag3A)) {
			r.get2()
			p.tag3A[i] = r.get2()
		}
	case 0x3b:
		p.tag3B = r.get2()
	case 0x3c, 0x3d, 0x3e, 0x3f:
		p.initial[t.id-0x3c] = r.get2()
	case 0x40:
		for i := range min(count, len(p.tag40a)) {
			p.tag40a[i], p.tag40b[i] = min(r.get2(), 16), min(r.get2(), 0xfff)
		}
	case 0x41:
		for i := range min(count, len(p.tag41)) {
			p.tag41[i] = min(r.get2(), 64)
		}
	case 0x42:
		p.stripeCount = min(r.get2(), 5)
	case 0x44:
		for i := range min(count, len(p.stripeOffsets)) {
			p.stripeOffsets[i] = int64(r.get4())
		}
	case 0x45:
		for i := range min(count, len(p.stripeLeft)) {
			p.stripeLeft[i] = uint16(r.get4())
		}
	case 0x46:
		for i := range min(count, len(p.stripeCompressedSize)) {
			p.stripeCompressedSize[i] = r.get4()
		}
	case 0x47:
		for i := range min(count, len(p.stripeWidth)) {
			p.stripeWidth[i] = r.get2()
		}
	case 0x48:
		for i := range min(count, len(p.stripeHeight)) {
			p.stripeHeight[i] = r.get2()
		}
	}
	return true
}

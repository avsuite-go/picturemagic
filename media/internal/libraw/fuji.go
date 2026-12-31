// Copyright 2019-2025 LibRaw LLC (info@libraw.org)
// Copyright (dcraw.c) 1997-2018 by Dave Coffin
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from fuji.cpp in LibRaw 0.22.3.

package libraw

import (
	"slices"
	"strings"
)

// xmpMarker is the start of a JPEG segment with XMP metadata.
const xmpMarker = "http://ns.adobe.com/xap/1.0/\x00"

// fujiCompact is the generation of the entry level cameras, such as the X-A3 and the X-T100.
const fujiCompact = 4096

// setFujiGeneration finds the generation of the camera, and gives the position of the size of the
// picture in the data.
//
// Parameters:
//   - data: the start of the private data.
func (lr *libRaw) setFujiGeneration(data []byte) int64 {
	generation := &lr.notes.fuji.rafDataGeneration
	first, second := lr.sget2(data), lr.sget2(data[2:])
	switch {
	case first == 0 && string(data[4:8]) == "WRTS":
		*generation = 4
		return 8
	case first == 0:
		*generation = 3
		return 4
	case first > 10000 && second == 0:
		*generation = 2
		return 4
	case first < 10000 && second == 0:
		*generation = 1
	}
	return 0
}

// setFujiBalance sets the white balance. Some old cameras need a correction.
//
// Parameters:
//   - v: four or eight levels. The function uses the average of the two groups of four.
func (lr *libRaw) setFujiBalance(v []uint16) {
	red, blue := 1.0, 1.0
	modelHas := func(name string) bool { return strings.Contains(lr.id.model, name) }
	if slices.ContainsFunc([]string{"S2Pro", "S20Pro", "F700", "S5000", "S7000"}, modelHas) {
		red, blue = 10.0/17/0.652941, 2.0/3/(3.0/4+1.0/300)
	} else if modelHas("DBP") || modelHas("DX-2000") {
		red, blue = 0.7632653061, 0.8591549296
	}
	for c, scale := range [4]float64{red, 1, blue, 1} {
		level := int(v[c^1])
		if len(v) == 8 {
			level = (level + int(v[c^1+4])) / 2
		}
		lr.color.camMul[c] = float32(int(float64(level) * scale))
	}
}

// parseAdobeRAFMakernote reads the private data of a Fujifilm camera in a file from the DNG
// converter.
func (lr *libRaw) parseAdobeRAFMakernote() {
	lr.unpacker.order = bigEndian
	length := int(lr.get4())
	if length < 0x36 || length >= 10240000 {
		return
	}
	buf := newCheckedBuffer(bigEndian, make([]byte, length+1024))
	lr.source.input.read(buf.data[:length])
	lr.id.model = cString(buf.data[0x12:0x32])
	order := int16(buf.sget2(0))
	at := int(buf.sget4(2)) + 6
	count := int(buf.sget4(at + 4))
	if count > maxTags || order != bigEndian && order != littleEndian {
		return
	}
	at += 8
	for range count {
		buf.order = bigEndian
		id, size := buf.sget2(at), int(buf.sget2(at+2))
		at += 4
		buf.order = order
		if id == 0x2ff0 {
			levels := make([]uint16, pick(size == 16, 8, 4))
			for i := range levels {
				levels[i] = buf.sget2(at + 2*i)
			}
			lr.setFujiBalance(levels)
		}
		at += size
	}
}

// parseFujiMakernotes reads an entry of the notes of a Fujifilm camera.
//
// Parameters:
//   - t: the entry.
func (lr *libRaw) parseFujiMakernotes(t tiffTag) {
	lens := &lr.lens.makernotes
	switch t.id {
	case 0x104d:
		lr.notes.fuji.cropMode = lr.get2()
	case 0x1404:
		lens.minFocal = lr.getrealf(t.typ)
	case 0x1405:
		lens.maxFocal = lr.getrealf(t.typ)
	case 0x1406:
		lens.maxAp4MinFocal = lr.getrealf(t.typ)
	case 0x1407:
		lens.maxAp4MaxFocal = lr.getrealf(t.typ)
	}
}

// parseFujiThumbnail reads the XMP metadata from the small JPEG picture of a Fujifilm file.
//
// Parameters:
//   - offset: the position of the JPEG picture.
func (lr *libRaw) parseFujiThumbnail(offset int64) {
	in, order, start := lr.source.input, lr.unpacker.order, lr.source.input.tell()
	in.seek(offset, 0)
	lr.unpacker.order = bigEndian
	if lr.get2() == 0xffd8 {
		for tag := lr.get2(); tag == 0xffe1 || tag == 0xffe2; tag = lr.get2() {
			at := in.tell()
			length := int(lr.get2())
			if length > len(xmpMarker)+2 && string(in.next(len(xmpMarker))) == xmpMarker {
				lr.id.xmpdata = slices.Clone(in.next(length - len(xmpMarker) - 2))
				break
			}
			in.seek(at+int64(length), 0)
		}
	}
	lr.unpacker.order = order
	in.seek(start, 0)
}

// parseFuji reads the directory of a RAF file. This is the raw format of Fujifilm.
//
// Parameters:
//   - offset: the position of the directory.
func (lr *libRaw) parseFuji(offset int64) {
	in, s, crop, u := lr.source.input, &lr.sizes, &lr.sizes.crop, &lr.unpacker
	in.seek(offset, 0)
	count := lr.get4()
	if count > 255 {
		return
	}
	lr.notes.fuji.hasDirectory = true
	hasSize := false
	for range count {
		id, size := lr.get2(), int(lr.get2())
		start := in.tell()
		switch {
		case id == 0x0100:
			s.rawHeight, s.rawWidth = int(lr.get2()), int(lr.get2())
			hasSize = true
		case id == 0x0110 && hasSize:
			crop.ctop, crop.cleft = lr.get2(), lr.get2()
		case id == 0x0111 && hasSize:
			crop.cheight, crop.cwidth = lr.get2(), lr.get2()
		case id == 0x0121:
			s.height, s.width = int(lr.get2()), int(lr.get2())
			if s.width == 4284 {
				s.width += 3
			}
		case id == 0x0130:
			u.fujiLayout = uint32(in.getChar() >> 7)
			lr.out.fujiWidth = uint16(b2i(in.getChar()&8 == 0))
		case id == 0x0131:
			lr.id.filters = xtransFilters
			for c := 35; c >= 0; c-- {
				lr.id.xtransAbs[c/6][c%6] = byte(max(0, min(in.getChar(), 2)))
			}
		case id == 0x2ff0:
			levels := make([]uint16, pick(size == 16, 8, 4))
			lr.readLevels(levels)
			lr.setFujiBalance(levels)
		case id == 0x4000 && (size == 8 || size == 16):
			levels := make([]uint16, size/2)
			lr.readLevels(levels)
			for c := range 4 {
				lr.color.cblack[c] = (uint32(levels[c^1]) + uint32(levels[c^1+len(levels)-4])) / 2
			}
		case id == 0xc000 && size > 20000:
			lr.readFujiSize()
		case id == 0xc000 && size == 4096:
			lr.notes.fuji.rafDataGeneration = fujiCompact
		}
		in.seek(start+int64(size), 0)
	}
	if lr.notes.fuji.rafDataGeneration == 0 {
		s.height <<= u.fujiLayout
		s.width >>= u.fujiLayout
	}
}

// readLevels reads 16-bit levels in the byte order of the file.
//
// Parameters:
//   - levels: the place for the levels.
func (lr *libRaw) readLevels(levels []uint16) {
	for i := range levels {
		levels[i] = lr.get2()
	}
}

// readFujiSize reads the generation of the camera and the size of the picture.
func (lr *libRaw) readFujiSize() {
	in, order, start := lr.source.input, lr.unpacker.order, lr.source.input.tell()
	lr.unpacker.order = littleEndian
	var head [16]byte
	in.read(head[:])
	in.seek(start+lr.setFujiGeneration(head[:]), 0)
	lr.notes.fuji.rawWidth, lr.notes.fuji.rawHeight = int(lr.get4()), int(lr.get4())
	lr.unpacker.order = order
}

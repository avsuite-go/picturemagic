// Copyright 2019-2025 LibRaw LLC (info@libraw.org)
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from nikon.cpp in LibRaw 0.22.3.

package libraw

import (
	"bytes"
	"math"
	"slices"
	"strconv"
	"strings"
)

// xlat has the two tables of the cipher.
var xlat = [2][256]byte{
	{
		0xc1, 0xbf, 0x6d, 0x0d, 0x59, 0xc5, 0x13, 0x9d, 0x83, 0x61, 0x6b, 0x4f, 0xc7, 0x7f, 0x3d, 0x3d,
		0x53, 0x59, 0xe3, 0xc7, 0xe9, 0x2f, 0x95, 0xa7, 0x95, 0x1f, 0xdf, 0x7f, 0x2b, 0x29, 0xc7, 0x0d,
		0xdf, 0x07, 0xef, 0x71, 0x89, 0x3d, 0x13, 0x3d, 0x3b, 0x13, 0xfb, 0x0d, 0x89, 0xc1, 0x65, 0x1f,
		0xb3, 0x0d, 0x6b, 0x29, 0xe3, 0xfb, 0xef, 0xa3, 0x6b, 0x47, 0x7f, 0x95, 0x35, 0xa7, 0x47, 0x4f,
		0xc7, 0xf1, 0x59, 0x95, 0x35, 0x11, 0x29, 0x61, 0xf1, 0x3d, 0xb3, 0x2b, 0x0d, 0x43, 0x89, 0xc1,
		0x9d, 0x9d, 0x89, 0x65, 0xf1, 0xe9, 0xdf, 0xbf, 0x3d, 0x7f, 0x53, 0x97, 0xe5, 0xe9, 0x95, 0x17,
		0x1d, 0x3d, 0x8b, 0xfb, 0xc7, 0xe3, 0x67, 0xa7, 0x07, 0xf1, 0x71, 0xa7, 0x53, 0xb5, 0x29, 0x89,
		0xe5, 0x2b, 0xa7, 0x17, 0x29, 0xe9, 0x4f, 0xc5, 0x65, 0x6d, 0x6b, 0xef, 0x0d, 0x89, 0x49, 0x2f,
		0xb3, 0x43, 0x53, 0x65, 0x1d, 0x49, 0xa3, 0x13, 0x89, 0x59, 0xef, 0x6b, 0xef, 0x65, 0x1d, 0x0b,
		0x59, 0x13, 0xe3, 0x4f, 0x9d, 0xb3, 0x29, 0x43, 0x2b, 0x07, 0x1d, 0x95, 0x59, 0x59, 0x47, 0xfb,
		0xe5, 0xe9, 0x61, 0x47, 0x2f, 0x35, 0x7f, 0x17, 0x7f, 0xef, 0x7f, 0x95, 0x95, 0x71, 0xd3, 0xa3,
		0x0b, 0x71, 0xa3, 0xad, 0x0b, 0x3b, 0xb5, 0xfb, 0xa3, 0xbf, 0x4f, 0x83, 0x1d, 0xad, 0xe9, 0x2f,
		0x71, 0x65, 0xa3, 0xe5, 0x07, 0x35, 0x3d, 0x0d, 0xb5, 0xe9, 0xe5, 0x47, 0x3b, 0x9d, 0xef, 0x35,
		0xa3, 0xbf, 0xb3, 0xdf, 0x53, 0xd3, 0x97, 0x53, 0x49, 0x71, 0x07, 0x35, 0x61, 0x71, 0x2f, 0x43,
		0x2f, 0x11, 0xdf, 0x17, 0x97, 0xfb, 0x95, 0x3b, 0x7f, 0x6b, 0xd3, 0x25, 0xbf, 0xad, 0xc7, 0xc5,
		0xc5, 0xb5, 0x8b, 0xef, 0x2f, 0xd3, 0x07, 0x6b, 0x25, 0x49, 0x95, 0x25, 0x49, 0x6d, 0x71, 0xc7,
	}, {
		0xa7, 0xbc, 0xc9, 0xad, 0x91, 0xdf, 0x85, 0xe5, 0xd4, 0x78, 0xd5, 0x17, 0x46, 0x7c, 0x29, 0x4c,
		0x4d, 0x03, 0xe9, 0x25, 0x68, 0x11, 0x86, 0xb3, 0xbd, 0xf7, 0x6f, 0x61, 0x22, 0xa2, 0x26, 0x34,
		0x2a, 0xbe, 0x1e, 0x46, 0x14, 0x68, 0x9d, 0x44, 0x18, 0xc2, 0x40, 0xf4, 0x7e, 0x5f, 0x1b, 0xad,
		0x0b, 0x94, 0xb6, 0x67, 0xb4, 0x0b, 0xe1, 0xea, 0x95, 0x9c, 0x66, 0xdc, 0xe7, 0x5d, 0x6c, 0x05,
		0xda, 0xd5, 0xdf, 0x7a, 0xef, 0xf6, 0xdb, 0x1f, 0x82, 0x4c, 0xc0, 0x68, 0x47, 0xa1, 0xbd, 0xee,
		0x39, 0x50, 0x56, 0x4a, 0xdd, 0xdf, 0xa5, 0xf8, 0xc6, 0xda, 0xca, 0x90, 0xca, 0x01, 0x42, 0x9d,
		0x8b, 0x0c, 0x73, 0x43, 0x75, 0x05, 0x94, 0xde, 0x24, 0xb3, 0x80, 0x34, 0xe5, 0x2c, 0xdc, 0x9b,
		0x3f, 0xca, 0x33, 0x45, 0xd0, 0xdb, 0x5f, 0xf5, 0x52, 0xc3, 0x21, 0xda, 0xe2, 0x22, 0x72, 0x6b,
		0x3e, 0xd0, 0x5b, 0xa8, 0x87, 0x8c, 0x06, 0x5d, 0x0f, 0xdd, 0x09, 0x19, 0x93, 0xd0, 0xb9, 0xfc,
		0x8b, 0x0f, 0x84, 0x60, 0x33, 0x1c, 0x9b, 0x45, 0xf1, 0xf0, 0xa3, 0x94, 0x3a, 0x12, 0x77, 0x33,
		0x4d, 0x44, 0x78, 0x28, 0x3c, 0x9e, 0xfd, 0x65, 0x57, 0x16, 0x94, 0x6b, 0xfb, 0x59, 0xd0, 0xc8,
		0x22, 0x36, 0xdb, 0xd2, 0x63, 0x98, 0x43, 0xa1, 0x04, 0x87, 0x86, 0xf7, 0xa6, 0x26, 0xbb, 0xd6,
		0x59, 0x4d, 0xbf, 0x6a, 0x2e, 0xaa, 0x2b, 0xef, 0xe6, 0x78, 0xb6, 0x4e, 0xe0, 0x2f, 0xdc, 0x7c,
		0xbe, 0x57, 0x19, 0x32, 0x7e, 0x2a, 0xd0, 0xb8, 0xba, 0x29, 0x00, 0x3c, 0x52, 0x7d, 0xa8, 0x49,
		0x3b, 0x2d, 0xeb, 0x25, 0x49, 0xfa, 0xa3, 0xaa, 0x39, 0xa7, 0xc5, 0xa7, 0x50, 0x11, 0x36, 0xfb,
		0xc6, 0x67, 0x4a, 0xf5, 0xa5, 0x12, 0x65, 0x7e, 0xb0, 0xdf, 0xaf, 0x4e, 0xb3, 0x61, 0x7f, 0x2f,
	},
}

// nikonCipher encrypts and decrypts the data of a Nikon camera.
type nikonCipher struct {
	step, sum byte
}

// newNikonCipher makes the cipher of a file.
//
// Parameters:
//   - serial: the serial number of the camera, or its replacement.
//   - key: the key, which depends on the number of pictures that the camera took.
func newNikonCipher(serial, key byte) nikonCipher {
	return nikonCipher{step: xlat[0][serial], sum: xlat[1][key]}
}

// apply decrypts data.
//
// Parameters:
//   - data: the data.
func (n nikonCipher) apply(data []byte) {
	factor := byte(0x60)
	for i := range data {
		n.sum += n.step * factor
		data[i] ^= n.sum
		factor++
	}
}

// nikonNotes has the data of the notes that need the key of the file. The key comes later.
type nikonNotes struct {
	serial      byte // the serial number of the camera, or its replacement
	replaced    bool // The serial number is not a number. Thus, the cipher uses a replacement.
	balance     [324]byte
	balanceOK   bool
	balanceKind int
	lens        []byte
	lensKind    int
	lensType    byte
}

// nikonLensSizes has the size of the data of the lens for each version of the data.
var nikonLensSizes = map[int]int{
	100: 9, 101: 15, 201: 15, 202: 15, 203: 15, 204: 16, 400: 459, 401: 590, 402: 509, 403: 879, 800: 58, 801: 58, 802: 108,
}

// nikonCamMulOrder has the first pixel of the four levels for each version from 200. The number
// is the position of the levels, and its lowest bit exchanges the colors.
const nikonCamMulOrder = "66666>666;6A;:;555"

// steps24 gives a length or an aperture that is stored as 24 steps for each factor of 2.
//
// Parameters:
//   - v: the number of steps.
func steps24(v byte) float32 { return pow64(2, float32(v)/24) }

// setNikonLens reads the data of the lens.
//
// Parameters:
//   - kind: the type of the lens.
//   - data: the data.
func (lr *libRaw) setNikonLens(kind byte, data []byte) {
	lens := &lr.lens.makernotes
	letter := ""
	switch {
	case kind&0x40 != 0:
		letter = "E"
	case kind&4 != 0:
		letter = "G"
	case kind&2 != 0:
		letter = "D"
	}
	if letter != "" {
		lens.features = letter + pick(kind&8 != 0, " VR", "")
	}
	at := 0
	switch len(data) {
	case 9:
		at = 2
	case 15:
		at = 7
	case 16:
		at = 8
	case 58, 108:
		if bytes.Count(data[:17], data[:1]) == 17 {
			return // This is a lens for the Z mount.
		}
		at = 9
	default:
		return
	}
	lens.lensFStops = float32(data[at+1]) / 12
	if abs32(lens.minFocal) >= 1.1 {
		return
	}
	for i, field := range []*float32{&lens.minFocal, &lens.maxFocal, &lens.maxAp4MinFocal, &lens.maxAp4MaxFocal} {
		if v := data[at+2+i]; kind&0xdf != 1 || v != 0 {
			*field = pick[float32](i < 2, 5, 1) * steps24(v)
		}
	}
}

// parseNikonMakernote reads the notes of a Nikon camera.
//
// Parameters:
//   - base: the position that the offsets count from.
//   - parent: the number of the entry that has the notes.
func (lr *libRaw) parseNikonMakernote(base int64, parent int) {
	in, order := lr.source.input, lr.unpacker.order
	var head [10]byte
	in.read(head[:])
	if cString(head[:]) == "Nikon" {
		if head[6] != 2 {
			return
		}
		base = in.tell()
		lr.unpacker.order = int16(lr.get2())
		if lr.get2() != 42 {
			lr.unpacker.order = order
			return
		}
		in.seek(int64(lr.get4())-8, 1)
	} else {
		in.seek(-10, 1)
	}
	var notes nikonNotes
	for t := range lr.tags(base, parent) {
		lr.parseNikonTag(base, t, &notes)
	}
	lr.unpacker.order = order
}

// parseNikonTag reads an entry of the notes of a Nikon camera.
//
// Parameters:
//   - base: the position that the offsets count from.
//   - t: the entry.
//   - notes: the data that the function keeps between the entries.
func (lr *libRaw) parseNikonTag(base int64, t tiffTag, notes *nikonNotes) {
	in, mul, lens := lr.source.input, &lr.color.camMul, &lr.lens.makernotes
	switch t.id {
	case 0x0002:
		if lr.other.isoSpeed == 0 {
			lr.get2()
			lr.other.isoSpeed = float32(lr.get2())
		}
	case 0x000c:
		if t.length == 4 && t.typ == exiftagTypeRational {
			for _, c := range [4]int{0, 2, 1, 3} {
				mul[c] = lr.getrealf(t.typ)
			}
		}
	case 0x0011:
		if lr.id.rawCount != 0 {
			in.seek(int64(lr.get4())+base, 0)
			lr.parseTiffIfd(base)
		}
	case 0x0014:
		if t.typ == exiftagTypeUndefined {
			lr.parseNikonCoolpix(t.length)
		}
	case 0x001d:
		lr.readNikonSerial(t.length, notes)
	case 0x0025:
		if v := lr.other.isoSpeed; v == 0 || v == 65535 {
			lr.other.isoSpeed = 100 * pow64(2, float32(byte(in.getChar()))/12-5)
		}
	case 0x003d:
		lr.readBlackLevels()
		lowest := slices.Min(lr.color.cblack[:4])
		for c := range 4 {
			lr.color.cblack[c] -= lowest
		}
		lr.color.black += lowest
	case 0x0083:
		notes.lensType = byte(in.getChar())
	case 0x0084:
		lens.minFocal, lens.maxFocal = lr.getrealf(t.typ), lr.getrealf(t.typ)
		lens.maxAp4MinFocal, lens.maxAp4MaxFocal = lr.getrealf(t.typ), lr.getrealf(t.typ)
	case 0x008b:
		a, b, c := in.getChar()&255, in.getChar()&255, in.getChar()&255
		if c != 0 {
			lens.lensFStops = float32(byte(a*b*(12/c))) / 12
		}
	case 0x008c, 0x0096:
		lr.unpacker.metaOffset = in.tell()
	case 0x0097:
		lr.readNikonBalance(notes)
	case 0x0098:
		notes.lensKind = lr.readVersion()
		notes.lens = make([]byte, nikonLensSizes[notes.lensKind])
		in.read(notes.lens)
	case 0x00a0:
		lr.id.bodySerial = lr.text(t, 64)
	case 0x00a7:
		lr.useNikonKey(notes)
	case 0x00b0:
		lr.get4()
		lr.notes.nikon.exposureMode = int(int32(lr.get4()))
	case 0x0100:
		if t.typ == exiftagTypeUndefined {
			lr.source.toffset, lr.thumb.tlength = in.tell(), uint32(t.length)
		}
	case 0x0e01:
		lr.readNikonEdits(t.length)
	}
}

// readVersion reads a version with four decimal digits.
func (lr *libRaw) readVersion() int {
	v := 0
	for range 4 {
		v = v*10 + lr.source.input.getChar() - '0'
	}
	return v
}

// readNikonSerial reads the serial number of the camera.
//
// Parameters:
//   - length: the size of the text.
//   - notes: the place for the serial number.
func (lr *libRaw) readNikonSerial(length int, notes *nikonNotes) {
	serial := uint32(0)
	for range length {
		c := lr.source.input.getChar()
		if c <= 0 {
			break
		}
		if !notes.replaced && !isDigit(c) {
			model := lr.id.model
			isD50 := strings.HasSuffix(model, "D50") && (len(model) == 3 || !isAlnum(model[len(model)-4]))
			notes.serial, notes.replaced = pick[byte](isD50, 34, 96), true
			break
		}
		serial = serial*10 + uint32(pick(isDigit(c), c-'0', c%10))
	}
	if !notes.replaced {
		notes.serial = byte(serial)
	}
	if length > 0 && lr.id.bodySerial == "" {
		lr.id.bodySerial = strconv.FormatUint(uint64(serial), 10)
	}
}

// readNikonBalance reads the white balance. From version 200, the data has a cipher.
//
// Parameters:
//   - notes: the place for the data with a cipher.
func (lr *libRaw) readNikonBalance(notes *nikonNotes) {
	in, mul := lr.source.input, &lr.color.camMul
	// read reads the four levels.
	read := func(skip int64, place func(c int) int) {
		in.seek(skip, 1)
		for c := range 4 {
			mul[place(c)] = float32(lr.get2())
		}
	}
	notes.balanceKind = lr.readVersion()
	switch kind := notes.balanceKind; {
	case kind == 100: // D100
		read(68, func(c int) int { return c>>1 | c&1<<1 })
	case kind == 102: // D2H
		read(6, func(c int) int { return c ^ c>>1 })
	case kind == 103: // D70
		read(16, func(c int) int { return c })
	case kind >= 200:
		if kind != 205 {
			in.seek(280, 1)
		}
		notes.balanceOK = in.read(notes.balance[:]) == len(notes.balance)
	}
}

// useNikonKey reads the key of the file, and decrypts the white balance and the data of the lens.
//
// Parameters:
//   - notes: the data.
func (lr *libRaw) useNikonKey(notes *nikonNotes) {
	in := lr.source.input
	key := byte(0)
	for _, v := range in.next(4) {
		key ^= v
	}
	cipher := newNikonCipher(notes.serial, key)
	if kind := notes.balanceKind - 200; kind >= 0 && kind < len(nikonCamMulOrder) && notes.balanceOK {
		cipher.apply(notes.balance[:])
		at := int(nikonCamMulOrder[kind]) - '0'
		for c := range 4 {
			lr.color.camMul[c^c>>1^at&1] = float32(lr.sget2(notes.balance[at&^1+c*2:]))
		}
	}
	if len(notes.lens) != 0 {
		if notes.lensKind > 200 {
			cipher.apply(notes.lens)
		}
		lr.setNikonLens(notes.lensType, notes.lens)
		notes.lens = nil
	}
}

// parseNikonCoolpix reads the white balance of a Coolpix camera.
//
// Parameters:
//   - length: the size of the data.
func (lr *libRaw) parseNikonCoolpix(length int) {
	in, mul := lr.source.input, &lr.color.camMul
	// read reads four levels with 32 bits.
	read := func() {
		mul[0] = float32(lr.get4() << 1)
		mul[1], mul[3] = float32(lr.get4()), float32(lr.get4())
		mul[2] = float32(lr.get4() << 1)
	}
	switch length {
	case 2560: // E5400, E8400, E8700 and E8800
		in.seek(1248, 1)
		lr.unpacker.order = bigEndian
		*mul = [4]float32{float32(lr.get2()) / 256, 1, float32(lr.get2()) / 256, 1}
		return
	case 1280: // E5000 and E5700
		*mul = [4]float32{1, 1, 1, 1}
		return
	}
	var head [10]byte
	in.read(head[:])
	head[9] = 0
	switch text := cString(head[:]); {
	case text == "NRW 0100": // P6000
		in.seek(5086, 1)
		read()
	case strings.HasPrefix(text, "NRW "): // P7000, P7100, B700 and P1000
		in.seek(22, 1)
		lr.color.black = uint32(lr.get2())
		if mul[0] < 0.1 {
			in.seek(22, 1)
			read()
		}
	}
}

// readNikonEdits reads the changes that the user made with the camera or with a Nikon program.
//
// Parameters:
//   - length: the size of the data.
func (lr *libRaw) readNikonEdits(length int) {
	in, mul := lr.source.input, &lr.color.camMul
	lr.unpacker.order = littleEndian
	in.seek(22, 1)
	active := false
	for count, at := 0, 22; at+22 < length; count++ {
		if count > 1024 {
			panic(errCorrupt)
		}
		id := lr.get4()
		in.seek(14, 1)
		size := int(lr.get4()) - 4
		next := in.tell() + int64(size)
		switch id {
		case 0x76a43204:
			active = in.getChar() != 0
			next = in.tell()
		case 0xbf3c6c20:
			// The number 1 can also have the incorrect byte sequence.
			red := lr.getreal(exiftagTypeDouble)
			if active && red != 1 && math.Float64bits(red) != 0xf03f {
				*mul = [4]float32{float32(red), 1, lr.getrealf(exiftagTypeDouble), 1}
			}
		case 0x76a43207:
			lr.sizes.flip = int(lr.get2())
			next = in.tell()
		}
		in.seek(next, 0)
		at += 22 + size
	}
}

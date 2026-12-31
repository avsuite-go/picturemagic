// Copyright 2019-2025 LibRaw LLC (info@libraw.org)
// Copyright (dcraw.c) 1997-2018 by Dave Coffin
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from makernotes.cpp in LibRaw 0.22.3.

package libraw

import (
	"slices"
	"strings"
)

// noteWriter tells which program wrote the notes of the camera maker.
type noteWriter int

const (
	noteInRaw       noteWriter = iota // The camera wrote them in its own raw format.
	noteInCameraDNG                   // The camera wrote them in a DNG file.
	noteInAdobeDNG                    // An Adobe program copied them to a DNG file.
)

// olympusParts has the numbers of the Olympus entries that have a directory.
var olympusParts = []int{0x2010, 0x2020, 0x2030, 0x2031, 0x2040, 0x2050, 0x3000}

// parseSigmaMakernote reads the notes of a Sigma camera.
//
// Parameters:
//   - base: the position that the offsets count from.
//   - parent: the number of the entry that has the notes.
func (lr *libRaw) parseSigmaMakernote(base int64, parent int) {
	lens := &lr.lens.makernotes
	for t := range lr.tags(base, parent) {
		switch t.id {
		case 0x002a:
			lens.minFocal, lens.maxFocal = lr.getrealf(t.typ), lr.getrealf(t.typ)
		case 0x002b:
			lens.maxAp4MinFocal, lens.maxAp4MaxFocal = lr.getrealf(t.typ), lr.getrealf(t.typ)
		}
	}
}

// parseMakernote reads the notes of the camera maker. The notes are a TIFF directory, which can
// have a different header for each maker.
//
// Parameters:
//   - base: the position that the offsets count from.
//   - parent: the number of the entry that has the notes, if they are a part of other notes.
//   - writer: the program that wrote the notes.
func (lr *libRaw) parseMakernote(base int64, parent int, writer noteWriter) {
	if lr.ident.metadataBlocks++; lr.ident.metadataBlocks > 1025 {
		panic(errCorrupt)
	}
	defer func(order int16) { lr.unpacker.order = order }(lr.unpacker.order)
	in, maker := lr.source.input, lr.id.maker
	switch {
	case strings.HasPrefix(maker, "NIKON"):
		lr.parseNikonMakernote(base, parent)
		return
	case hasPrefixFold(maker, "LEICA"):
		lr.parseLeicaMakernote(base, parent)
		return
	case strings.HasPrefix(maker, "Nokia") && writer == noteInRaw:
		return
	}
	if writer == noteInRaw {
		var before [12]byte
		in.seek(-12, 1)
		in.read(before[:])
		if text := string(before[:]); strings.HasPrefix(text, "SONY") || strings.HasPrefix(text, "VHAB") {
			lr.unpacker.isSony = true // VHAB is the mark of Hasselblad cameras that Sony made.
		}
	}
	var head [10]byte
	in.read(head[:])
	head[9] = 0
	switch text := cString(head[:]); {
	case text == "EPSON":
		lr.parseEpsonMakernote(base, parent, writer)
		return
	case text == "SIGMA":
		lr.parseSigmaMakernote(base, parent)
		return
	case writer != noteInRaw:
		base = lr.startNotesInDNG(text, base, writer)
	case strings.HasPrefix(text, "KDK"), strings.HasPrefix(text, "VER"), strings.HasPrefix(text, "IIII"), strings.HasPrefix(text, "MMMM"):
		return // These notes are not a TIFF directory.
	case strings.HasPrefix(text, "KC"), strings.HasPrefix(text, "MLY"):
		lr.findKonicaBalance()
		return
	default:
		base = lr.startNotes(text, head, base)
	}
	lr.setNoteMaker(writer)
	var canon canonNotes
	for t := range lr.tags(base, parent) {
		if writer == noteInRaw {
			lr.parseRawNote(base, t, &canon)
		} else {
			lr.parseNote(base, t, writer, &canon)
		}
	}
}

// startNotes moves to the directory of the notes of a raw file, and sets their byte order. It
// gives the position that the offsets count from.
//
// Parameters:
//   - text: the start of the notes as text.
//   - head: the start of the notes.
//   - base: the usual position that the offsets count from.
func (lr *libRaw) startNotes(text string, head [10]byte, base int64) int64 {
	in, start := lr.source.input, lr.source.input.tell()-10
	switch {
	case text == "OLYMPUS", strings.HasPrefix(text, "OM SYS"), text == "PENTAX ":
		in.seek(-2, 1)
		if head[1] == 'M' {
			lr.get4()
		}
		lr.unpacker.order = int16(lr.get2())
		if head[0] == 'O' {
			lr.get2()
		}
		return start
	case strings.HasPrefix(text, "SONY"), text == "Panasonic":
		lr.unpacker.isSony = lr.unpacker.isSony || head[0] == 'S'
		lr.unpacker.order = littleEndian
		in.seek(2, 1)
	case strings.HasPrefix(text, "FUJIFILM"):
		lr.unpacker.order = littleEndian
		in.seek(2, 1)
		return start
	case text == "OLYMP", strings.HasPrefix(text, "LEICA"), text == "Ricoh":
		in.seek(-2, 1)
	case text == "AOC", text == "QVC": // Pentax and Casio
		in.seek(-4, 1)
	case strings.HasPrefix(text, "CMT3"):
		lr.unpacker.order = int16(lr.sget2(head[4:]))
		in.seek(2, 1)
	case lr.unpacker.inPictureNotes:
		lr.unpacker.order = int16(lr.sget2(head[:]))
		in.seek(-2, 1)
	default:
		in.seek(-10, 1)
		if strings.HasPrefix(lr.id.maker, "SAMSUNG") {
			return start
		}
	}
	return base
}

// startNotesInDNG does the same as [libRaw.startNotes] for a DNG file.
//
// Parameters:
//   - text: the start of the notes as text.
//   - base: the usual position that the offsets count from.
//   - writer: the program that wrote the notes.
func (lr *libRaw) startNotesInDNG(text string, base int64, writer noteWriter) int64 {
	in, start := lr.source.input, lr.source.input.tell()-10
	isSamsung := strings.HasPrefix(lr.id.maker, "SAMSUNG")
	inCamera := writer == noteInCameraDNG
	switch {
	case text == "OLYMPUS", text == "PENTAX ", strings.HasPrefix(text, "OM SYS"), isSamsung && inCamera:
		in.seek(-2, 1)
		lr.unpacker.order = int16(lr.get2())
		if strings.HasPrefix(text, "O") {
			lr.get2()
		} else if strings.HasPrefix(text, "P") {
			lr.unpacker.isPentaxRicohMakernotes = true
		}
		return start
	case lr.unpacker.isPentaxRicohMakernotes && inCamera:
		in.seek(-4, 1)
		lr.unpacker.order = int16(lr.get2())
		return start
	case strings.HasPrefix(text, "SONY"), text == "Panasonic":
		lr.unpacker.order = littleEndian
		in.seek(2, 1)
	case strings.HasPrefix(text, "FUJIFILM"):
		lr.unpacker.order = littleEndian
		in.seek(2, 1)
		return start
	case text == "OLYMP", text == "Ricoh":
		in.seek(-2, 1)
	case text == "AOC", text == "QVC":
		in.seek(-4, 1)
	default:
		in.seek(-10, 1)
		if isSamsung && writer == noteInAdobeDNG {
			return start
		}
	}
	return base
}

// setNoteMaker finds if the notes have the format of Olympus or of Sony. Both made cameras for
// other companies.
//
// Parameters:
//   - writer: the program that wrote the notes.
func (lr *libRaw) setNoteMaker(writer noteWriter) {
	maker, model, u := lr.id.maker, lr.id.model, &lr.unpacker
	// modelIs tells if the model starts with one of the names.
	modelIs := func(names ...string) bool {
		for _, name := range names {
			if hasPrefixFold(model, name) {
				return true
			}
		}
		return false
	}
	if !u.isOlympus && (hasPrefixFold(maker, "Olympus") || strings.HasPrefix(maker, "OM Digi") || hasPrefixFold(maker, "CLAUSS") && modelIs("piX 5oo")) {
		u.isOlympus = true
		// The offsets of these cameras are not correct in a DNG file.
		u.hasBadOffsets = writer != noteInRaw && modelIs("E-300", "E-330", "E-400", "E-500", "E-1")
	}
	u.isSony = u.isSony || hasPrefixFold(maker, "SONY") || hasPrefixFold(maker, "Konica") || hasPrefixFold(maker, "Minolta") ||
		hasPrefixFold(maker, "Hasselblad") && modelIs("Stellar", "Lunar", "Lusso", "HV")
}

// findKonicaBalance finds the white balance of old Konica and Minolta cameras. The levels are
// in the numbers around two numbers with the value 256.
func (lr *libRaw) findKonicaBalance() {
	in := lr.source.input
	lr.unpacker.order = bigEndian
	var wb [4]uint16
	isLevel := func(v uint16) bool { return v > 256 && v < 640 }
	for at := in.tell(); at < lr.unpacker.dataOffset && at < 16384 && in.eof() == 0; at = in.tell() {
		wb = [4]uint16{wb[2], wb[3], wb[1], lr.get2()}
		if wb[1] == 256 && wb[3] == 256 && isLevel(wb[0]) && isLevel(wb[2]) {
			for c, v := range wb {
				lr.color.camMul[c] = float32(v)
			}
		}
	}
}

// parseNote reads an entry of the notes with the parser of the camera maker.
//
// Parameters:
//   - base: the position that the offsets count from.
//   - t: the entry.
//   - writer: the program that wrote the notes.
//   - canon: the data that the parser for Canon keeps between the entries.
func (lr *libRaw) parseNote(base int64, t tiffTag, writer noteWriter, canon *canonNotes) {
	maker, model, u := lr.id.maker, lr.id.model, &lr.unpacker
	inRaw := writer == noteInRaw
	switch {
	case strings.HasPrefix(maker, "Canon"):
		lr.parseCanonMakernotes(t, writer, canon)
	case strings.HasPrefix(maker, "FUJI"):
		lr.parseFujiMakernotes(t)
	case hasPrefixFold(maker, "Hasselblad") && !u.isSony:
		lr.parseHasselbladMakernotes(t, writer)
	case u.isOlympus:
		lr.parseOlympusNote(base, t, writer)
	case inRaw && (strings.HasPrefix(maker, "RICOH") || strings.HasPrefix(maker, "PENTAX") || strings.HasPrefix(model, "PENTAX")) &&
		(strings.HasPrefix(model, "GR") || strings.HasPrefix(model, "GXR")):
		lr.parseRicohMakernotes(t)
	case strings.HasPrefix(maker, "PENTAX"), strings.HasPrefix(model, "PENTAX"), inRaw && strings.HasPrefix(maker, "RICOH"),
		!inRaw && u.isPentaxRicohMakernotes:
		lr.parsePentaxMakernotes(t, writer)
	case strings.HasPrefix(maker, "SAMSUNG"):
		// Samsung also sold Pentax cameras. These write DNG files.
		if writer == noteInAdobeDNG || inRaw && lr.id.dngVersion == 0 {
			lr.parseSamsungMakernotes(t, writer)
		} else {
			lr.parsePentaxMakernotes(t, noteInCameraDNG)
		}
	case u.isSony:
		lr.parseSonyMakernotes(t, writer)
	}
}

// parseHasselbladMakernotes reads an entry of the notes of a Hasselblad camera.
//
// Parameters:
//   - t: the entry.
//   - writer: the program that wrote the notes.
func (lr *libRaw) parseHasselbladMakernotes(t tiffTag, writer noteWriter) {
	notes := &lr.notes.hasselblad
	inRaw := writer == noteInRaw
	switch {
	case t.id == 0x0011:
		notes.sensorCode = int(int32(lr.getint(t.typ)))
	case t.id == 0x0016:
		notes.coatingCode = int(int32(lr.getint(t.typ)))
	case t.id == 0x002a && t.typ == exiftagTypeSrational && t.length == 12 && inRaw:
		for c := range notes.mnColorMatrix {
			for i := range notes.mnColorMatrix[c] {
				notes.mnColorMatrix[c][i] = lr.getreal(t.typ)
			}
		}
	}
}

// parseOlympusNote reads an entry of the notes of an Olympus camera. If the entry has
// a directory, the function reads the directory.
//
// Parameters:
//   - base: the position that the offsets count from.
//   - t: the entry.
//   - writer: the program that wrote the notes.
func (lr *libRaw) parseOlympusNote(base int64, t tiffTag, writer noteWriter) {
	in := lr.source.input
	isPart := slices.Contains(olympusParts, t.id)
	switch {
	case isPart && writer != noteInRaw:
		in.seek(t.next-4, 0)
		in.seek(base+int64(lr.get4()), 0)
		lr.parseMakernote(base, t.id, writer)
	case isPart && t.typ == exiftagTypeUndefined:
		lr.parseMakernote(base, t.id, writer)
	case isPart && (t.typ == exiftagTypeIFD || t.typ == exiftagTypeLong):
		in.seek(base+int64(lr.get4()), 0)
		lr.parseMakernote(base, t.id, writer)
	case !isPart && !(lr.unpacker.hasBadOffsets && t.length*unitSize(t.typ) > 4):
		lr.parseOlympusMakernotes(base, t, writer)
	}
}

// parseRawNote reads an entry of the notes of a raw file. Some entries have the same number for
// cameras from different makers.
//
// Parameters:
//   - base: the position that the offsets count from.
//   - t: the entry.
//   - canon: the data that the parser for Canon keeps between the entries.
func (lr *libRaw) parseRawNote(base int64, t tiffTag, canon *canonNotes) {
	in, u, mul, start := lr.source.input, &lr.unpacker, &lr.color.camMul, lr.source.input.tell()
	order, isBytes := u.order, t.typ == exiftagTypeUndefined
	if u.isSony && t.id == 0xb028 && t.length == 1 && t.typ == exiftagTypeLong { // DSLR-A100
		if at := lr.get4(); at != 0 {
			in.seek(int64(at), 0)
			lr.parseMakernote(base, t.id, noteInRaw)
		}
	} else {
		lr.parseNote(base, t, noteInRaw, canon)
	}
	u.order = order
	in.seek(start, 0)
	if (t.id == 0x0004 || t.id == 0x0114) && strings.HasPrefix(lr.id.maker, "KONICA") {
		in.seek(int64(pick(t.id == 4, 140, 160)), 1)
		switch lr.get2() {
		case 'H':
			lr.sizes.flip = 0
		case 'L':
			lr.sizes.flip = 6
		case 'R':
			lr.sizes.flip = 5
		}
	}
	switch t.id {
	case 0x0081, 0x0100: // Minolta and Olympus
		if isBytes {
			lr.source.toffset, lr.thumb.tlength = in.tell(), uint32(t.length)
		}
	case 0x0088:
		if t.typ == exiftagTypeLong {
			if lr.source.toffset = int64(lr.get4()); lr.source.toffset != 0 {
				lr.source.toffset += base
			}
		}
	case 0x0089:
		if t.typ == exiftagTypeLong {
			lr.thumb.tlength = lr.get4()
		}
	case 0x008c, 0x0096: // Nikon
		if isBytes {
			u.metaOffset = in.tell()
		}
	case 0x00a1:
		if isBytes && !hasPrefixFold(lr.id.maker, "Samsung") {
			u.order = littleEndian
			in.seek(140, 1)
			for c := range 3 {
				mul[c] = float32(lr.get4())
			}
		}
	case 0xb001: // Sony
		if t.typ == exiftagTypeShort {
			lr.ident.uniqueId = uint64(lr.get2())
		}
	case 0x0f00: // Kodak, Minolta and Olympus
		if at := map[int]int64{614: 176, 734: 148, 1502: 148}[t.length]; isBytes && at != 0 {
			in.seek(at, 1)
			lr.readCasioBalance()
		}
	case 0x2011:
		if t.length == 2 {
			lr.readCasioBalance()
		}
	}
}

// readCasioBalance reads the red level and the blue level.
func (lr *libRaw) readCasioBalance() {
	lr.unpacker.order = bigEndian
	lr.color.camMul[0], lr.color.camMul[2] = float32(lr.get2())/256, float32(lr.get2())/256
}

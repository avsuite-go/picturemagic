// Copyright 2019-2025 LibRaw LLC (info@libraw.org)
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from sony.cpp in LibRaw 0.22.3.

package libraw

import (
	"bytes"
	"encoding/binary"
	"math/bits"
	"slices"
	"strings"
)

// bcd gives the value of a byte with two decimal digits, or 0 if a digit is not correct.
//
// Parameters:
//   - v: the byte.
func bcd(v byte) float32 {
	if v>>4 > 9 || v&15 > 9 {
		return 0
	}
	return float32(v>>4*10 + v&15)
}

// sonyLensFeatures has the parts of the name of a lens. From each group, the name has the
// first part whose bits are all in the features.
var sonyLensFeatures = [][]struct {
	bits uint16
	name string
}{
	{{0x0008, "G"}, {0x0004, "ZA"}},
	{{0x0060, "Macro"}, {0x0020, "STF"}, {0x0040, "Reflex"}, {0x0080, "Fisheye"}},
	{{0x0001, "SSM"}, {0x0002, "SAM"}},
	{{0x8000, "OSS"}},
	{{0x2000, "LE"}},
	{{0x0800, "II"}},
}

// setSonyLens stores the focal lengths and the apertures of a lens. A zero in the file is not a value.
//
// Parameters:
//   - v: the shortest and the longest focal length with two bytes each, and their two apertures.
//   - writer: the program that wrote the notes.
func (lr *libRaw) setSonyLens(v [6]byte, writer noteWriter) bool {
	lens := &lr.lens.makernotes
	if writer != noteInRaw && slices.ContainsFunc(v[:], func(b byte) bool { return b != 0 && bcd(b) == 0 }) {
		return false
	}
	if v[0]|v[1] != 0 {
		lens.minFocal = float32(bcd(v[0])*100) + bcd(v[1])
	}
	if v[2]|v[3] != 0 {
		lens.maxFocal = float32(bcd(v[2])*100) + bcd(v[3])
	}
	if v[4] != 0 {
		lens.maxAp4MinFocal = bcd(v[4]) / 10
	}
	if v[5] != 0 {
		lens.maxAp4MaxFocal = bcd(v[5]) / 10
	}
	return true
}

// parseSonyMakernotes reads an entry of the notes of a Sony camera.
//
// Parameters:
//   - t: the entry.
//   - writer: the program that wrote the notes.
func (lr *libRaw) parseSonyMakernotes(t tiffTag, writer noteWriter) {
	in := lr.source.input
	var v [8]byte
	switch t.id {
	case 0x0010:
		if hasPrefixFold(lr.id.model, "DSLR-A100") || !hasPrefixFold(lr.id.maker, "SONY") {
			break
		}
		in.read(v[:])
		if bytes.Count(v[:], v[:1]) == len(v) && (v[0] == 0 || v[0] == 0xff) {
			break // The camera does not know the lens.
		}
		switch t.length {
		case 368, 5478: // A700, A850 and A900
			lr.setSonyLens([6]byte{v[0], v[3], v[2], v[5], v[4], v[7]}, writer)
		case 5506, 6118, 15360:
			if !hasPrefixFold(lr.id.model, "NEX-5C") {
				lr.setSonyLens([6]byte(v[1:7]), writer)
			}
		}
	case 0xb001:
		lr.ident.uniqueId = uint64(lr.get2())
	case 0xb027:
		id := lr.get4()
		lr.notes.sony.isSigmaLens = id > 0x4900 && id <= 0x5900
	case 0xb02a:
		in.read(v[:])
		if features := binary.BigEndian.Uint16([]byte{v[0], v[7]}); lr.setSonyLens([6]byte(v[1:7]), writer) && features != 0 && lr.notes.sony.isSigmaLens {
			lr.lens.makernotes.features = sonyLensName(features)
		}
	}
}

// sonyLensName gives the end of the name of a lens.
//
// Parameters:
//   - features: the bits that tell the features of the lens.
func sonyLensName(features uint16) string {
	var parts []string
	for _, group := range sonyLensFeatures {
		for _, f := range group {
			if features&f.bits == f.bits {
				parts = append(parts, f.name)
				break
			}
		}
	}
	return strings.Join(parts, " ")
}

// sonyCipher makes the key stream of encrypted Sony data.
type sonyCipher struct {
	pad [128]uint32
	p   uint32
}

// newSonyCipher makes a key stream.
//
// Parameters:
//   - key: the key.
func newSonyCipher(key uint32) *sonyCipher {
	s := &sonyCipher{p: 127}
	p := &s.pad
	for i := range 4 {
		key = key*48828125 + 1
		p[i] = key
	}
	p[3] = p[3]<<1 | (p[0]^p[2])>>31
	for i := 4; i < 127; i++ {
		p[i] = (p[i-4]^p[i-2])<<1 | (p[i-3]^p[i-1])>>31
	}
	for i := range 127 {
		p[i] = bits.ReverseBytes32(p[i])
	}
	return s
}

// next gives the next 32 bits of the key stream, in little-endian order.
func (s *sonyCipher) next() uint32 {
	v := s.pad[(s.p+1)&127] ^ s.pad[(s.p+65)&127]
	s.pad[s.p&127] = v
	s.p++
	return v
}

// apply removes the encryption of data with complete 32-bit words.
//
// Parameters:
//   - b: the data.
func (s *sonyCipher) apply(b []byte) {
	for ; len(b) >= 4; b = b[4:] {
		binary.LittleEndian.PutUint32(b, binary.LittleEndian.Uint32(b)^s.next())
	}
}

// try calls a function, and stops only the function if it reads behind the end of a buffer.
//
// Parameters:
//   - f: the function.
func try(f func()) {
	defer func() {
		if e := recover(); e != nil && e != errEnd {
			panic(e)
		}
	}()
	f()
}

// sonySR2 is the position and the key of the encrypted directory "SR2SubIFD".
type sonySR2 struct {
	offset, length, key uint32
}

// readTag stores the value of an entry that describes the directory.
//
// Parameters:
//   - lr: the file, at the position of the value.
//   - t: the entry.
func (s *sonySR2) readTag(lr *libRaw, t tiffTag) {
	switch t.id {
	case 0x7200:
		s.offset = lr.get4()
	case 0x7201:
		s.length = lr.get4()
	case 0x7221:
		s.key = lr.get4()
	}
}

// parse reads the directory, if the file has one.
//
// Parameters:
//   - lr: the file.
//   - base: the position that the offset counts from.
//   - writer: the program that wrote the directory.
func (s *sonySR2) parse(lr *libRaw, base int64, writer noteWriter) {
	if s.length == 0 || s.length >= 10240000 {
		return
	}
	if data := lr.readAt(int64(s.offset)+base, int(s.length)); data != nil {
		newSonyCipher(s.key).apply(data)
		lr.parseSonySR2(data, s.offset, writer)
	}
}

// parseAdobeSR2 reads the directory "SR2" that Adobe programs copy from a Sony file to a DNG file.
func (r *ifdReader) parseAdobeSR2() {
	r.unpacker.order = bigEndian
	start := r.source.input.tell()
	r.get4()
	order := int16(r.get2())
	initial := int64(r.get4()) // The position in the initial raw file.
	r.unpacker.order = order
	var directory sonySR2
	for t := range r.tags(start+10-initial, 0) {
		directory.readTag(r.libRaw, t)
	}
	directory.parse(r.libRaw, r.base, noteInAdobeDNG)
}

// parseSonySR2 reads the directory "SR2SubIFD" of a Sony file.
//
// Parameters:
//   - data: the directory without its encryption.
//   - base: the position of the directory in the file.
//   - writer: the program that wrote the directory. In a DNG file, only the values for the lens are of use.
func (lr *libRaw) parseSonySR2(data []byte, base uint32, writer noteWriter) {
	buf, color, lens := newCheckedBuffer(lr.unpacker.order, data), &lr.color, &lr.lens.makernotes
	entries, pos := int(buf.sget2(0)), 2
	if entries > maxTags {
		return
	}
	for range entries {
		t, ok := buf.tag(base, &pos)
		if !ok {
			continue
		}
		value := func(i int) int { return int(buf.sget2(t.at + t.unit*i)) }
		real := func() float32 { return float32(buf.sgetreal(int(t.typ), t.at)) }
		if writer != noteInRaw && t.id < 0x74a0 {
			continue
		}
		switch t.id {
		case 0x7300:
			for c := range 4 {
				color.cblack[c] = uint32(value(c))
			}
		case 0x7303:
			for c := range 4 {
				color.camMul[c^c>>1^1] = float32(value(c))
			}
		case 0x7310:
			for c := range 4 {
				color.cblack[c^c>>1] = uint32(value(c))
			}
			color.black = slices.Min(color.cblack[:4])
			for c := range 4 {
				color.cblack[c] -= color.black
			}
		case 0x7313:
			for c := range 4 {
				color.camMul[c^c>>1] = float32(value(c))
			}
		case 0x74a0:
			lens.maxAp4MaxFocal = real()
		case 0x74a1:
			lens.maxAp4MinFocal = real()
		case 0x74a2:
			lens.maxFocal = real()
		case 0x74a3:
			lens.minFocal = real()
		}
	}
}

// parseSonySRF reads the encrypted directories "SRF" of old Sony files.
//
// Parameters:
//   - length: the size of the data.
func (lr *libRaw) parseSonySRF(length int) {
	save := lr.source.input.tell()
	at := int(0x0310c0 - save) // The position of the master key. For files that are not DNG, this is usually 0x8ddc.
	if length > 0xfffff || length == 0 || length < at || at < 0 {
		return
	}
	defer lr.source.input.seek(save, 0)
	try(func() { lr.parseSRF(length, at, save) })
}

// parseSRF reads the encrypted directories "SRF" from the current position.
//
// Parameters:
//   - length: the size of the data.
//   - at: the position of the master key in the data.
//   - save: the position of the data in the file.
func (lr *libRaw) parseSRF(length, at int, save int64) {
	words := at >> 2
	data := make([]byte, length)
	lr.source.input.read(data)
	buf := newCheckedBuffer(lr.unpacker.order, data)
	at += int(buf.at(at)) << 2
	if at+3 >= length {
		return
	}
	key := binary.BigEndian.Uint32(data[at:])
	// SRF0 only has the position of SRF1.
	entries := int(buf.sget2(0))
	if entries > maxTags {
		return
	}
	next := int(int64(buf.sget4(2+12*entries)) - save)
	// SRF1 has the keys for the metadata and the raw data.
	directory := func() bool {
		if next < 0 || words < next/4 || next > length {
			return false
		}
		newSonyCipher(key).apply(data[next:][:min(words*4-next/4*4, length-next)])
		entries = int(buf.sget2(next))
		return entries <= maxTags
	}
	if !directory() {
		return
	}
	pos := next + 2
	for range entries {
		t, ok := buf.tag(uint32(save), &pos)
		if !ok {
			return
		}
		if t.id == 0 {
			key = buf.sget4(t.at)
		}
	}
	next = int(int64(buf.sget4(pos)) - save)
	if !directory() {
		return
	}
	pos = next + 2
	for range entries {
		t, ok := buf.tag(uint32(save), &pos)
		if !ok {
			return
		}
		switch {
		case t.id >= 0xd0 && t.id <= 0xd2:
			i := t.id - 0xd0
			lr.color.camMul[i] = float32(buf.sget4(t.at))
			if i == 1 {
				lr.color.camMul[3] = lr.color.camMul[1]
			}
		case t.id >= 0x43 && t.id <= 0x46:
			v := float32(buf.sgetreal(int(t.typ), t.at))
			switch t.id {
			case 0x43:
				lr.lens.makernotes.maxAp4MaxFocal = v
			case 0x44:
				lr.lens.makernotes.maxAp4MinFocal = v
			case 0x45:
				lr.lens.makernotes.minFocal = v
			case 0x46:
				lr.lens.makernotes.maxFocal = v
			}
		}
	}
}

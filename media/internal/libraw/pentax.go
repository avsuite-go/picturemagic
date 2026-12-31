// Copyright 2019-2025 LibRaw LLC (info@libraw.org)
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from pentax.cpp in LibRaw 0.22.3.

package libraw

import (
	"fmt"
	"strings"
)

// pentaxSpeeds has the ISO speeds for the numbers 3 to 45 of a Pentax camera.
var pentaxSpeeds = [...]float32{
	50, 64, 80, 100, 125, 160, 200, 250, 320, 400, 500, 640, 800, 1000, 1250, 1600,
	2000, 2500, 3200, 4000, 5000, 6400, 8000, 10000, 12800, 16000, 20000, 25600, 32000, 40000, 51200, 64000,
	80000, 102400, 128000, 160000, 204800, 258000, 325000, 409600, 516000, 650000, 819200,
}

// pentaxHalfSpeeds has the ISO speeds for the numbers from 258. Their step is one half.
var pentaxHalfSpeeds = [...]float32{
	50, 70, 100, 140, 200, 280, 400, 560, 800, 1100, 1600, 2200, 3200, 4500, 6400, 9000, 12800, 18000, 25600, 36000, 51200,
}

// pentaxISO gives the ISO speed for the number in the notes of a Pentax camera.
//
// Parameters:
//   - code: the number.
func pentaxISO(code int) float32 {
	switch {
	case code >= 3 && code < 3+len(pentaxSpeeds):
		return pentaxSpeeds[code-3]
	case code >= 258 && code < 258+len(pentaxHalfSpeeds):
		return pentaxHalfSpeeds[code-258]
	case code == 50, code == 100, code == 200, code == 400, code == 800, code == 1600, code == 3200:
		return float32(code)
	}
	return 65535
}

// pentaxLensStops reads the number of aperture steps of the lens.
//
// Parameters:
//   - length: the size of the data of the lens. It also tells the version of the data.
func (lr *libRaw) pentaxLensStops(length int) {
	data := make([]byte, max(length, 128)+1)
	lr.source.input.read(data[:length])
	at, id := 0, lr.ident.uniqueId
	switch {
	case id < 76700 || (id == 76700 || id == 76701 || id == 76706) && (data[20] == 0 || data[20] == 0xff):
		at = 3
	case length == 90:
		at = 13
	case length == 80 || length == 128:
		at = 15
	case length != 91 && length != 168 && id >= 0x12b9c:
		at = 4
	}
	if at != 0 && data[at]&0x70 != 0 {
		lr.lens.makernotes.lensFStops = float32(data[at]&0x70>>4^7)/2 + 5
	}
}

// parsePentaxMakernotes reads an entry of the notes of a Pentax camera.
//
// Parameters:
//   - t: the entry.
//   - writer: the kind of the file.
func (lr *libRaw) parsePentaxMakernotes(t tiffTag, writer noteWriter) {
	in := lr.source.input
	switch t.id {
	case 0x0005:
		lr.ident.uniqueId = uint64(lr.get4())
	case 0x0014:
		lr.other.isoSpeed = pentaxISO(int(lr.get2()))
	case 0x001b:
		lr.color.camMul[2] = float32(lr.get2()) / 256
	case 0x001c:
		lr.color.camMul[0] = float32(lr.get2()) / 256
	case 0x0205:
		if t.length >= 11 && t.length < 25 {
			in.seek(10, 1)
			lr.notes.pentax.multiExposure = in.getChar()&1 != 0
		}
	case 0x0207:
		if t.length < 65535 {
			lr.pentaxLensStops(t.length)
		}
	case 0x020d:
		for c := range 4 {
			lr.notes.pentax.daylight[c^c>>1] = lr.get2()
		}
	case 0x0229:
		lr.id.bodySerial = lr.text(t, 64)
	}
	if writer != noteInRaw {
		return
	}
	switch t.id {
	case 0x0200:
		lr.readBlackLevels()
	case 0x0201:
		for c := range 4 {
			lr.color.camMul[c^c>>1] = float32(lr.get2())
		}
	case 0x0203:
		lr.readMatrix(8192)
	case 0x021d:
		if t.length == 18 && t.typ == exiftagTypeUndefined {
			lr.readMatrix(8192)
		}
	case 0x0220:
		lr.unpacker.metaOffset = in.tell()
	}
}

// parseRicohMakernotes reads an entry of the notes of a Ricoh GR or GXR camera.
//
// Parameters:
//   - t: the entry.
func (lr *libRaw) parseRicohMakernotes(t tiffTag) {
	isGXR := strings.HasPrefix(lr.id.model, "GXR")
	switch {
	case t.id == 0x0005:
		var serial [16]byte
		lr.source.input.read(serial[:])
		for _, c := range serial {
			if !isSpace(c) && c != '-' && !isAlnum(c) {
				lr.id.bodySerial = fmt.Sprintf("%02x%02x%02x%02x", serial[4], serial[5], serial[6], serial[7])
				return
			}
		}
		if !isGXR {
			lr.id.bodySerial = string(serial[8:])
		}
	case t.id == 0x2001 && isGXR:
		lr.parseRicohUnit()
	}
}

// parseRicohUnit reads the serial number of the GXR, and the number of its lens unit.
func (lr *libRaw) parseRicohUnit() {
	in := lr.source.input
	in.seek(22, 1)
	for lr.get2() != 0x002c {
		in.seek(10, 1)
		if in.eof() != 0 {
			return
		}
	}
	in.seek(6, 1)
	in.seek(int64(lr.get4()), 0)
	for range 4 {
		var field [16]byte
		in.read(field[:])
		switch text := string(field[:]); {
		case strings.HasPrefix(text, "SID"):
			lr.id.bodySerial = cString(field[4:15])
		case strings.HasPrefix(text, "RL"):
			lr.notes.ricoh.lensUnit = int(field[2]) - '0'
		}
	}
}

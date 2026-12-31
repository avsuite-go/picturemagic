// Copyright 2019-2025 LibRaw LLC (info@libraw.org)
// Copyright (dcraw.c) 1997-2018 by Dave Coffin
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from exif_gps.cpp in LibRaw 0.22.3.

package libraw

import (
	"math"
	"strconv"
	"strings"
)

// setShutter sets the exposure time of the picture and of the last TIFF directory.
//
// Parameters:
//   - seconds: the exposure time.
func (lr *libRaw) setShutter(seconds float32) {
	lr.other.shutter = seconds
	if n := lr.ident.tiffNifds; n > 0 {
		lr.tiffIfd[n-1].tShutter = seconds
	}
}

// parseExif reads the directory with the Exif information.
//
// Parameters:
//   - base: the position that the offsets count from.
func (lr *libRaw) parseExif(base int64) {
	in, maker := lr.source.input, lr.id.maker
	kodak := strings.HasPrefix(maker, "EASTMAN") && lr.ident.tiffNifds < 3
	count := int(lr.get2())
	if strings.HasPrefix(maker, "Hasselblad") && lr.ident.tiffNifds > 3 && count > 512 {
		return
	}
	for t := range lr.entries(base, 0, count) {
		switch t.id {
		case 0x829a: // ExposureTime
			lr.setShutter(lr.getrealf(t.typ))
		case 0x8827: // ISOSpeedRatings
			lr.other.isoSpeed = float32(lr.get2())
		case 0x8831, 0x8832: // StandardOutputSensitivity and RecommendedExposureIndex
			known := hasPrefixFold(maker, "FUJI")
			if t.id == 0x8832 {
				known = hasPrefixFold(maker, "SONY") || hasPrefixFold(maker, "CANON")
			}
			if known && lr.other.isoSpeed == 0xffff {
				lr.other.isoSpeed = lr.getrealf(t.typ)
			}
		case 0x9003, 0x9004: // DateTimeOriginal and DateTimeDigitized
			lr.getTimestamp(false)
		case 0x9201: // ShutterSpeedValue
			if v := -lr.getreal(t.typ); v < 128 && lr.other.shutter == 0 {
				lr.setShutter(pow64(2, float32(v)))
			}
		case 0x9202: // ApertureValue
			if v := lr.getreal(t.typ); math.Abs(v) < 256 && lr.other.aperture == 0 {
				lr.other.aperture = pow64(2, float32(v/2))
			}
		case 0x9209: // Flash
			lr.color.flashUsed = lr.getrealf(t.typ)
		case 0x927c: // MakerNote
			lr.parseExifMakerNote(base, t)
		case 0xa002: // PixelXDimension
			if kodak {
				lr.sizes.rawWidth = int(uint16(lr.get4()))
			}
		case 0xa003: // PixelYDimension
			if kodak {
				lr.sizes.rawHeight = int(uint16(lr.get4()))
			}
		case 0xa302: // CFAPattern
			if lr.get4() == 0x20002 {
				lr.ident.olympusExifCfa = 0
				for shift := 0; shift < 8; shift += 2 {
					lr.ident.olympusExifCfa |= uint32(in.getChar()) * 0x01010101 << shift
				}
			}
		default:
			lr.parsePhotoTag(t)
		}
	}
}

// parseExifMakerNote reads the notes of the camera maker from the Exif directory.
//
// Parameters:
//   - base: the position that the offsets count from.
//   - t: the entry with the notes.
func (lr *libRaw) parseExifMakerNote(base int64, t tiffTag) {
	maker, model := lr.id.maker, lr.id.model
	switch {
	case maker == "" && strings.HasPrefix(model, "ov5647"),
		strings.HasPrefix(maker, "RaspberryPi") && (strings.HasPrefix(model, "RP_OV5647") || strings.HasPrefix(model, "RP_imx219")):
		lr.parseRaspberryNote(lr.source.input.gets(min(t.length, 511)))
	case strings.HasPrefix(maker, "SONY") && (strings.HasPrefix(model, "DSC-V3") || strings.HasPrefix(model, "DSC-F828")):
		lr.parseSonySRF(t.length)
		return
	case t.length == 1 && strings.HasPrefix(maker, "NIKON"):
		if offset := lr.get4(); offset != 0 {
			lr.source.input.seek(int64(offset), 0)
		}
		lr.unpacker.isNikonTransfer = 1
	}
	lr.parseMakernote(base, 0, noteInRaw)
}

// parseRaspberryNote reads the text with the settings of a Raspberry Pi camera.
//
// Parameters:
//   - text: the text, with parts such as "gain_r=1.5".
func (lr *libRaw) parseRaspberryNote(text string) {
	gain := func(name string) float32 {
		_, value, _ := strings.Cut(text, name)
		return float32(atof(value))
	}
	mul := &lr.color.camMul
	if red, blue := gain("gain_r="), gain("gain_b="); red > 0.001 && blue > 0.001 {
		*mul = [4]float32{red, 1, blue, 1}
	} else {
		mul[0], mul[2] = 0, 0
	}
	_, value, found := strings.Cut(text, "ccm=")
	value, _, closed := strings.Cut(value, " ")
	if !found || !closed {
		return
	}
	numbers := strings.Split(value, ",")
	matrix := &lr.color.cmatrix
	for i, s := range numbers[:min(len(numbers), 9)] {
		row, c := i/3, i%3
		v, _ := strconv.Atoi(strings.TrimSpace(s))
		matrix[row][c] = float32(v)
		if c < 2 || i+1 >= len(numbers) {
			continue
		}
		// LibRaw adds the numbers of a column, and not of the row.
		if sum := matrix[0][row] + matrix[1][row] + matrix[2][row]; sum > 0.01 {
			for c := range 3 {
				matrix[row][c] /= sum
			}
		}
	}
}

// parseGps reads the directory with the position of the camera.
//
// Parameters:
//   - base: the position that the offsets count from.
func (lr *libRaw) parseGps(base int64) {
	in, gps := lr.source.input, &lr.other.gps
	count := int(lr.get2())
	if count == 0 || count > 40 {
		return
	}
	gps.known = true
	angle := func(t tiffTag, v *[3]float32) {
		if t.length == 3 {
			for i := range v {
				v[i] = lr.getrealf(t.typ)
			}
		}
	}
	for t := range lr.entries(base, 0, count) {
		if t.length > 1024 {
			continue
		}
		switch t.id {
		case 0x0001:
			gps.latitudeRef = byte(in.getChar())
		case 0x0002:
			angle(t, &gps.latitude)
		case 0x0003:
			gps.longitudeRef = byte(in.getChar())
		case 0x0004:
			angle(t, &gps.longitude)
		case 0x0005:
			gps.altitudeRef = byte(in.getChar())
		case 0x0006:
			gps.altitude = lr.getrealf(t.typ)
		}
	}
}

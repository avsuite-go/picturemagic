// Copyright 2019-2025 LibRaw LLC (info@libraw.org)
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from kodak.cpp in LibRaw 0.22.3.

package libraw

import "strings"

// These are special numbers for the white balance of a Kodak file.
const (
	kodakUnknown  = -1
	kodakSoftware = -2 // A program set the white balance.
	kodakAuto     = 5
)

// kodakKDCSettings has the number of the white balance for the entries from 0xfa25 of a KDC file.
var kodakKDCSettings = [...]int{0, kodakUnknown, 2, 1, 3, 6}

// useKodakLevels sets the white balance from three numbers. A larger number shows a brighter color.
//
// Parameters:
//   - typ: the TIFF type of the numbers.
func (lr *libRaw) useKodakLevels(typ int) {
	var v [3]float32
	for c := range v {
		if v[c] = lr.getrealf(typ); v[c] <= 0.001 {
			v[c] = 1
		}
	}
	green := float32(int(v[1]))
	lr.color.camMul = [4]float32{float32(int(v[1] * v[1] / v[0])), green, float32(int(v[1] * v[1] / v[2])), green}
}

// useKodakMatrix sets the color matrix for daylight.
//
// Parameters:
//   - typ: the TIFF type of the numbers.
func (lr *libRaw) useKodakMatrix(typ int) {
	var m [3][3]float32
	switch typ {
	case exiftagTypeSrational:
		for i := range 9 {
			m[i/3][i%3] = lr.getrealf(typ)
		}
	case exiftagTypeSlong:
		// The sum of each row must be 1.
		for c := range m {
			var row [3]int
			for j := range row {
				row[j] = int(int32(lr.get4()))
			}
			sum := row[0] + row[1] + row[2]
			if sum <= 0x1fff {
				return
			}
			for j := range row {
				m[c][j] = float32(row[j]) / float32(sum)
			}
		}
	default:
		return
	}
	useMatrixTo(&lr.color, &rommCoeffRgbRomm, &m)
}

// parseKodakIfd reads the directory with the notes of a Kodak camera.
//
// Parameters:
//   - base: the position that the offsets count from.
func (lr *libRaw) parseKodakIfd(base int64) {
	in, color := lr.source.input, &lr.color
	setting := kodakUnknown
	for t := range lr.tags(base, 0) {
		switch t.id {
		case 0x03ef, 0x03f0: // These are the levels above and below the picture.
			if lr.id.model != "EOS D2000C" {
				break
			}
			if level := uint32(lr.get2()); color.black == 0 || t.id == 0x03ef {
				color.black = level
			} else {
				color.black = (color.black + level) / 2
			}
		case 0x03f1:
			for line := range strings.Lines(cString(in.next(min(t.length, 1023)))) {
				if name := "ISO Speed:"; len(line) > len(name) && hasPrefixFold(line, name) {
					lr.other.isoSpeed = float32(atoi(line[len(name):]))
				}
			}
		case 0x03fc:
			setting = int(int32(lr.getint(t.typ)))
		case 0x03fd:
			if t.length == 72 {
				in.seek(40, 1)
				for c := range 3 {
					color.camMul[c] = 2048 / max(1, float32(lr.get2()))
				}
				setting = kodakSoftware
			}
		case 0x0848, 0x0849, 0x084a, 0x084b, 0x084c, 0x084d:
			if i := t.id - 0x0848; i == setting || i == kodakAuto && setting == kodakUnknown {
				lr.useKodakLevels(t.typ)
			}
		case 0x0903:
			lr.other.isoSpeed = lr.getrealf(t.typ)
		case 0x090d:
			lr.linearTable(uint32(t.length))
		case 0xfa00:
			lr.id.bodySerial = lr.text(t, 64)
		case 0xfa0d:
			setting = in.getChar()
		case 0xfa13:
			lr.sizes.width = int(int32(lr.getint(t.typ)))
		case 0xfa14:
			lr.sizes.height = (int(int32(lr.getint(t.typ))) + 1) &^ 1
		case 0xfa25, 0xfa27, 0xfa28, 0xfa29, 0xfa2a:
			if setting >= 0 && setting == kodakKDCSettings[t.id-0xfa25] {
				var v [3]float32
				for c := range v {
					v[c] = float32(int32(lr.get4()))
				}
				color.camMul = [4]float32{v[0], v[1], v[2], v[1]}
			}
		case 0x07e4, 0xfb01:
			if t.length == 9 {
				lr.useKodakMatrix(t.typ)
			}
		}
	}
}

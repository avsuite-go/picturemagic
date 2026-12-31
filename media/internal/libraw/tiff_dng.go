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

import (
	"math"
	"strings"
)

// dngFields has a bit for each group of DNG entries that a directory has.
type dngFields uint8

const (
	dngIlluminant1 dngFields = 1 << iota
	dngIlluminant2
	dngMatrix1
	dngMatrix2
	dngCalibration1
	dngCalibration2
	dngBalance
	dngOther // the levels, the neutral color, the opcodes and the table have own values for "no entry"
)

// dngInfo has the DNG entries of a directory that the program needs after it knows which picture
// it decodes.
type dngInfo struct {
	fields  dngFields
	colors  [2]dngColor
	balance [4]float32 // the analog balance

	hasBlack   bool
	black      uint32
	cblack     [len(colordata{}.cblack)]uint32
	white      []uint32
	neutral    []float32
	opcodes    int64 // the position of the second list of opcodes, or 0
	table      int64 // the position of the linearization table, or 0
	tableCount int
}

// dngColor is a color matrix for one light source.
type dngColor struct {
	illuminant  int
	matrix      [4][3]float32
	calibration [4][4]float32
}

// dngMatrices has the numbers that give the conversion between the colors of the camera and XYZ.
type dngMatrices struct {
	matrix      [4][3]float64
	hasMatrix   bool
	calibration [4][4]float64
	balance     [4]float64
	neutral     [4]float64
	white       [3]float64
}

// init sets the values for a directory without DNG entries.
func (m *dngMatrices) init() {
	for i := range m.calibration {
		m.calibration[i][i], m.balance[i] = 1, 1
	}
	m.white = [3]float64{1, 1, 1}
}

// cblackCount is the index in the black levels for the number of values in the file.
const cblackCount = len(colordata{}.cblack) - 1

// parseDNGTag reads the entries of DNG files. It gives false if the entry is not one of them.
//
// Parameters:
//   - t: the entry.
func (r *ifdReader) parseDNGTag(t tiffTag) bool {
	in, d, dng := r.source.input, r.d, &r.d.dng
	switch t.id {
	case 0xc51b, 0xc612: // The directory of Hasselblad, and DNGVersion
		if t.id == 0xc51b && !r.unpacker.inHasselbladNotes {
			r.parseHasselbladIfd()
			break
		}
		for range 4 {
			r.id.dngVersion = r.id.dngVersion<<8 + uint32(in.getChar())
		}
		if r.id.maker == "" {
			r.id.maker = "DNG"
		}
		r.id.rawCount = 1
	case 0xc614: // UniqueCameraModel
		r.color.uniqueCameraModel = r.text(t, 64)
		if r.id.model == "" {
			r.id.maker, r.id.model, _ = strings.Cut(r.color.uniqueCameraModel, " ")
		}
	case 0xc615: // LocalizedCameraModel
		r.color.localizedCameraModel = r.text(t, 64)
	case 0xc616: // CFAPlaneColor
		if r.id.filters != xtransFilters {
			r.id.colors = min(t.length, 4)
			in.read(r.cfaColors[:r.id.colors])
			r.setFilters()
		}
	case 0xc617: // CFALayout
		if r.get2() == 2 {
			d.tFujiWidth, r.out.fujiWidth = 1, 1
		}
	case 0x0123, 0xc618: // LinearizationTable
		dng.table, dng.tableCount = in.tell(), t.length
		r.linearTable(uint32(t.length))
	case 0xc619, 0xc61a, 0xf00a, 0xc61b, 0xc61c:
		r.parseBlackTag(t)
	case 0xc61d: // WhiteLevel
		r.color.maximum = r.getint(t.typ)
		dng.white = make([]uint32, 4)
		dng.white[0] = r.color.maximum
		for i := 1; i < min(4, t.length) && d.samples > 1; i++ {
			dng.white[i] = r.getint(t.typ)
		}
	case 0xc61e: // DefaultScale
		if h, v := r.getrealf(t.typ), r.getrealf(t.typ); h > 0.00001 && v > 0.00001 {
			if r.sizes.pixelAspect = float64(h / v); r.sizes.pixelAspect > 0.995 && r.sizes.pixelAspect < 1.005 {
				r.sizes.pixelAspect = 1
			}
		}
	case 0xc62f, 0xc68b: // CameraSerialNumber and OriginalRawFileName
		if t.id == 0xc68b {
			r.color.originalRawFileName = r.text(t, 64)
		}
	case 0xc68d: // ActiveArea
		s := &r.sizes
		number := func() int { return int(int32(r.getint(t.typ))) }
		s.topMargin, s.leftMargin = number(), number()
		s.height, s.width = number()-s.topMargin, number()-s.leftMargin
		d.tTm, d.tLm, d.tVheight, d.tVwidth = s.topMargin, s.leftMargin, s.height, s.width
	case 0xc68e: // MaskedAreas
		for i := range min(t.length, 32) {
			r.sizes.mask[i/4][i%4] = int(int32(r.getint(t.typ)))
		}
		r.color.black = 0
	case 0xc741: // OpcodeList2
		dng.opcodes, r.unpacker.metaOffset = in.tell(), in.tell()
	default:
		return r.parseDNGColor(t)
	}
	return true
}

// parseHasselbladIfd reads the directory of Hasselblad files that has more information.
func (r *ifdReader) parseHasselbladIfd() {
	in, start := r.source.input, r.source.input.tell()
	order, count := r.unpacker.order, r.ident.tiffNifds
	r.unpacker.inHasselbladNotes = true
	r.unpacker.order = int16(r.get2())
	r.get2()
	in.seek(start+int64(r.get4()), 0)
	r.parseTiffIfd(start)
	r.color.maximum = 0xffff
	r.ident.tiffNifds, r.unpacker.order = count, order
}

// parseBlackTag reads the entries about the black level.
//
// Parameters:
//   - t: the entry.
func (r *ifdReader) parseBlackTag(t tiffTag) {
	d, dng, cblack := r.d, &r.d.dng, &r.color.cblack
	area := int(cblack[4] * cblack[5])
	switch t.id {
	case 0xc619: // BlackLevelRepeatDim
		rows, cols := uint32(r.get2()), uint32(r.get2())
		if rows*cols > uint32(cblackCount-6) {
			rows, cols = 1, 1
		}
		cblack[4], cblack[5], dng.cblack[4], dng.cblack[5] = rows, cols, rows, cols
		dng.hasBlack = true
		return
	case 0xc61b, 0xc61c: // BlackLevelDeltaH and BlackLevelDeltaV
		sum := 0.0
		for range min(t.length, 65536) {
			sum += r.getreal(t.typ)
		}
		if t.length > 0 {
			mean := uint32(int64(sum/float64(t.length) + 0.5))
			r.color.black += mean
			dng.black += mean
			dng.hasBlack = true
		}
		return
	case 0xf00a: // The black levels of Fujifilm, which have a square area
		cblack[4] = uint32(min(math.Sqrt(float64(t.length)), 64))
		cblack[5] = cblack[4]
		area = int(cblack[4] * cblack[5])
	}
	// level reads a level, and adds a number to round it.
	level := func(add float32) uint32 { return uint32(int64(r.getrealf(t.typ) + add)) }
	switch {
	case d.samples > 1 && d.samples == t.length: // A level for each color of the picture
		for i := range min(t.length, 4) {
			cblack[i] = level(0.5)
			dng.cblack[i] = cblack[i]
		}
		dng.cblack[cblackCount] = uint32(t.length)
		r.color.black, dng.black, dng.hasBlack = 0, 0, true
	case d.samples > 1 && d.samples*area == t.length:
		for i := range min(t.length, cblackCount-6) {
			cblack[i+6] = level(0.5)
			dng.cblack[i+6] = cblack[i+6]
		}
		cblack[cblackCount], dng.cblack[cblackCount] = uint32(t.length), uint32(t.length)
		dng.hasBlack = true
	case area < 2 && t.length == 1:
		dng.black = level(0)
		r.color.black, dng.hasBlack = dng.black, true
	case area <= t.length:
		for i := range area {
			cblack[6+i] = level(0)
		}
		r.color.black = 0
		clear(cblack[:4])
		if t.id == 0xc61a {
			copy(dng.cblack[6:], cblack[6:6+area])
			clear(dng.cblack[:4])
			dng.black, dng.hasBlack = 0, true
		}
	}
}

// parseDNGColor reads the entries of DNG files about the conversion of the colors. It gives false
// if the entry is not one of them.
//
// Parameters:
//   - t: the entry.
func (r *ifdReader) parseDNGColor(t tiffTag) bool {
	dng, m := &r.d.dng, &r.dngMatrices
	switch t.id {
	case 0xc65a, 0xc65b: // CalibrationIlluminant
		i := t.id - 0xc65a
		dng.colors[i].illuminant = int(r.get2())
		dng.fields |= dngIlluminant1 << i
	case 0xc621, 0xc622: // ColorMatrix
		i := t.id - 0xc621
		m.hasMatrix = true
		if t.length != 9 && t.length != 12 {
			break
		}
		dng.fields |= dngMatrix1 << i
		r.notes.hasselblad.nIFDCM[i] = r.index
		for c := range t.length / 3 {
			for j := range 3 {
				m.matrix[c][j] = r.getreal(t.typ)
				dng.colors[i].matrix[c][j] = float32(m.matrix[c][j])
			}
		}
	case 0xc623, 0xc624: // CameraCalibration
		i, size := t.id-0xc623, 0
		switch t.length {
		case 9:
			size = 3
		case 16:
			size = 4
		default:
			return true
		}
		dng.fields |= dngCalibration1 << i
		for row := range size {
			for c := range size {
				m.calibration[row][c] = r.getreal(t.typ)
				dng.colors[i].calibration[row][c] = float32(m.calibration[row][c])
			}
		}
	case 0xc627: // AnalogBalance
		if t.length >= 3 {
			dng.fields |= dngBalance
		}
		for c := range min(t.length, 4) {
			m.balance[c] = r.getreal(t.typ)
			dng.balance[c] = float32(m.balance[c])
		}
	case 0xc628: // AsShotNeutral
		values := make([]float32, 4)
		for c := range min(t.length, 4) {
			m.neutral[c] = r.getreal(t.typ)
			values[c] = float32(m.neutral[c])
		}
		if t.length >= 3 {
			dng.neutral = values
		}
	case 0xc629: // AsShotWhiteXY
		x, y := r.getreal(t.typ), r.getreal(t.typ)
		m.white = [3]float64{x / float64(d65White[0]), y / float64(d65White[1]), (1 - x - y) / float64(d65White[2])}
	default:
		return false
	}
	return true
}

// useMatrices calculates the color matrix and the white balance from the DNG entries of the
// directory.
func (r *ifdReader) useMatrices() {
	m, colors := &r.dngMatrices, min(r.id.colors, 4)
	for i := range colors {
		for c := range colors {
			m.calibration[i][c] *= m.balance[i]
		}
	}
	if m.hasMatrix {
		xyz := m.cameraXYZ(colors)
		for c := range colors {
			for i := range 3 {
				xyz[c][i] *= m.white[i]
			}
		}
		r.camXyzCoeff(&r.color.cmatrix, &xyz)
	}
	mul := &r.color.camMul
	if m.neutral[0] != 0 {
		mul[3] = 0
		for c, v := range m.neutral[:colors] {
			if math.Abs(v) > 0.0001 {
				mul[c] = float32(1 / v)
			}
		}
	}
	for c := range colors {
		if v := m.calibration[c][c]; !m.hasMatrix && math.Abs(v) > 0.0001 {
			r.color.preMul[c] /= float32(v)
		}
	}
}

// cameraXYZ multiplies the calibration and the color matrix.
//
// Parameters:
//   - colors: the number of colors of the camera.
func (m *dngMatrices) cameraXYZ(colors int) (xyz [4][3]float64) {
	for c := range colors {
		for i := range 3 {
			for j := range colors {
				xyz[c][i] += float64(m.calibration[c][j] * m.matrix[j][i])
			}
		}
	}
	return xyz
}

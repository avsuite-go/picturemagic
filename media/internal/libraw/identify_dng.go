// Copyright 2019-2025 LibRaw LLC (info@libraw.org)
// Copyright (dcraw.c) 1997-2018 by Dave Coffin
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from identify.cpp in LibRaw 0.22.3.

package libraw

import (
	"slices"
	"strings"
)

// selectDNGLoader selects the decoder of a DNG file from the compression.
func (lr *libRaw) selectDNGLoader() {
	u := &lr.unpacker
	if lr.id.filters == unknownFilters {
		lr.id.filters = 0
	}
	if lr.id.filters == 0 {
		lr.id.colors = int(u.tiffSamples)
	}
	switch u.tiffCompress {
	case 0, 1:
		if lr.loadRaw != loadUncompressedFpDng && u.tiffSampleformat != 3 {
			lr.loadRaw = loadPackedDng
		}
	case 7:
		lr.loadRaw = loadLosslessDng
	case 8:
		float := u.tiffSampleformat == 3 && u.tiffBps > 8 && u.tiffBps%8 == 0 && u.tiffBps <= 32
		if float || u.tiffSampleformat <= 1 && u.tiffBps >= 8 && u.tiffBps <= 16 {
			lr.loadRaw = loadDeflateDng
		}
	case 9, 52546: // VC-5 and JPEG XL
		lr.loadRaw = loadUnsupported
	case 34892:
		lr.loadRaw = loadLossyDng
	default:
		lr.loadRaw = loadNone
	}
}

// setDNGSize corrects the size of the pictures from some cameras that write DNG files.
func (lr *libRaw) setDNGSize() {
	model := lr.id.model
	switch {
	case lr.madeBy(cameramakerLeica) && model == "SL2":
		lr.sizes.height -= 3
	case lr.madeBy(cameramakerLeica) && hasPrefixFold(model, "Q2 MONO"):
		lr.sizes.height -= 18
	case lr.madeBy(cameramakerOlympus) && lr.ident.uniqueId == olympusStylus1 && strings.ContainsAny(tail(model, 6), "sS"):
		lr.sizes.width -= 16
	}
}

// findIfd gives the directory of the picture at a position, or nil.
//
// Parameters:
//   - offset: the position of the data of the picture.
func (lr *libRaw) findIfd(offset int64) *tiffIfd {
	for i := range lr.tiffIfd[:lr.ident.tiffNifds] {
		if lr.tiffIfd[i].offset == offset {
			return &lr.tiffIfd[i]
		}
	}
	return nil
}

// useDNGFields sets the levels and the colors from the DNG entries.
func (lr *libRaw) useDNGFields() {
	color := &lr.color
	black := &dngInfo{} // The information that has the black levels.
	if d := lr.findIfd(lr.unpacker.dataOffset); d != nil {
		// find gives the directory of the picture if it has an entry, or else the first directory.
		// It gives nil if both do not have the entry.
		find := func(has func(*dngInfo) bool) *dngInfo {
			for _, info := range []*dngInfo{&d.dng, &lr.tiffIfd[0].dng} {
				if has(info) {
					return info
				}
			}
			return nil
		}
		lr.useDaylightMatrix(find)
		if info := find(func(i *dngInfo) bool { return i.white != nil }); info != nil && info.white[0] != 0 {
			copy(color.dngWhite[:], info.white)
		} else if d.sampleFormat <= 2 && d.bps > 0 && d.bps < 32 {
			for c := range color.dngWhite {
				color.dngWhite[c] = 1<<d.bps - 1
			}
		}
		if info := find(func(i *dngInfo) bool { return i.neutral != nil }); info != nil && info.neutral[0] != 0 {
			color.camMul[3] = 0
			for c, v := range info.neutral[:lr.id.colors] {
				if abs32(v) > 0.0001 {
					color.camMul[c] = 1 / v
				}
			}
		}
		if info := find(func(i *dngInfo) bool { return i.hasBlack }); info != nil {
			black = info
		}
		if info := find(func(i *dngInfo) bool { return i.opcodes != 0 }); info != nil {
			lr.unpacker.metaOffset = info.opcodes
		}
		if info := find(func(i *dngInfo) bool { return i.tableCount > 0 }); info != nil {
			lr.source.input.seek(info.table, 0)
			lr.linearTable(uint32(info.tableCount))
		}
	}
	if lr.loadRaw == loadLossyDng {
		color.dngWhite = [4]uint32{0xffff, 0xffff, 0xffff, 0xffff}
	}
	color.maximum = color.dngWhite[0]
	lr.useDNGBlack(black)
}

// useDaylightMatrix uses the color matrix for daylight, if the file has the matrices for two light
// sources.
//
// Parameters:
//   - find: gives the directory that has an entry, or nil.
func (lr *libRaw) useDaylightMatrix(find func(func(*dngInfo) bool) *dngInfo) {
	// with gives the directory that has an entry of the DNG format.
	with := func(field dngFields) *dngInfo {
		return find(func(i *dngInfo) bool { return i.fields&field != 0 })
	}
	info := with(dngIlluminant1)
	if info == nil || info != with(dngIlluminant2) || info != with(dngMatrix1) || info != with(dngMatrix2) ||
		info.colors[0].illuminant <= 0 || info.colors[1].illuminant <= 0 {
		return
	}
	selected := -1
	for i, c := range info.colors {
		if c.illuminant == wbiD65 {
			selected = i
			break
		}
	}
	if selected < 0 {
		selected = slices.IndexFunc(info.colors[:], func(c dngColor) bool {
			return slices.Contains([]int{wbiDaylight, wbiD55, wbiD75, wbiD50, wbiFlash}, c.illuminant)
		})
	}
	if selected < 0 {
		return
	}
	var m dngMatrices
	m.init()
	c, colors := &info.colors[selected], lr.id.colors
	calibrated := with(dngCalibration1<<selected) == info
	balanced := with(dngBalance) == info
	for i := range colors {
		for j := range 3 {
			m.matrix[i][j] = float64(c.matrix[i][j])
		}
		for j := range colors {
			if calibrated {
				m.calibration[i][j] = float64(c.calibration[i][j])
			}
			if balanced {
				m.calibration[i][j] *= float64(info.balance[i])
			}
		}
	}
	xyz := m.cameraXYZ(colors)
	lr.camXyzCoeff(&lr.color.cmatrix, &xyz)
}

// useDNGBlack sets the black levels from the DNG entries.
//
// Parameters:
//   - info: the information that has the black levels.
func (lr *libRaw) useDNGBlack(info *dngInfo) {
	levels, samples := &lr.color.cblack, int(lr.unpacker.tiffSamples)
	lr.color.black, *levels = info.black, info.cblack
	rows, cols := int(levels[4]), int(levels[5])
	count := int(levels[cblackCount]) // the number of levels in the file
	if samples == 2 && levels[2] == 0 && levels[3] == 0 && rows == 1 && cols == 1 && count == samples {
		lr.color.black = levels[0]
		clear(levels[:6])
		return
	}
	if samples < 2 || samples > 4 || rows*cols*samples != count {
		return
	}
	// The file has levels for an area. The program uses the mean level of each color.
	filters := lr.id.filters
	if samples == 2 && filters > 999 && lr.id.colors == 3 {
		lr.id.filters = separateGreen(filters)
	}
	var sum, number [4]uint32
	area := levels[6:]
	for row := range rows {
		for col := range cols {
			if samples == 2 { // A sensor of Fujifilm with two pictures. This is the first picture.
				c := lr.fc(row, col)
				sum[c] += area[0]
				number[c]++
			} else {
				for c := range samples {
					sum[c] += area[c]
					number[c]++
				}
			}
			area = area[samples:]
		}
	}
	for c := range sum {
		if number[c] != 0 {
			levels[c] += sum[c] / number[c]
		}
	}
	levels[4], levels[5] = 0, 0
	lr.id.filters = filters
}

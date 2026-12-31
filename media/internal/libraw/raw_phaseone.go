// Copyright 2019-2025 LibRaw LLC (info@libraw.org)
// Copyright (dcraw.c) 1997-2018 by Dave Coffin
// Copyright 2019-2022 LibRaw LLC (info@libraw.org)
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from load_mfbacks.cpp, phaseone_processing.cpp and decoders_libraw.cpp in LibRaw 0.22.3.

package libraw

import (
	"cmp"
	"encoding/binary"
	"iter"
	"math"
	"slices"
)

// iiqBitstream reads bits from data that consists of 32-bit words in little-endian order.
type iiqBitstream struct {
	data []byte
	bits uint64
	used int // The number of bits that are available.
}

// decodeIiqRow decodes one row of a file with the Phase One "S" compression.
//
// The row consists of blocks with eight samples. Each block has the number of bits of its differences.
//
// Parameters:
//   - words: the data, as 32-bit words.
//   - out: the place for the samples.
func decodeIiqRow(words *iiqBitstream, out []uint16) {
	base := words.get(16) & 7
	var check, pred [2]int
	for len(out) > 7 {
		for c := range check {
			code := words.peek(7)
			words.skip(2)
			if code >= 32 {
				check[c] += code>>5 - 2
			} else {
				check[c] = iiqBits[code]
				words.skip(iiqSkip[code])
			}
		}
		kind := words.peek(3)
		words.skip(pick(kind < 4, 3, 1))
		extra := iiqExtra[kind]
		for i := range 8 {
			c := i & 1
			if check[c] == 9 {
				pred[c] = words.get(14)
			} else {
				shift, half := check[c]-extra, 17-base-check[c]
				if shift < 0 || half < 0 {
					panic(errCorrupt)
				}
				pred[c] += words.get(base+extra)<<shift - 0xffff>>half
			}
			out[i] = uint16(max(0, min(pred[c]<<2, 0xffff)))
		}
		out = out[8:]
	}
	for i := range out {
		out[i] = uint16(words.get(14) << 2)
	}
}

// phaseOneLoadRawS decodes files with the Phase One "S" compression.
func (lr *libRaw) phaseOneLoadRawS() {
	if lr.unpacker.stripOffset == 0 || lr.rawData.rawImage == nil || lr.unpacker.dataOffset == 0 {
		panic(errCorrupt)
	}
	type strip struct {
		row   int
		start int64
	}
	width, height := lr.sizes.rawWidth, lr.sizes.rawHeight
	strips := make([]strip, height+1)
	lr.source.input.seek(lr.unpacker.stripOffset, 0)
	for row := range height {
		strips[row] = strip{row, int64(lr.get4()) + lr.unpacker.dataOffset}
	}
	strips[height] = strip{height, lr.unpacker.dataOffset + lr.unpacker.dataSize}
	// The end of a row is the start of the next row in the file.
	slices.SortFunc(strips, func(a, b strip) int { return cmp.Compare(a.start, b.start) })
	limit := width*3 + 2
	for i, s := range strips[:height] {
		if s.row >= height {
			continue
		}
		size := int(strips[i+1].start - s.start)
		if size > limit {
			panic(errCorrupt)
		}
		lr.source.input.seek(s.start, 0)
		data := lr.source.input.next(size)
		if len(data) != size {
			lr.derror()
		}
		decodeIiqRow(&iiqBitstream{data: data}, lr.rawData.rawImage[s.row*width:][:width])
	}
}

// phaseOneTag is an entry of a directory of Phase One.
type phaseOneTag struct {
	id, typ uint32
	length  int
	data    uint32 // the value, or the offset of the values
	at      int64  // the position of data in the file
}

// phaseOneReal gives the value of an entry that has one number.
//
// Parameters:
//   - t: the entry. The position of the file is at its values.
func (lr *libRaw) phaseOneReal(t phaseOneTag) float32 {
	if t.typ == exiftagTypeLong {
		return bitsToFloat(t.data)
	}
	return lr.getrealf(int(t.typ))
}

// phaseOneTags gives the entries of a directory of Phase One at the current position of the file.
// During each step, the position is at the values.
//
// Parameters:
//   - base: the position that the offsets count from.
//   - typed: true if the entries have a type.
func (lr *libRaw) phaseOneTags(base int64, typed bool) iter.Seq[phaseOneTag] {
	return func(yield func(phaseOneTag) bool) {
		in, count := lr.source.input, lr.get4()
		if count > 8192 {
			return
		}
		lr.get4()
		for range count {
			t := phaseOneTag{id: lr.get4()}
			if typed {
				t.typ = lr.get4()
			}
			t.length = int(lr.get4())
			if in.eof() != 0 {
				return
			}
			t.data = lr.get4()
			next := in.tell()
			t.at = next - 4
			in.seek(base+int64(t.data), 0)
			outside := t.length > 8 && in.tell()+int64(t.length) > 2*in.size()
			if !outside && !yield(t) {
				return
			}
			in.seek(next, 0)
		}
	}
}

// phaseOneNeighbors has the distances to the neighbors of a sample, from the nearest to the farthest ones.
var phaseOneNeighbors = [3][][2]int8{{{-2, -2}, {-2, 2}, {2, -2}, {2, 2}}, {{-2, -4}, {-4, -2}, {2, -4}, {4, -2}, {-2, 4}, {-4, 2}, {2, 4}, {4, 2}}, {{-4, -4}, {-4, 4}, {4, -4}, {4, 4}}}

// phaseOneRing has the distances to the neighbors of a bad sample; the last eight are for red and blue.
var phaseOneRing = [12][2]int8{
	{-1, -1}, {-1, 1}, {1, -1}, {1, 1}, {-2, 0}, {0, -2}, {0, 2}, {2, 0}, {-2, -2}, {-2, 2}, {2, -2}, {2, 2},
}

// phaseOneGradients has the pairs of samples for seven directions; the first pair gives the value.
var phaseOneGradients = [7][12][2]int8{
	{
		{-4, -2},
		{4, 2},
		{-3, -1},
		{1, 1},
		{-1, -1},
		{3, 1},
		{-4, -1},
		{0, 1},
		{-2, -1},
		{2, 1},
		{0, -1},
		{4, 1},
	}, {
		{-2, -2},
		{2, 2},
		{-3, -1},
		{-1, 1},
		{-1, -1},
		{1, 1},
		{1, -1},
		{3, 1},
		{-2, -1},
		{0, 1},
		{0, -1},
		{2, 1},
	}, {
		{-2, -4},
		{2, 4},
		{-1, -3},
		{1, 1},
		{-1, -1},
		{1, 3},
		{-2, -1},
		{0, 3},
		{-1, -2},
		{1, 2},
		{0, -3},
		{2, 1},
	}, {
		{0, -2},
		{0, 2},
		{-1, -1},
		{-1, 1},
		{1, -1},
		{1, 1},
		{-1, -2},
		{-1, 2},
		{0, -1},
		{0, -1},
		{1, -2},
		{1, 2},
	}, {
		{-2, 4},
		{2, -4},
		{-1, 3},
		{1, -1},
		{-1, 1},
		{1, -3},
		{-2, 1},
		{0, -3},
		{-1, 2},
		{1, -2},
		{0, 3},
		{2, -1},
	}, {
		{-2, 2},
		{2, -2},
		{-3, 1},
		{-1, -1},
		{-1, 1},
		{1, -1},
		{1, 1},
		{3, -1},
		{-2, 1},
		{0, -1},
		{0, 1},
		{2, -1},
	}, {
		{-4, 2},
		{4, -2},
		{-3, 1},
		{1, -1},
		{-1, 1},
		{3, -1},
		{-4, 1},
		{0, -1},
		{-2, 1},
		{2, -1},
		{0, 1},
		{4, -1},
	},
}

// phaseOneLengths has the numbers of bits of the differences.
var phaseOneLengths = [10]int{8, 7, 6, 9, 11, 10, 5, 12, 14, 13}

// phaseOneAverage replaces a sample with the mean value of some neighbors. It gives false if there are none.
//
// Parameters:
//   - row: the row of the sample.
//   - col: the column of the sample.
//   - dirs: the distances to the neighbors.
func (lr *libRaw) phaseOneAverage(row, col int, dirs [][2]int8) bool {
	total, count := 0, 0
	for _, d := range dirs {
		if v, ok := lr.p1raw(row+int(d[0]), col+int(d[1])); ok {
			total += v
			count++
		}
	}
	if count != 0 {
		lr.rawData.rawImage[row*lr.sizes.rawWidth+col] = uint16((total + count>>1) / count)
	}
	return count != 0
}

// phaseOneFixPixelGrad replaces a sample of a bad column with an interpolation along the smallest gradients.
//
// Parameters:
//   - row: the row of the sample.
//   - col: the column of the sample.
func (lr *libRaw) phaseOneFixPixelGrad(row, col int) {
	at := func(d [2]int8) int {
		v, _ := lr.p1raw(row+int(d[0]), col+int(d[1]))
		return v
	}
	left, right := at([2]int8{0, -2}), at([2]int8{0, 2})
	var est, grad [7]int
	limit := math.MaxInt
	for i := range phaseOneGradients {
		set := &phaseOneGradients[i]
		est[i] = at(set[0]) + at(set[1])
		for j := 0; j < 12; j += 2 {
			grad[i] += abs(at(set[j]) - at(set[j+1]))
		}
		limit = min(limit, grad[i])
	}
	limit = limit * 3 >> 1
	total, count := 0, 0
	for i, g := range grad {
		if g <= limit {
			total += est[i]
			count += 2
		}
	}
	v := (total + count>>1) / count
	lr.rawData.rawImage[row*lr.sizes.rawWidth+col] = uint16(max(min(left, right), min(v, max(left, right))))
}

// phaseOneFlatField reads a table of factors for areas of the sensor, and applies it.
//
// Parameters:
//   - isFloat: true if the factors are floating point numbers.
//   - nc: 2 for one factor for all colors, and 4 for different factors for red and blue.
func (lr *libRaw) phaseOneFlatField(isFloat bool, nc int) {
	var head [8]int
	for i := range head {
		head[i] = int(lr.get2())
	}
	left, top, areaW, areaH, stepX, stepY := head[0], head[1], head[2], head[3], head[4], head[5]
	if areaW == 0 || areaH == 0 || stepX == 0 || stepY == 0 {
		return
	}
	wide, high := (areaW+stepX-1)/stepX, (areaH+stepY-1)/stepY
	mrow := make([]float32, nc*wide)
	for y := range high {
		for x := range wide {
			for c := 0; c < nc; c += 2 {
				var num float32
				if isFloat {
					num = lr.getrealf(exiftagTypeFloat)
				} else {
					num = float32(lr.get2()) / 32768
				}
				if y == 0 {
					mrow[c*wide+x] = num
				} else {
					mrow[(c+1)*wide+x] = (num - mrow[c*wide+x]) / float32(stepY)
				}
			}
		}
		if y == 0 {
			continue
		}
		end := top + y*stepY
		for row := end - stepY; row < min(lr.sizes.rawHeight, end, top+areaH-stepY); row++ {
			lr.phaseOneFlatRow(row, left, areaW, stepX, mrow, wide)
			for x := range wide {
				for c := 0; c < nc; c += 2 {
					mrow[c*wide+x] += mrow[(c+1)*wide+x]
				}
			}
		}
	}
}

// phaseOneFlatRow applies the factors of a flat field to one row.
//
// Parameters:
//   - row: the row.
//   - left: the first column of the area.
//   - areaW: the width of the area.
//   - stepX: the distance of the factors.
//   - mrow: the factors for each color, and their steps.
//   - wide: the number of factors in a row.
func (lr *libRaw) phaseOneFlatRow(row, left, areaW, stepX int, mrow []float32, wide int) {
	nc := len(mrow) / wide
	line := lr.rawData.rawImage[row*lr.sizes.rawWidth:][:lr.sizes.rawWidth]
	for x := 1; x < wide; x++ {
		var mult [4]float32
		for c := 0; c < nc; c += 2 {
			mult[c] = mrow[c*wide+x-1]
			mult[c+1] = (mrow[c*wide+x] - mult[c]) / float32(stepX)
		}
		end := left + x*stepX
		for col := end - stepX; col < min(len(line), end, left+areaW-stepX); col++ {
			c := 0
			if nc > 2 {
				c = lr.fc(row-lr.sizes.topMargin, col-lr.sizes.leftMargin)
			}
			if c&1 == 0 {
				line[col] = uint16(max(0, min(int64(float32(line[col])*mult[c]), 65535)))
			}
			for c := 0; c < nc; c += 2 {
				mult[c] += mult[c+1]
			}
		}
	}
}

// phaseOneDefects reads the list of bad samples and columns. It repairs the samples, and gives the columns.
//
// Parameters:
//   - length: the number of bytes of the list.
func (lr *libRaw) phaseOneDefects(length int) (columns []int) {
	for ; length >= 8; length -= 8 {
		col, row, kind := int(lr.get2()), int(lr.get2()), lr.get2()
		lr.get2()
		if col >= lr.sizes.rawWidth {
			continue
		}
		switch kind {
		case 131, 137:
			columns = append(columns, col)
		case 129:
			if row < lr.sizes.rawHeight {
				first := b2i(lr.fc(row-lr.sizes.topMargin, col-lr.sizes.leftMargin) != 1) * 4
				lr.phaseOneAverage(row, col, phaseOneRing[first:first+8])
			}
		}
	}
	return columns
}

// phaseOneRepairColumns interpolates the samples of bad columns.
//
// Parameters:
//   - columns: the columns.
func (lr *libRaw) phaseOneRepairColumns(columns []int) {
	slices.Sort(columns)
	before := true // True if the previous bad column is not near.
	for i, col := range columns {
		after := i == len(columns)-1 || columns[i+1] > col+4
		for row := range lr.sizes.rawHeight {
			if before && after {
				lr.phaseOneFixPixelGrad(row, col)
				continue
			}
			for _, dirs := range phaseOneNeighbors {
				if lr.phaseOneAverage(row, col, dirs) {
					break
				}
			}
		}
		before = after
	}
}

// phaseOneLinearize gives the four parts of the sensor the same response.
func (lr *libRaw) phaseOneLinearize() bool {
	var points [2][2][16]int
	var mean [16]int
	valid := true
	for qr := range 2 {
		for qc := range 2 {
			for i := range mean {
				points[qr][qc][i] = int(uint16(lr.get4()))
				mean[i] += points[qr][qc][i]
			}
			valid = valid && points[qr][qc][15] != 0
		}
	}
	if !valid {
		return false
	}
	lr.eachQuadrant(func(qr, qc, row0, row1, col0, col1 int) {
		var x, y [19]int
		for i, m := range mean {
			x[1+i], y[1+i] = points[qr][qc][i], (m+2)>>2
		}
		y[17] = int(int32(uint32(y[16]) * 65535 / uint32(x[16])))
		x[17] = y[17]
		x[18], y[18] = 65535, 65535
		lr.cubicSpline(x[:], y[:])
		lr.applyCurve(row0, row1, col0, col1)
	})
	return true
}

// phaseOneTileGain applies the combined calibration of the four parts of the sensor.
func (lr *libRaw) phaseOneTileGain() {
	var ref [7]int
	var factors [2][2][7]int
	for i := range ref {
		ref[i] = int(uint16(lr.get4()))
	}
	for qr := range 2 {
		for qc := range 2 {
			for i := range ref {
				factors[qr][qc][i] = int(uint16(lr.get4()))
			}
		}
	}
	lr.eachQuadrant(func(qr, qc, row0, row1, col0, col1 int) {
		var x, y [9]int
		for i, r := range ref {
			x[1+i], y[1+i] = r, r*factors[qr][qc][i]/10000
		}
		x[8], y[8] = 65535, 65535
		lr.cubicSpline(x[:], y[:])
		lr.applyCurve(row0, row1, col0, col1)
	})
}

// phaseOneGain applies one factor to each of the four parts of the sensor.
func (lr *libRaw) phaseOneGain() {
	var gain [2][2]float32
	for i, skip := range [4]int64{16, 20, 12, 12} {
		lr.source.input.seek(skip, 1)
		gain[i>>1][i&1] = 1 + lr.getrealf(exiftagTypeFloat)
	}
	p := &lr.color.phaseOneData
	for row := range lr.sizes.rawHeight {
		line := lr.rawData.rawImage[row*lr.sizes.rawWidth:][:lr.sizes.rawWidth]
		factors := &gain[b2i(row >= p.splitRow)]
		for col, v := range line {
			line[col] = uint16(clip(int(factors[b2i(col >= p.splitCol)] * float32(v))))
		}
	}
}

// phaseOneSetCurve sets the tone curve from a function.
//
// Parameters:
//   - f: the function.
func (lr *libRaw) phaseOneSetCurve(f func(x float32) float32) {
	for i := range lr.color.curve {
		lr.color.curve[i] = uint16(max(0, min(f(float32(i)), 65535)))
	}
}

// phaseOneCorrect applies the calibration data that Phase One files have for the sensor.
func (lr *libRaw) phaseOneCorrect() {
	if lr.unpacker.metaLength == 0 {
		return
	}
	in, base, p := lr.source.input, lr.unpacker.metaOffset, &lr.color.phaseOneData
	in.seek(base, 0)
	lr.unpacker.order = int16(lr.get2())
	in.seek(6, 1)
	in.seek(base+int64(lr.get4()), 0)
	entries := lr.get4()
	lr.get4()
	split := p.splitCol > 0 && p.splitCol < lr.sizes.rawWidth && p.splitRow > 0 && p.splitRow < lr.sizes.rawHeight
	var linear, gained bool
	var columns []int
	var rowGain int64
	nearest := math.MaxInt32
	for save := in.tell(); entries > 0 && in.eof() == 0; entries-- {
		in.seek(save, 0)
		tag, length, data := lr.get4(), int(int32(lr.get4())), lr.get4()
		save = in.tell()
		in.seek(base+int64(data), 0)
		if in.eof() != 0 || length < 0 || length > 8 && in.tell()+int64(length) > 2*in.size() {
			in.seek(save, 0)
			continue
		}
		switch {
		case tag == 0x0400:
			columns = append(columns, lr.phaseOneDefects(length)...)
		case tag == 0x0419:
			lr.get4()
			var poly [8]float32
			for i := range poly {
				poly[i] = lr.getrealf(exiftagTypeFloat)
			}
			poly[3] += float32((p.tag210-poly[7])*poly[6]) + 1
			lr.phaseOneSetCurve(func(x float32) float32 { return float32((float32(poly[5]*x)+poly[3])*x) + poly[1] })
			lr.applyPhaseOneCurve(tag)
		case tag == 0x041a:
			var poly [4]float32
			for i := range poly {
				poly[i] = lr.getrealf(exiftagTypeFloat)
			}
			lr.phaseOneSetCurve(func(x float32) float32 {
				var v float32
				for j := 3; j >= 0; j-- {
					v = float32(v*x) + poly[j]
				}
				return v + x
			})
			lr.applyPhaseOneCurve(tag)
		case tag == 0x0401:
			lr.phaseOneFlatField(true, 2)
		case tag == 0x0416, tag == 0x0410:
			lr.phaseOneFlatField(false, 2)
		case tag == 0x040b:
			lr.phaseOneFlatField(false, 4)
		case tag == 0x0412:
			in.seek(36, 1)
			if diff := abs(int(lr.get2()) - p.tag21a); diff < nearest {
				nearest = diff
				rowGain = in.tell() - 38
			}
		case tag == 0x041f && !linear && split:
			linear = lr.phaseOneLinearize()
		case tag == 0x041e && !gained:
			lr.phaseOneGain()
			gained = true
		case tag == 0x0431 && !gained && split:
			lr.phaseOneTileGain()
			linear, gained = true, true
		}
		in.seek(save, 0)
	}
	lr.phaseOneRepairColumns(columns)
	if rowGain != 0 {
		lr.phaseOneRowGain(rowGain)
	}
}

// phaseOneRowGain applies the calibration that depends on the sample, its column and its row.
//
// Parameters:
//   - offset: the position of the calibration.
func (lr *libRaw) phaseOneRowGain(offset int64) {
	lr.source.input.seek(offset, 0)
	var head [9]int
	for i := range head {
		head[i] = int(lr.get4() & 0x7fff)
	}
	sizes := [2]int{head[1] * head[3], head[2] * head[4]}
	if sizes[0] > 10240000 || sizes[1] > 10240000 {
		panic(errTooBig)
	}
	if sizes[0] < 1 || sizes[1] < 1 {
		panic(errCorrupt)
	}
	lr.get2()
	yval, xval := make([]float32, sizes[0]+sizes[1]), make([]uint16, sizes[0]+sizes[1])
	for i := range yval {
		yval[i] = lr.getrealf(exiftagTypeFloat)
	}
	for i := range xval {
		xval[i] = lr.get2()
	}
	steps, columns, width := head[1], head[3], lr.sizes.rawWidth
	for row := range lr.sizes.rawHeight {
		line := lr.rawData.rawImage[row*width:][:width]
		for col, raw := range line {
			cfrac := float32(col) * float32(columns) / float32(width)
			first := int(cfrac)
			cfrac -= float32(first)
			num := float32(raw) * 0.5
			var mult [2]float32
			for i := first; i < first+2 && i < columns; i++ {
				j, k := 0, 0
				for ; j < steps; j++ {
					k = steps*i + j
					if num < float32(xval[k]) {
						break
					}
				}
				var frac float32
				if j != 0 && j != steps && k >= 1 {
					if d := int(xval[k]) - int(xval[k-1]); d != 0 {
						frac = (float32(xval[k]) - num) / float32(d)
					}
				}
				mult[i-first] = float32(yval[max(k-1, 0)]*frac) + float32(yval[k]*(1-frac))
			}
			line[col] = uint16(clip(int((float32((float32(mult[0]*(1-cfrac))+float32(mult[1]*cfrac))*float32(row)) + num) * 2)))
		}
	}
}

// phaseOneLoadRaw reads Phase One files that are not compressed.
func (lr *libRaw) phaseOneLoadRaw() {
	p := &lr.color.phaseOneData
	lr.source.input.seek(int64(p.keyOff), 0)
	akey, bkey := lr.get2(), lr.get2()
	mask := uint16(0x1354)
	if p.format == 1 {
		mask = 0x5555
	}
	lr.readPhaseOneBlack()
	lr.source.input.seek(lr.unpacker.dataOffset, 0)
	raw := lr.rawData.rawImage[:lr.sizes.rawWidth*lr.sizes.rawHeight]
	lr.readShorts(raw)
	if p.format != 0 {
		for i := 0; i+1 < len(raw); i += 2 {
			a, b := raw[i]^akey, raw[i+1]^bkey
			raw[i], raw[i+1] = a&mask|b&^mask, b&mask|a&^mask
		}
	}
}

// phaseOneLoadRawC decodes the compressed Phase One files with one table of offsets for the rows.
func (lr *libRaw) phaseOneLoadRawC() {
	p := &lr.color.phaseOneData
	if p.format == 6 {
		panic(errCorrupt)
	}
	width, height := lr.sizes.rawWidth, lr.sizes.rawHeight
	lr.source.input.seek(lr.unpacker.stripOffset, 0)
	offset := make([]int64, height)
	for row := range offset {
		offset[row] = int64(int32(lr.get4()))
	}
	lr.readPhaseOneBlack()
	for i := range 256 {
		lr.color.curve[i] = uint16(float32(i*i)/3.969 + 0.5)
	}
	var length [2]int
	for row := range height {
		lr.source.input.seek(lr.unpacker.dataOffset+offset[row], 0)
		lr.resetPhaseOneBits()
		line := lr.rawData.rawImage[row*width:][:width]
		var pred [2]int
		for col := range line {
			if col >= width&-8 {
				length = [2]int{14, 14}
			} else if col&7 == 0 {
				for i := range length {
					j := 0
					for j < 5 && lr.phaseOneBits(1) == 0 {
						j++
					}
					if j > 0 {
						length[i] = phaseOneLengths[(j-1)*2+int(lr.phaseOneBits(1))]
					}
				}
			}
			sum := &pred[col&1]
			if n := length[col&1]; n == 14 {
				*sum = int(lr.phaseOneBits(16))
			} else {
				*sum += int(int32(lr.phaseOneBits(n) + 1 - 1<<uint32(n-1)))
			}
			if *sum>>16 != 0 {
				lr.derror()
			}
			v := uint16(*sum)
			if p.format == 5 && v < 256 {
				v = lr.color.curve[v]
			}
			if p.format != 8 {
				v <<= 2
			}
			line[col] = v
		}
	}
	lr.color.maximum = uint32(0xfffc - p.tBlack)
}

// phaseOneSubtractBlack subtracts the black levels from the raw samples of a Phase One file.
func (lr *libRaw) phaseOneSubtractBlack() {
	width, data := lr.sizes.rawWidth, &lr.color.phaseOneData
	columns, rows := lr.rawData.ph1Cblack, lr.rawData.ph1Rblack
	each(lr.sizes.rawHeight, func(row int) {
		line := lr.rawData.rawImage[row*width:][:width]
		for col, v := range line {
			n := int(v) - data.tBlack
			if columns != nil && rows != nil {
				n += int(columns[row][b2i(col >= data.splitCol)]) + int(rows[col][b2i(row >= data.splitRow)])
			}
			line[col] = uint16(max(n, 0))
		}
	})
}

// phaseOneBits reads bits from data that consists of 32-bit words.
//
// Parameters:
//   - nbits: the number of bits.
func (lr *libRaw) phaseOneBits(nbits int) uint32 {
	if nbits == 0 {
		return 0
	}
	b := &lr.tls.ph1Bits
	if b.vbits < nbits {
		word := uint32(0xffffffff)
		if w := lr.source.input.next(4); len(w) == 4 {
			word = lr.sget4(w)
		} else if len(w) > 0 {
			var p [4]byte
			copy(p[copy(p[:], w):], "\xff\xff\xff")
			word = lr.sget4(p[:])
		}
		b.bitbuf = b.bitbuf<<32 | uint64(word)
		b.vbits += 32
	}
	c := uint32(b.bitbuf << (64 - uint(b.vbits)) >> (64 - uint(nbits)))
	b.vbits -= nbits
	return c
}

// phaseOneHuff reads one Huffman code from data that consists of 32-bit words.
//
// Parameters:
//   - huff: the Huffman table.
func (lr *libRaw) phaseOneHuff(huff []uint16) int {
	b := &lr.tls.ph1Bits
	n := int(huff[0])
	code := huff[1+lr.phaseOneBits(n)]
	b.vbits += n - int(code>>8)
	return int(code & 0xff)
}

// phaseOneAliases has the other names of the cameras. See aliasOf.
var phaseOneAliases = []string{
	"@H20", "H 20", "@H25", "H 25", "@P20+", "P 20+", "@P20", "P 20", "@P21+", "P 21+", "M18", "@P21", "P 21", "@P25+", "P 25+", "M22",
	"@P25", "P 25", "@P30+", "P 30+", "M31", "@P30", "P 30", "@P40+", "P 40+", "@P40", "P 40", "@P45+", "P 45+", "@P45", "P 45", "@P65+",
	"P 65+", "@P65", "P 65",
}

// p1raw gives a raw sample and true, or zero and false if the position is not on the sensor.
//
// Parameters:
//   - row: the row.
//   - col: the column.
func (lr *libRaw) p1raw(row, col int) (int, bool) {
	if uint(row) < uint(lr.sizes.rawHeight) && uint(col) < uint(lr.sizes.rawWidth) {
		return int(lr.rawData.rawImage[row*lr.sizes.rawWidth+col]), true
	}
	return 0, false
}

// eachQuadrant calls a function for the four parts of the sensor, that have different amplifiers.
//
// Parameters:
//   - f: the function; it gets the numbers of the part and its first and last rows and columns.
func (lr *libRaw) eachQuadrant(f func(qr, qc, row0, row1, col0, col1 int)) {
	p := &lr.color.phaseOneData
	rows, cols := [3]int{0, p.splitRow, lr.sizes.rawHeight}, [3]int{0, p.splitCol, lr.sizes.rawWidth}
	for qr := range 2 {
		for qc := range 2 {
			f(qr, qc, rows[qr], rows[qr+1], cols[qc], cols[qc+1])
		}
	}
}

// readBlackPairs reads the black levels of the two halves of each row or column.
//
// Parameters:
//   - offset: the position in the file, or 0 if the file does not have them.
//   - n: the number of rows or columns.
func (lr *libRaw) readBlackPairs(offset, n int) [][2]int16 {
	pairs := make([][2]int16, n)
	if offset != 0 {
		lr.source.input.seek(int64(offset), 0)
		for i := range pairs {
			pairs[i] = [2]int16{int16(lr.get2()), int16(lr.get2())}
		}
	}
	return pairs
}

// readPhaseOneBlack reads the black levels of the rows and columns if the file has them.
func (lr *libRaw) readPhaseOneBlack() {
	p := &lr.color.phaseOneData
	if p.blackCol != 0 || p.blackRow != 0 {
		lr.rawData.ph1Cblack = lr.readBlackPairs(p.blackCol, lr.sizes.rawHeight)
		lr.rawData.ph1Rblack = lr.readBlackPairs(p.blackRow, lr.sizes.rawWidth)
	}
}

// applyPhaseOneCurve applies the tone curve to the part of the samples that a calibration tag is for.
//
// Parameters:
//   - tag: the tag; an odd number is for the right half of the sensor only.
func (lr *libRaw) applyPhaseOneCurve(tag uint32) {
	lr.applyCurve(0, lr.sizes.rawHeight, int(tag&1)*lr.color.phaseOneData.splitCol, lr.sizes.rawWidth)
}

// The tables of the codes of the Phase One "S" compression.
var (
	iiqBits  = [32]int{9, 8, 0, 7, 6, 6, 5, 5, 1, 1, 1, 1, 4, 4, 4, 4, 3, 3, 3, 3, 3, 3, 3, 3, 2, 2, 2, 2, 2, 2, 2, 2}
	iiqSkip  = [32]int{5, 5, 5, 5, 4, 4, 4, 4, 3, 3, 3, 3, 3, 3, 3, 3, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2}
	iiqExtra = [8]int{1, 2, 3, 4, 0, 0, 0, 0}
)

// peek gives the next bits and keeps the position.
//
// Parameters:
//   - n: the number of bits.
func (s *iiqBitstream) peek(n int) int {
	if n >= s.used {
		var word [4]byte
		s.data = s.data[copy(word[:], s.data):]
		s.bits = s.bits<<32 | uint64(binary.LittleEndian.Uint32(word[:]))
		s.used += 32
	}
	return int(s.bits >> (s.used - n) & (1<<n - 1))
}

// skip moves the position.
//
// Parameters:
//   - n: the number of bits.
func (s *iiqBitstream) skip(n int) { s.used -= n }

// get gives the next bits and moves the position.
//
// Parameters:
//   - n: the number of bits.
func (s *iiqBitstream) get(n int) int {
	v := s.peek(n)
	s.skip(n)
	return v
}

// ljpegCosines has the factors of the inverse cosine transform.

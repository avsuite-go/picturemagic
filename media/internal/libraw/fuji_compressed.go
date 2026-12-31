// Copyright (C) 2016-2019 Alexey Danilchenko
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from fuji_compressed.cpp in LibRaw 0.22.3.

package libraw

import (
	"encoding/binary"
	"math/bits"
)

// The decoder keeps some lines of each color: the lines 0 and 1 of a color come from the previous group of six rows.
const (
	fujiRed   = 0
	fujiGreen = 5
	fujiBlue  = 13
	fujiLines = 18
)

// The numbers of values in the tables of the adaptive code.
const (
	fujiMainGradients  = 41
	fujiExtraGradients = 5
	fujiMinValue       = 0x40
	fujiXTrans         = 16 // The raw type of an X-Trans sensor.
)

// fujiQTable changes the differences of neighbors to a number of a gradient.
type fujiQTable struct {
	levels      []int8 // the level for each difference, from the lowest difference
	rawBits     int
	totalValues int
	maxGrad     int // the largest sum of differences for which the table is correct
	factor      int
	base        int
}

// setLevels fills the table of levels.
//
// Parameters:
//   - limits: the four limits between the levels, and the largest sample.
func (q *fujiQTable) setLevels(limits [5]int) {
	q.levels = make([]int8, 2*limits[4]+1)
	for i := range q.levels {
		d := i - limits[4]
		size := abs(d)
		level := int8(0)
		if size > limits[0] {
			level = 1
			for level < 4 && size >= limits[level] {
				level++
			}
		}
		if d < 0 {
			level = -level
		}
		q.levels[i] = level
	}
}

// log2ceil gives the number of bits for a number of values.
//
// Parameters:
//   - v: the number of values.
func log2ceil(v int) int {
	if v <= 0 {
		return 0
	}
	return max(1, bits.Len(uint(v-1)))
}

// fujiParams has the values that are the same for a complete strip.
type fujiParams struct {
	tables    [4]fujiQTable // The main table, and three tables for smooth areas in files with loss.
	maxBits   int
	maxValue  int
	lineWidth int // the number of samples of one color in a line
}

// setMainTable makes the main table.
//
// Parameters:
//   - base: the largest error of a sample; 0 for no loss.
func (p *fujiParams) setMainTable(base int) {
	limits := [5]int{base, 3*base + 0x12, 5*base + 0x43, 7*base + 0x114, p.maxValue}
	if limits[1] > p.maxValue || limits[1] < base+1 {
		limits[1] = base + 1
	}
	for i := 2; i < 4; i++ {
		if limits[i] < limits[i-1] || limits[i] > p.maxValue {
			limits[i] = limits[i-1]
		}
	}
	q := &p.tables[0]
	q.setLevels(limits)
	q.base, q.maxGrad, q.factor = base, 0, 9
	q.totalValues = (p.maxValue+2*base)/(2*base+1) + 1
	q.rawBits = log2ceil(q.totalValues)
	p.maxBits = 4 * log2ceil(p.maxValue+1)
}

// newFujiParams makes the tables for a file.
func (lr *libRaw) newFujiParams() *fujiParams {
	u := &lr.unpacker
	p := &fujiParams{maxValue: 1<<u.fujiBits - 1, lineWidth: u.fujiBlockWidth >> 1}
	if u.fujiRawType == fujiXTrans {
		p.lineWidth = u.fujiBlockWidth * 2 / 3
	}
	if u.fujiLossless != 0 {
		p.setMainTable(0)
		return p
	}
	p.tables[0].base = -1
	for base := range 3 {
		limits := [5]int{base, base + 1, 0, 0, p.maxValue}
		for i, v := range [3]int{0x12 + 3*base, 0x43 + 5*base, 0x114 + 7*base} {
			if p.maxValue >= v {
				limits[i+1] = v
			} else if i > 0 {
				limits[i+1] = limits[i]
			}
		}
		q := &p.tables[base+1]
		q.setLevels(limits)
		q.base, q.maxGrad, q.factor = base, 5+base, 3
		q.totalValues = (p.maxValue+2*base)/(2*base+1) + 1
		q.rawBits = log2ceil(q.totalValues)
	}
	return p
}

// fujiGradient has the sum of the differences and their number, that give the length of the next code.
type fujiGradient struct{ sum, count int }

// fujiGradients has the state of the adaptive code for the even or odd samples of two lines.
type fujiGradients struct {
	main  [fujiMainGradients]fujiGradient
	extra [3][fujiExtraGradients]fujiGradient
}

// resetFujiGradients sets the start values for a table.
//
// Parameters:
//   - to: the state.
//   - q: the table.
func resetFujiGradients(to []fujiGradient, q *fujiQTable) {
	for i := range to {
		to[i] = fujiGradient{max(2, (q.totalValues+32)>>6), 1}
	}
}

// fujiBlock decodes one vertical strip of the picture.
type fujiBlock struct {
	*fujiParams
	data      []byte
	buffer    uint64 // The next bits, from the highest one.
	available int    // The number of bits in the buffer.
	missing   int    // The number of bytes that the decoder used behind the end of the data.
	even, odd [3]fujiGradients
	stride    int
	lines     []uint16 // The lines of all colors. Each line has one more sample on each side.
	errors    int
}

// line gives the index of the first sample of a line.
//
// Parameters:
//   - n: the number of the line.
func (b *fujiBlock) line(n int) int { return n*b.stride + 1 }

// read gives the next bits.
//
// Parameters:
//   - n: the number of bits.
func (b *fujiBlock) read(n int) int {
	if b.available < n {
		b.fill()
	}
	v := int(b.buffer >> (64 - n))
	b.buffer <<= n
	b.available -= n
	return v
}

// zeros gives the number of zero bits in front of the next one bit, and reads all of them.
func (b *fujiBlock) zeros() int {
	count := 0
	for b.buffer == 0 {
		count += b.available
		b.available = 0
		b.fill()
	}
	n := bits.LeadingZeros64(b.buffer)
	b.buffer = b.buffer << n << 1
	b.available -= n + 1
	return count + n
}

// code reads the difference of a sample from its prediction, and changes the state of the adaptive code.
//
// Parameters:
//   - q: the table.
//   - g: the state for the gradient.
func (b *fujiBlock) code(q *fujiQTable, g *fujiGradient) int {
	v := b.zeros()
	if v < b.maxBits-q.rawBits-1 {
		n := 0
		if g.count < g.sum {
			for n = 1; n <= 14 && g.count<<n < g.sum; n++ {
			}
		}
		v = v<<n + b.read(n)
	} else {
		v = b.read(q.rawBits) + 1
	}
	if v >= q.totalValues {
		b.errors++
	}
	if v&1 != 0 {
		v = -1 - v/2
	} else {
		v /= 2
	}
	g.sum += abs(v)
	if g.count == fujiMinValue {
		g.sum >>= 1
		g.count >>= 1
	}
	g.count++
	return v
}

// sample decodes one sample.
//
// Parameters:
//   - at: the index of the sample.
//   - predicted: the prediction.
//   - smooth: the sum of the differences of the neighbors, that selects the table.
//   - d1, d2: the differences that select the gradient.
//   - grads: the state of the adaptive code.
func (b *fujiBlock) sample(at, predicted, smooth, d1, d2 int, grads *fujiGradients) {
	q, states := &b.tables[0], grads.main[:]
	for i := 1; i <= b.tables[0].base && i < 4; i++ {
		if smooth <= b.tables[i].maxGrad {
			q, states = &b.tables[i], grads.extra[i-1][:]
			break
		}
	}
	gradient := q.factor*int(q.levels[b.maxValue+d1]) + int(q.levels[b.maxValue+d2])
	step := 2*q.base + 1
	diff := b.code(q, &states[abs(gradient)]) * step
	if gradient < 0 {
		diff = -diff
	}
	v := predicted + diff
	if v < -q.base {
		v += q.totalValues * step
	} else if v > q.base+b.maxValue {
		v -= q.totalValues * step
	}
	b.lines[at] = uint16(max(0, min(v, b.maxValue)))
}

// decodeEven gives the value of an even sample from the samples in the two lines above.
//
// Parameters:
//   - at: the index of the sample.
//   - grads: the state of the adaptive code, or nil if the file does not have the sample.
func (b *fujiBlock) decodeEven(at int, grads *fujiGradients) {
	above := b.lines[at-b.stride-1:][:3]
	left, up, right, far := int(above[0]), int(above[1]), int(above[2]), int(b.lines[at-2*b.stride])
	dLeft, dFar, dRight := abs(left-up), abs(far-up), abs(right-up)
	v := 2 * up
	switch {
	case dLeft > dFar && dLeft > dRight:
		v += far + right
	case dRight > dLeft && dRight > dFar:
		v += far + left
	default:
		v += right + left
	}
	if grads == nil {
		b.lines[at] = uint16(v >> 2)
		return
	}
	b.sample(at, v>>2, dFar+dLeft, up-far, left-up, grads)
}

// decodeOdd decodes an odd sample, that has even samples on its two sides.
//
// Parameters:
//   - at: the index of the sample.
//   - grads: the state of the adaptive code.
func (b *fujiBlock) decodeOdd(at int, grads *fujiGradients) {
	above, line := b.lines[at-b.stride-1:][:3], b.lines[at-1:][:3]
	left, up, right := int(above[0]), int(above[1]), int(above[2])
	before, after := int(line[0]), int(line[2])
	v := (before + after) >> 1
	if up > left && up > right || up < left && up < right {
		v = (after + before + 2*up) >> 2
	}
	b.sample(at, v, abs(up-left)+abs(left-before), up-left, left-before, grads)
}

// fujiPass has two lines whose samples alternate in the data.
//
// The two flags of a line tell if the file has the even samples at the multiples of four, and the others.
type fujiPass struct {
	line [2]int
	has  [2][2]bool
}

// fujiXTransPasses has the order of the lines for X-Trans sensors. The first line is red or green in each pass.
var fujiXTransPasses = [6]fujiPass{
	{[2]int{fujiRed + 2, fujiGreen + 2}, [2][2]bool{{false, false}, {true, true}}},
	{[2]int{fujiGreen + 3, fujiBlue + 2}, [2][2]bool{{true, true}, {false, false}}},
	{[2]int{fujiRed + 3, fujiGreen + 4}, [2][2]bool{{false, true}, {false, false}}},
	{[2]int{fujiGreen + 5, fujiBlue + 3}, [2][2]bool{{true, true}, {true, false}}},
	{[2]int{fujiRed + 4, fujiGreen + 6}, [2][2]bool{{true, false}, {true, true}}},
	{[2]int{fujiGreen + 7, fujiBlue + 4}, [2][2]bool{{false, false}, {false, true}}},
}

// extend copies the first and last sample of the line above to the sides of the lines of one color.
//
// Parameters:
//   - first: the first line.
//   - count: the number of lines.
func (b *fujiBlock) extend(first, count int) {
	for n := first; n < first+count; n++ {
		at := b.line(n)
		b.lines[at-1] = b.lines[at-b.stride]
		b.lines[at+b.lineWidth] = b.lines[at-b.stride+b.lineWidth-1]
	}
}

// decode decodes six rows of the picture.
//
// Parameters:
//   - bayer: true if the sensor has a Bayer pattern; then the file has all samples.
func (b *fujiBlock) decode(bayer bool) {
	for i := range fujiXTransPasses {
		pass := &fujiXTransPasses[i]
		even, odd := &b.even[i%3], &b.odd[i%3]
		starts := [2]int{b.line(pass.line[0]), b.line(pass.line[1])}
		// The odd samples follow the even ones with a distance of four pairs.
		for pos, next := 0, 1; pos < b.lineWidth || next < b.lineWidth; {
			if pos < b.lineWidth {
				for k, start := range starts {
					grads := even
					if !bayer && !pass.has[k][pos>>1&1] {
						grads = nil
					}
					b.decodeEven(start+pos, grads)
				}
				pos += 2
			}
			if pos > 8 {
				b.decodeOdd(starts[0]+next, odd)
				b.decodeOdd(starts[1]+next, odd)
				next += 2
			}
		}
		if i&1 == 0 {
			b.extend(fujiRed+2, 3)
		} else {
			b.extend(fujiBlue+2, 3)
		}
		b.extend(fujiGreen+2, 6)
	}
	if b.missing*8-b.available >= 8 { // One byte behind the end is permitted.
		panic(errEnd)
	}
}

// advance moves the last two lines of each color to the top, and clears the others.
func (b *fujiBlock) advance() {
	for _, c := range [3][2]int{{fujiRed, 3}, {fujiGreen, 6}, {fujiBlue, 3}} {
		first, count := c[0], c[1]
		copy(b.lines[first*b.stride:][:2*b.stride], b.lines[(first+count)*b.stride:])
		clear(b.lines[(first+2)*b.stride:][:count*b.stride])
		b.extend(first+2, 1)
	}
}

// decodeFujiStrip decodes one vertical strip. It gives the number of wrong samples.
//
// Parameters:
//   - common: the tables of the file.
//   - block: the number of the strip.
//   - data: the data of the strip.
//   - bases: for a file with loss, the largest error for each group of six rows.
func (lr *libRaw) decodeFujiStrip(common *fujiParams, block int, data, bases []byte) int {
	params := *common
	b := &fujiBlock{fujiParams: &params, data: data, stride: common.lineWidth + 2}
	b.lines = make([]uint16, fujiLines*b.stride)
	setMain := func() {
		for c := range 3 {
			resetFujiGradients(b.even[c].main[:], &params.tables[0])
			resetFujiGradients(b.odd[c].main[:], &params.tables[0])
		}
	}
	if bases == nil {
		setMain()
	}
	for c := range 3 {
		for k := range 3 {
			resetFujiGradients(b.even[c].extra[k][:], &params.tables[k+1])
			resetFujiGradients(b.odd[c].extra[k][:], &params.tables[k+1])
		}
	}
	u := &lr.unpacker
	width := min(u.fujiBlockWidth, lr.sizes.rawWidth-u.fujiBlockWidth*block)
	xtrans := u.fujiRawType == fujiXTrans
	for group := range u.fujiTotalLines {
		if bases != nil && int(bases[group]) != params.tables[0].base {
			params.setMainTable(int(bases[group]))
			setMain()
		}
		b.decode(!xtrans)
		for row := range 6 {
			at := (group*6+row)*lr.sizes.rawWidth + u.fujiBlockWidth*block
			b.copyRow(lr.rawData.rawImage[at:][:width], row, xtrans, func(col int) int {
				if xtrans {
					return int(lr.id.xtransAbs[row][col])
				}
				return lr.fc(row&1, col&1)
			})
		}
		b.advance()
	}
	return b.errors
}

// copyRow puts the samples of the three colors in the order of the sensor.
//
// Parameters:
//   - to: the row of the raw data.
//   - row: the number of the row in its group.
//   - xtrans: true for an X-Trans sensor.
//   - color: gives the color of the first six columns.
func (b *fujiBlock) copyRow(to []uint16, row int, xtrans bool, color func(col int) int) {
	var starts [6]int
	for col := range starts {
		switch color(col) {
		case 0:
			starts[col] = b.line(fujiRed + 2 + row>>1)
		case 2:
			starts[col] = b.line(fujiBlue + 2 + row>>1)
		default:
			starts[col] = b.line(fujiGreen + 2 + row)
		}
	}
	for col := range to {
		index := col >> 1
		if xtrans {
			index = col*2/3&^1 | col%3&1 + col%3>>1
		}
		to[col] = b.lines[starts[col%6]+index]
	}
}

// fujiCompressedLoadRaw decodes the compressed files of Fujifilm cameras.
//
// The picture consists of vertical strips that do not depend on each other. A file with loss has a table with the
// largest error for each six rows of each strip.
func (lr *libRaw) fujiCompressedLoadRaw() {
	u := &lr.unpacker
	params := lr.newFujiParams()
	in := lr.source.input
	in.seek(u.dataOffset, 0)
	sizes := make([]int64, u.fujiTotalBlocks)
	for i := range sizes {
		var b [4]byte
		if in.read(b[:]) != 4 {
			panic(errEnd)
		}
		sizes[i] = int64(binary.BigEndian.Uint32(b[:]))
	}
	offset := u.dataOffset + int64((4*u.fujiTotalBlocks+15)&^15)
	var bases []byte
	step := (u.fujiTotalLines + 15) &^ 15
	if u.fujiLossless == 0 {
		bases = make([]byte, u.fujiTotalBlocks*step)
		in.seek(offset, 0)
		in.read(bases)
		offset += int64(len(bases))
	}
	parts := make([][]byte, len(sizes))
	for i, size := range sizes {
		start := min(offset, in.size())
		parts[i] = in.data[start:min(start+size, in.size())]
		offset += size
	}
	each(len(sizes), func(i int) {
		var own []byte
		if bases != nil {
			own = bases[i*step:]
		}
		lr.decodeFujiStrip(params, i, parts[i], own)
	})
}

// parseFujiCompressedHeader reads the header of the compressed data, and selects its decoder if the header is correct.
func (lr *libRaw) parseFujiCompressedHeader() {
	lr.source.input.seek(lr.unpacker.dataOffset, 0)
	h := lr.source.input.next(16)
	if len(h) != 16 {
		return
	}
	number := func(at int) int { return int(binary.BigEndian.Uint16(h[at:])) }
	lossless, rawType, depth := int(h[2]), int(h[3]), int(h[4])
	height, roundedWidth, width, block := number(5), number(7), number(9), number(11)
	blocks, groups := int(h[13]), number(14)
	if number(0) != 0x4953 || lossless > 1 || rawType != fujiXTrans && rawType != 0 || depth != 12 && depth != 14 && depth != 16 {
		return
	}
	if height > 0x4002 || height < 6 || height%6 != 0 || width > 0x4200 || width < 0x300 || width%24 != 0 {
		return
	}
	if block != 0x300 || roundedWidth > 0x4200 || roundedWidth < block || roundedWidth%block != 0 || roundedWidth < width || roundedWidth-width >= block {
		return
	}
	if blocks > 0x10 || blocks == 0 || blocks != roundedWidth/block || groups > 0xaab || groups != height/6 {
		return
	}
	u := &lr.unpacker
	u.fujiTotalLines, u.fujiTotalBlocks, u.fujiBlockWidth = groups, blocks, block
	u.fujiBits, u.fujiRawType, u.fujiLossless = depth, rawType, lossless
	lr.sizes.rawWidth, lr.sizes.rawHeight = width, height
	u.dataOffset += 16
	lr.loadRaw = loadFujiCompressed
}

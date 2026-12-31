// Copyright (C) 2018-2019 Alexey Danilchenko
// Copyright (C) 2019 Alex Tutubalin, LibRaw LLC
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from crx.cpp in LibRaw 0.22.3.

package libraw

import "math/bits"

// crxBits reads the bits of compressed data of a CR3 file.
type crxBits struct {
	data  []byte
	pos   int
	value uint64 // the next bits, from the highest bit
	count int    // the number of bits in value
}

// get reads bits. It gives zeros behind the end of the data.
//
// Parameters:
//   - n: the number of bits, at most 32.
func (b *crxBits) get(n int) uint32 {
	if b.count < n {
		b.fill()
	}
	v := uint32(b.value >> (64 - n))
	b.value <<= n
	b.count = max(0, b.count-n)
	return v
}

// zeros counts the zeros up to the next one, and reads them and the one.
func (b *crxBits) zeros() int {
	skipped := 0
	for b.value == 0 {
		if b.pos >= len(b.data) {
			panic(errCorrupt)
		}
		skipped += b.count
		b.count = 0
		b.fill()
	}
	n := bits.LeadingZeros64(b.value)
	b.value <<= n + 1
	b.count -= n + 1
	return skipped + n
}

// code reads a number in Golomb code.
//
// Parameters:
//   - k: the number of low bits.
//   - limit: the number of zeros that shows a number without compression.
//   - size: the number of bits of such a number.
func (b *crxBits) code(k int32, limit, size int) uint32 {
	n := b.zeros()
	if n >= limit {
		return b.get(size)
	}
	return b.get(int(k)) | uint32(n)<<k
}

// crxSigned gives the signed number of a code.
//
// Parameters:
//   - code: the code. Its lowest bit is the sign.
func crxSigned(code uint32) int32 { return -int32(code&1) ^ int32(code>>1) }

// crxNextK adapts the number of low bits to the last number.
//
// Parameters:
//   - k: the number of low bits up to now.
//   - code: the last number.
//   - limit: the largest result.
func crxNextK(k int32, code uint32, limit int32) int32 {
	next, high := k, int32(code)>>k
	if int32(code) < 1<<k>>1 {
		next--
	}
	if high > 2 {
		next++
	}
	if high > 5 {
		next++
	}
	return min(next, limit)
}

// crxNoLimit is a limit for crxNextK that has no effect.
const crxNoLimit = 1 << 30

// crxPredict estimates a value from its neighbors: the median of the two and their gradient.
//
// Parameters:
//   - left, top, corner: the neighbors.
func crxPredict(left, top, corner int32) int32 {
	return max(min(left, top), min(max(left, top), left+top-corner))
}

// crxBand decodes the coefficients of one frequency band of a plane.
type crxBand struct {
	bits          crxBits
	width, height int
	predicted     bool  // true if the data has the differences from the neighbors
	rounding      int32 // half of the step between two values, or 0
	adaptive      bool  // true if the quantization parameter can change in each row
	param         int32 // the quantization parameter
	paramK        int32 // the number of low bits of its changes

	// The quantization with tables.
	stepBase                 int32
	stepFactor               uint32
	left, right, top, bottom int // the parts of the band that belong to the neighbors
	shift                    int

	out    []int32    // the last row
	lines  [2][]int32 // two rows, with one more value at each side
	params []int32    // the number of low bits in the row before, for data without prediction
	line   int        // the number of rows up to now
	run    int        // the state of the run lengths
	k      int32      // the number of low bits
}

// crxRunBits has the number of bits of a part of a run length for each state.
var crxRunBits = [32]uint8{
	0, 0, 0, 0, 1, 1, 1, 1, 2, 2, 2, 2, 3, 3, 3, 3, 4, 4, 5, 5, 6, 6, 7, 7, 8, 9, 10, 11, 12, 13, 14, 15,
}

// prepare makes the buffers.
func (d *crxBand) prepare() {
	d.out = make([]int32, d.width)
	d.lines = [2][]int32{make([]int32, d.width+2), make([]int32, d.width+2)}
	if !d.predicted {
		d.params = make([]int32, d.width+1)
	}
}

// symbol reads a number of the band.
func (d *crxBand) symbol() uint32 { return d.bits.code(d.k, 41, 21) }

// readRun reads the number of equal values.
//
// Parameters:
//   - limit: the largest permitted number.
func (d *crxBand) readRun(limit int) int {
	if d.bits.get(1) == 0 {
		return 0
	}
	n := 1
	for d.bits.get(1) != 0 {
		if n += 1 << crxRunBits[d.run]; n > limit {
			return limit
		}
		d.run = min(d.run+1, 31)
		if n == limit {
			return n
		}
	}
	if n < limit {
		n += int(d.bits.get(int(crxRunBits[d.run])))
		d.run = max(d.run-1, 0)
	}
	if n > limit {
		panic(errCorrupt)
	}
	return n
}

// repeat reads a run length, and copies a value.
//
// Parameters:
//   - line: the row.
//   - i: the index of the value. The function gives the index of its last copy.
func (d *crxBand) repeat(line []int32, i int) int {
	n := d.readRun(d.width - i)
	v := line[i]
	for j := range line[i+1:][:n] {
		line[i+1+j] = v
	}
	return i + n
}

// decodeLine decodes the next row to out.
func (d *crxBand) decodeLine() {
	if d.line >= d.height {
		panic(errCorrupt)
	}
	top, line := d.lines[d.line&1], d.lines[1-d.line&1]
	first := d.line == 0
	switch {
	case !d.predicted && first:
		d.firstPlainLine(line)
	case !d.predicted:
		d.plainLine(top, line)
	case first:
		d.firstLine(line)
	case d.rounding == 0:
		d.nextLine(top, line)
	default:
		d.roundedLine(top, line)
	}
	d.line++
	copy(d.out, line[1:])
}

// firstLine decodes the first row of data with prediction.
//
// Parameters:
//   - line: the row.
func (d *crxBand) firstLine(line []int32) {
	line[0] = 0
	i := 0
	// read reads the difference from a value.
	read := func(from int32) {
		code := d.symbol()
		v := crxSigned(code)
		if d.rounding != 0 {
			v = d.rounding*2*v + v>>31
		}
		line[i+1] = from + v
		d.k = crxNextK(d.k, code, 15)
		i++
	}
	for i < d.width-1 {
		from := line[i]
		if abs(from) <= d.rounding {
			if i = d.repeat(line, i); i >= d.width {
				break
			}
			from = 0
		}
		read(from)
	}
	if i == d.width-1 {
		read(pick(d.rounding == 0, line[i], 0))
	}
	line[d.width+1] = line[d.width] + 1
}

// nextLine decodes a row of data with prediction and without rounding.
//
// Parameters:
//   - top: the row above.
//   - line: the row.
func (d *crxBand) nextLine(top, line []int32) {
	last := d.width - 1
	top, line = top[:d.width+2], line[:d.width+2]
	line[0] = top[1]
	for i := 0; i <= last; i++ {
		left, above := line[i], top[i+1]
		if i < last && left == above && left == top[i+2] {
			if i = d.repeat(line, i); i > last {
				break
			}
			above = top[i+1]
		} else {
			above = crxPredict(left, above, top[i])
		}
		code := d.symbol()
		line[i+1] = above + crxSigned(code)
		if i < last {
			code = (code + uint32(abs(top[i+2]-top[i+1]))<<1) >> 1
		}
		d.k = crxNextK(d.k, code, 15)
	}
	line[d.width+1] = line[d.width] + 1
}

// roundedLine decodes a row of data with prediction and rounding.
//
// Parameters:
//   - top: the row above.
//   - line: the row.
func (d *crxBand) roundedLine(top, line []int32) {
	last, half, shift := d.width-1, d.rounding, bits.Len32(uint32(d.rounding))
	top[0], line[0] = top[1], top[1]
	changed := false // True if the values above change here.
	for i := 0; i <= last; i++ {
		v, run := top[i+1], false
		if i < last {
			if abs(top[i+2]-v) > half {
				changed = true
			} else {
				run = !changed && abs(top[i]-line[i]) <= half
				changed = false
			}
		}
		if run {
			if i = d.repeat(line, i); i > last {
				break
			}
			v = top[i+1]
			changed = i < last && abs(top[i+2]-v) > half
		} else {
			v = crxPredict(line[i], v, top[i])
		}
		code := d.symbol()
		s := crxSigned(code)
		line[i+1] = half*2*s + s>>31 + v
		if i < last {
			step := top[i+2] - top[i+1]
			if step > 0 {
				step = (step + half - 1) >> shift
			} else {
				step = (half - step) >> shift
			}
			code = (code + 2*uint32(step)) >> 1
		}
		d.k = crxNextK(d.k, code, 15)
	}
	line[d.width+1] = line[d.width] + 1
}

// firstPlainLine decodes the first row of data without prediction.
//
// Parameters:
//   - line: the row.
func (d *crxBand) firstPlainLine(line []int32) {
	line[0] = 0
	for i := 0; i < d.width; i++ {
		skip := uint32(0) // The value 0 is not possible after a run.
		if i < d.width-1 && line[i] == 0 {
			end := d.repeat(line, i)
			clear(d.params[i:end])
			if i = end; i >= d.width {
				break
			}
			skip = 1
		}
		code := d.symbol()
		line[i+1] = crxSigned(code + skip)
		d.k = crxNextK(d.k, code, 15)
		d.params[i] = d.k
	}
	line[d.width+1] = 0
}

// plainLine decodes a row of data without prediction.
//
// Parameters:
//   - top: the row above.
//   - line: the row.
func (d *crxBand) plainLine(top, line []int32) {
	last := d.width - 1
	top, line = top[:d.width+2], line[:d.width+2]
	for i := 0; i <= last; i++ {
		skip := uint32(0) // The value 0 is not possible after a run.
		if i < last && top[i+2]|top[i+1]|line[i] == 0 {
			end := d.repeat(line, i)
			clear(d.params[i:end])
			if i = end; i > last {
				break
			}
			skip = 1
		}
		code := d.symbol()
		line[i+1] = crxSigned(code + skip)
		d.k = crxNextK(d.k, code, crxNoLimit)
		if i < last && d.params[i+1]-d.k > 1 {
			d.k++
		} else {
			d.k = min(d.k, 15)
		}
		d.params[i] = d.k
	}
}

// decode decodes the next row to out, and multiplies it by the quantization step.
//
// Parameters:
//   - table: the quantization steps, or nil.
func (d *crxBand) decode(table *crxStepTable) {
	if len(d.bits.data) == 0 {
		return
	}
	if d.adaptive && table == nil {
		code := d.bits.code(d.paramK, 23, 8)
		d.param += crxSigned(code)
		if d.paramK = crxNextK(d.paramK, code, crxNoLimit); d.paramK > 7 {
			panic(errCorrupt)
		}
	}
	d.decodeLine()
	if table != nil {
		d.multiply(table)
	} else if step := int32(crxStep(d.param)); step != 1 {
		for i := range d.out {
			d.out[i] *= step
		}
	}
}

// multiply multiplies the row by the steps of a table.
//
// Parameters:
//   - table: the quantization steps.
func (d *crxBand) multiply(table *crxStepTable) {
	row := d.line - 1
	switch {
	case row < d.top:
		row = 0
	case row < d.height-d.bottom:
		row -= d.bottom
	default:
		row = d.height - d.bottom - d.top - 1
	}
	steps := table.steps[table.width*row:]
	last, step, end := -1, int32(0), d.width-d.right-d.left-1
	for i := range d.out {
		if col := max(0, min(i-d.left, end)) >> d.shift; col != last {
			last = col
			step = max(1, min(d.stepBase+int32(steps[col]*d.stepFactor>>3), 0x168000))
		}
		d.out[i] *= step
	}
}

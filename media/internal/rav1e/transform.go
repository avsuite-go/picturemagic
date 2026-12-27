// Copyright (c) 2017-2023, The rav1e contributors. All rights reserved
// Copyright 2026 The PictureMagic authors
//
// This source code is subject to the terms of the BSD 2 Clause License. It is in the file LICENSE of this directory.

// Changed: ported to Go from transform/forward.rs, transform/inverse.rs and transform/mod.rs in rav1e 0.8.0.

package rav1e

import "math/bits"

// kind is the kind of a transform. The bits tell which directions use the sine transform. The other ones use the cosine transform.
type kind uint8

// These are the kinds of the transforms.
const (
	sineColumns kind = 1 << iota
	sineRows
)

// shape is the size of a block.
type shape struct {
	w, h uint8 // The logarithms of the width and the height.
}

// width returns the width in samples.
func (s shape) width() int { return 1 << s.w }

// height returns the height in samples.
func (s shape) height() int { return 1 << s.h }

// coded returns the part of a transform that the file can keep. The largest one has 32 × 32 coefficients.
func (s shape) coded() shape { return shape{min(s.w, 5), min(s.h, 5)} }

// mean returns the class of a transform for the tables of probabilities, from 0 to 4.
func (s shape) mean() int {
	return int(min(s.w, s.h)+max(s.w, s.h)+1)>>1 - 2
}

// maxSide is the largest side of a transform.
const maxSide = 64

// transformer has the memory for a transform in two directions.
type transformer struct {
	block [maxSide * maxSide]int32
	line  [maxSide]int32
	other [maxSide]int32
}

// shiftSet has the shifts of a transform: to the left before the columns, to the right after the columns, and to the right after
// the rows. A negative number shifts to the opposite side.
type shiftSet [3]int8

// forwardShifts has the shifts of the transforms. The indexes are the class of the size and the bit depth (8, 10 and 12).
var forwardShifts = [4][3]shiftSet{
	{{3, 0, 0}, {2, 0, -1}, {0, 0, -3}},
	{{4, 1, 0}, {2, 0, -1}, {0, 0, -3}},
	{{4, 2, 0}, {2, 0, 0}, {0, 0, -2}},
	{{4, 1, 2}, {2, 0, 1}, {0, 0, -1}},
}

// shiftsOf returns the shifts of a transform.
//
// Parameters:
//   - size: the size of the transform.
//   - depth: the bit depth.
func shiftsOf(size shape, depth int) shiftSet {
	class := max(size.w, size.h, 4) - 3
	if size.w == 2 && size.h == 2 {
		class = 0
	}
	return forwardShifts[class][(depth-8)/2]
}

// shiftLine shifts values.
//
// Parameters:
//   - v: the values.
//   - right: the number of bits. It is negative for a shift to the left.
func shiftLine(v []int32, right int8) {
	if right > 0 {
		round := int32(1) << (right - 1)
		for i := range v {
			v[i] = (v[i] + round) >> (right & 31)
		}
	} else if right < 0 {
		for i := range v {
			v[i] <<= -right & 31
		}
	}
}

// forwardLine does a transform in one direction.
//
// Parameters:
//   - size: the logarithm of the number of values.
//   - sine: use the sine transform.
//
// The values are in t.line, and the results are there too.
func (t *transformer) forwardLine(size uint8, sine bool) {
	v, out := &t.line, &t.other
	switch {
	case size == 2 && sine:
		forwardSine4((*[4]int32)(v[:]))
		return
	case size == 2:
		cosine4(v[0], v[1], v[2], v[3], (*[4]int32)(out[:]))
	case size == 3 && sine:
		sine8(v[0], v[1], v[2], v[3], v[4], v[5], v[6], v[7], (*[8]int32)(out[:]))
	case size == 3:
		cosine8(v[0], v[1], v[2], v[3], v[4], v[5], v[6], v[7], (*[8]int32)(out[:]))
	case size == 4 && sine:
		sine16(v[0], v[1], v[2], v[3], v[4], v[5], v[6], v[7],
			v[8], v[9], v[10], v[11], v[12], v[13], v[14], v[15], (*[16]int32)(out[:]))
	case size == 4:
		cosine16(v[0], v[1], v[2], v[3], v[4], v[5], v[6], v[7],
			v[8], v[9], v[10], v[11], v[12], v[13], v[14], v[15], (*[16]int32)(out[:]))
	case size == 5:
		cosine32(v[0], v[1], v[2], v[3], v[4], v[5], v[6], v[7],
			v[8], v[9], v[10], v[11], v[12], v[13], v[14], v[15],
			v[16], v[17], v[18], v[19], v[20], v[21], v[22], v[23],
			v[24], v[25], v[26], v[27], v[28], v[29], v[30], v[31], (*[32]int32)(out[:]))
	default:
		cosine64(v, out)
	}
	unmix(v[:1<<size], out)
}

// unmix puts values in the order that has the bits of their indexes in the opposite order.
//
// Parameters:
//   - to: the memory for the result.
//   - from: the values.
func unmix(to []int32, from *[maxSide]int32) {
	shift := bits.LeadingZeros8(uint8(len(to) - 1))
	for i := range to {
		to[i] = from[bits.Reverse8(uint8(i))>>shift&(maxSide-1)]
	}
}

// forward does a transform of differences.
//
// Parameters:
//   - in: the differences, in rows without gaps.
//   - out: the memory for the coefficients that the file can keep, in columns.
//   - size: the size of the block.
//   - kind: the kind of the transform.
//   - depth: the bit depth.
func (t *transformer) forward(in []int16, out []int32, size shape, kind kind, depth int) {
	shifts := shiftsOf(size, depth)
	width, height := size.width(), size.height()
	coded := size.coded()
	rows := coded.height()
	for x := range width {
		column := t.line[:height]
		for y := range column {
			column[y] = int32(in[y<<size.w+x]) << (shifts[0] & 31)
		}
		t.forwardLine(size.h, kind&sineColumns != 0)
		shiftLine(column[:rows], shifts[1])
		for y, v := range column[:rows] {
			t.block[y<<size.w+x] = v
		}
	}
	for y := range rows {
		copy(t.line[:width], t.block[y<<size.w:])
		t.forwardLine(size.w, kind&sineRows != 0)
		row := t.line[:coded.width()]
		shiftLine(row, shifts[2])
		for x, v := range row {
			if depth == 8 {
				v = int32(int16(v))
			}
			out[x<<coded.h+y] = v
		}
	}
}

// inverseLine does an inverse transform in one direction.
//
// Parameters:
//   - size: the logarithm of the number of values.
//   - sine: use the sine transform.
//   - limit: the largest result of a step.
//
// The values are in t.line. The function returns the results.
func (t *transformer) inverseLine(size uint8, sine bool, limit int32) *[maxSide]int32 {
	v := &t.line
	if sine {
		switch size {
		case 2:
			restoreSine4((*[4]int32)(v[:]))
		case 3:
			restoreSine8((*[8]int32)(v[:]), limit)
		default:
			restoreSine16((*[16]int32)(v[:]), limit)
		}
		return v
	}
	out := &t.other
	unmix(out[:1<<size], v)
	switch size {
	case 2:
		restoreCosine4((*[4]int32)(out[:]), limit)
	case 3:
		restoreCosine8((*[8]int32)(out[:]), limit)
	case 4:
		restoreCosine16((*[16]int32)(out[:]), limit)
	case 5:
		restoreCosine32((*[32]int32)(out[:]), limit)
	default:
		restoreCosine64(out, limit)
	}
	return out
}

// inverseAdd does an inverse transform, and adds the differences to samples.
//
// Parameters:
//   - in: the coefficients, in columns.
//   - to: the samples.
//   - stride: the distance between two rows of samples.
//   - size: the size of the block.
//   - kind: the kind of the transform.
//   - depth: the bit depth.
func (t *transformer) inverseAdd(in []int32, to []uint16, stride int, size shape, kind kind, depth int) {
	coded := size.coded()
	width, height := size.width(), size.height()
	rows := 0 // The number of rows that can have values.
	limit := int32(1)<<(depth+7) - 1
	for y := range coded.height() {
		var any int32
		clear(t.line[coded.width():width])
		for x := range coded.width() {
			v := in[x<<coded.h+y]
			any |= v
			if (size.w^size.h)&1 != 0 {
				v = (v*2896 + 2048) >> 12
			}
			t.line[x] = limited(v, limit)
		}
		row := t.block[y<<size.w:][:width]
		if any == 0 {
			clear(row)
			continue
		}
		rows = y + 1
		copy(row, t.inverseLine(size.w, kind&sineRows != 0, limit)[:])
	}

	most := uint8(2) // The largest shift
	if size.w != size.h {
		most = 1
	}
	shift := min(size.w-2, size.h-2, most)
	round := int32(1) << shift >> 1
	limit = int32(1)<<(max(depth+6, 16)-1) - 1
	largest := int32(1)<<depth - 1
	for x := range width {
		for y := range rows {
			t.line[y] = limited((t.block[y<<size.w+x]+round)>>shift, limit)
		}
		clear(t.line[rows:height])
		for y, v := range t.inverseLine(size.h, kind&sineColumns != 0, limit)[:height] {
			at := &to[y*stride+x]
			*at = uint16(max(min(int32(*at)+(v+8)>>4, largest), 0))
		}
	}
}

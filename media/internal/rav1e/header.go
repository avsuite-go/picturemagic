// Copyright (c) 2017-2023, The rav1e contributors. All rights reserved
// Copyright 2026 The PictureMagic authors
//
// This source code is subject to the terms of the BSD 2 Clause License. It is in the file LICENSE of this directory.

// Changed: ported to Go from header.rs, encoder.rs and deblock.rs in rav1e 0.8.0.

package rav1e

import (
	"math"
	"math/bits"
)

// These are the types of the units of a file.
const (
	unitSequence  = 1
	unitDelimiter = 2
	unitFrame     = 6
)

// Unknown is the number for a property of the colors that the file does not have.
const Unknown = 2

// bitWriter writes numbers with any number of bits.
type bitWriter struct {
	bytes []byte
	free  int // The number of bits in the last byte that are not in use.
}

// write adds a number.
//
// Parameters:
//   - v: the number.
//   - count: the number of bits.
func (w *bitWriter) write(v, count int) {
	for i := count - 1; i >= 0; i-- {
		if w.free == 0 {
			w.bytes, w.free = append(w.bytes, 0), 8
		}
		w.free--
		w.bytes[len(w.bytes)-1] |= byte(v>>i&1) << w.free
	}
}

// flag adds a bit.
//
// Parameters:
//   - v: the bit.
func (w *bitWriter) flag(v bool) {
	if v {
		w.write(1, 1)
	} else {
		w.write(0, 1)
	}
}

// signed adds a flag for a number that is not 0, and then the number.
//
// Parameters:
//   - v: the number.
//   - count: the number of bits.
func (w *bitWriter) signed(v, count int) {
	w.flag(v != 0)
	if v != 0 {
		w.write(v, count)
	}
}

// uniform adds a number that has a known limit.
//
// Parameters:
//   - v: the number.
//   - limit: the number of possible values.
func (w *bitWriter) uniform(v, limit int) {
	if limit <= 1 {
		return
	}
	length := bits.Len(uint(limit))
	short := 1<<length - limit // The number of values that need fewer bits.
	if v < short {
		w.write(v, length-1)
	} else {
		w.write(v+short, length)
	}
}

// appendUnit adds a unit to a file.
//
// Parameters:
//   - to: the file.
//   - kind: the type of the unit.
//   - parts: the data.
func appendUnit(to []byte, kind byte, parts ...[]byte) []byte {
	const hasSize = 1 << 1
	size := 0
	for _, p := range parts {
		size += len(p)
	}
	to = append(to, kind<<3|hasSize)
	for ; size >= 0x80; size >>= 7 {
		to = append(to, byte(size)|0x80)
	}
	to = append(to, byte(size))
	for _, p := range parts {
		to = append(to, p...)
	}
	return to
}

// sequenceHeader returns the header with the properties of the file.
func (f *frame) sequenceHeader() []byte {
	const anyLevel = 31
	w := &bitWriter{}
	profile := 0
	switch {
	case f.Depth == 12 || f.Sampling == Sampling422:
		profile = 2
	case f.Sampling == Sampling444:
		profile = 1
	}
	w.write(profile, 3)
	w.write(0b11, 2) // The file has one image, and uses the short header.
	w.write(anyLevel, 5)
	width, height := bits.Len(uint(f.width-1)|1), bits.Len(uint(f.height-1)|1)
	w.write(width-1, 4)
	w.write(height-1, 4)
	w.write(f.width-1, width)
	w.write(f.height-1, height)
	w.write(0b001, 3) // Small superblocks, no recursive filters for the prediction, and a filter for the edges.
	w.write(0, 1)     // The decoder does not change the size.
	w.flag(f.hasFilter)
	w.write(0, 1) // No filter for the restoration.

	w.flag(f.Depth > 8)
	if profile == 2 && f.Depth > 8 {
		w.flag(f.Depth == 12)
	}
	if profile != 1 {
		w.write(0, 1) // The file has chroma.
	}
	c := f.Color
	w.flag(c != nil)
	if c != nil {
		w.write(int(c.Primaries), 8)
		w.write(int(c.Transfer), 8)
		w.write(int(c.Matrix), 8)
	}
	if c == nil || *c != (Color{Primaries: 1, Transfer: 13, Matrix: 0}) {
		w.flag(f.FullRange)
		if profile == 2 && f.Depth == 12 {
			dx, dy := f.Sampling.shifts()
			w.write(int(dx), 1)
			if dx > 0 {
				w.write(int(dy), 1)
			}
		}
		if f.Sampling == Sampling420 {
			w.write(0, 2) // The position of the chroma samples is not known.
		}
	}
	w.write(1, 1) // The two chroma planes can have different quantizers.
	w.write(0, 1) // No film grain.
	w.write(1, 1) // The end.
	return w.bytes
}

// frameHeader returns the header of the image.
//
// Parameters:
//   - t: the division into tiles.
//   - sizeBytes: the number of bytes for the size of a tile.
func (f *frame) frameHeader(t *tiling, sizeBytes int) []byte {
	w := &bitWriter{}
	w.write(0b011, 3) // Change the probabilities. Use the tools for screen content, and vectors without fractions.
	w.write(0b00, 2)  // The size is the same as in the sequence header. The image does not use copies of blocks.
	f.writeTiling(w, t, sizeBytes)

	q := f.quality
	w.write(q.base, 8)
	w.signed(q.first[0], 7)
	different := q.first[1] != q.first[2] || q.other[1] != q.other[2]
	w.flag(different)
	for plane := 1; plane < 3; plane++ {
		w.signed(q.first[plane], 7)
		w.signed(q.other[plane], 7)
		if !different {
			break
		}
	}
	w.write(0, 1) // No matrixes.
	f.writeSegments(w)
	w.write(0, 1) // The blocks do not change the quantizer.
	f.writeFilters(w)
	w.write(0, 1) // The transforms have the largest possible size.
	w.write(1, 1) // The number of the kinds of transforms is small.
	return w.bytes
}

// writeTiling writes the sizes of the tiles.
//
// Parameters:
//   - w: the header.
//   - t: the division into tiles.
//   - sizeBytes: the number of bytes for the size of a tile.
func (f *frame) writeTiling(w *bitWriter, t *tiling, sizeBytes int) {
	uniform := true
	for _, a := range []*axis{&t.columns, &t.rows} {
		uniform = uniform && roundUp(a.size, a.bits)>>a.bits == a.step
	}
	w.flag(uniform)
	if uniform {
		for _, a := range []*axis{&t.columns, &t.rows} {
			for range a.bits - a.least {
				w.write(1, 1)
			}
			if a.bits < a.most {
				w.write(0, 1)
			}
		}
	} else {
		write := func(a *axis, limit int) {
			for at := 0; at < a.size; at += a.step {
				w.uniform(min(a.step, a.size-at)-1, min(limit, a.size-at))
			}
		}
		write(&t.columns, tileWidthLimit/superSide)
		area := t.columns.size * t.rows.size
		if t.least > 0 {
			area >>= t.least + 1
		}
		write(&t.rows, max(area/min(t.columns.step, t.columns.size), 1))
	}
	if count := t.columns.bits + t.rows.bits; count > 0 {
		w.write(0, count) // The tile that supplies the probabilities for the next image.
		w.write(sizeBytes-1, 2)
	}
}

// writeSegments writes the quantizers of the segments.
//
// Parameters:
//   - w: the header.
func (f *frame) writeSegments(w *bitWriter) {
	const features = 8 // The number of the properties of a segment. The first one is the quantizer.
	w.write(1, 1)
	for i := range mostSegments {
		if i < len(f.segments.changes) {
			w.write(1, 1)
			w.write(f.segments.changes[i], 9)
		} else {
			w.write(0, 1)
		}
		w.write(0, features-1)
	}
}

// writeFilters writes the parameters of the filters that the decoder uses after the prediction.
//
// Parameters:
//   - w: the header.
func (f *frame) writeFilters(w *bitWriter) {
	q := f.quality
	step := int(otherSteps[(f.Depth-8)/2][q.base])
	level := 0
	switch f.Depth {
	case 8:
		level = (step*17563 - 421574 + 1<<17) >> 18
	case 10:
		level = (step*20723+4060632+1<<19)>>20 - 4
	default:
		level = (step*20723+16242526+1<<21)>>22 - 4
	}
	level = max(min(level, 63), 0)
	w.write(level, 6)
	w.write(level, 6)
	if level > 0 {
		w.write(level, 6)
		w.write(level, 6)
	}
	w.write(0, 4) // No sharpness, and no different levels for the modes.

	if f.hasFilter {
		x := float32(q.step)
		w.write(q.base>>6, 2)
		w.write(0, 2) // All blocks use the same strength.
		w.write(strength(x, 0.0000033731974, 0.008070594, 0.0187634, 15), 4)
		w.write(strength(x, 0.0000029167343, 0.0027798624, 0.0079405, 3), 2)
		w.write(strength(x, -0.0000130790995, 0.012892405, -0.00748388, 15), 4)
		w.write(strength(x, 0.0000032651783, 0.00035520183, 0.00228092, 3), 2)
	}
}

// strength computes the strength of a filter from a step.
//
// Parameters:
//   - step: the step.
//   - a, b, c: the coefficients of the polynomial.
//   - limit: the largest strength.
func strength(step, a, b, c float32, limit int) int {
	line := float32(math.FMA(float64(step), float64(b), float64(c)))
	v := float32(math.FMA(float64(step*step), float64(a), float64(line)))
	return max(min(int(math.Round(float64(v))), limit), 0)
}

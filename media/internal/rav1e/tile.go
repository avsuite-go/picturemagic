// Copyright (c) 2017-2023, The rav1e contributors. All rights reserved
// Copyright 2026 The PictureMagic authors
//
// This source code is subject to the terms of the BSD 2 Clause License. It is in the file LICENSE of this directory.

// Changed: ported to Go from encoder.rs, dist.rs and rdo.rs in rav1e 0.8.0.

package rav1e

// tile codes a part of an image.
type tile struct {
	*syntax
	*frame
	left, top   int // The position in the image, in units.
	planes      [3]area
	predictor   predictor
	transformer transformer
	before      *symbols // The symbols of the superblock before the first block with coefficients.
	after       *symbols // The other symbols of the superblock.
	trials      *symbols // The size of the symbols in a trial.
	memory      memory
}

// memory has the blocks of numbers that a tile uses for its computations.
type memory struct {
	differences [maxSide * maxSide]int16
	values      [32 * 32]int32
	luma        [32 * 32]int16
	results     [3][modeLuma * angleChanges]result // The results of the modes for the present block. The first index is the plane.
	special     [2]result                          // The results of the mode [modeLuma].
}

// angleChanges is the number of the possible changes of an angle.
const angleChanges = 2*largestChange + 1

// result has the levels of one plane of a block, and the error.
type result struct {
	done   bool // The other values are valid.
	levels []int32
	ends   [4]int // The number of the levels of each transform.
	error  uint64
}

// empty tells if all levels are 0.
func (r *result) empty() bool { return r.ends == [4]int{} }

// newTile prepares a tile.
//
// Parameters:
//   - f: the image.
//   - left, top: the position in superblocks.
//   - width, height: the size in superblocks. The part after the end of the image does not belong to the tile.
func newTile(f *frame, left, top, width, height int) *tile {
	t := &tile{frame: f, left: left * unitsWide, top: top * unitsWide, before: newSymbols(true), after: newSymbols(true), trials: newSymbols(false)}
	for i, d := range f.shapes {
		p := f.coded[i]
		x, y := left*superSide>>d.w, top*superSide>>d.h
		t.planes[i] = area{plane: p, left: x, top: y, right: min(width*superSide>>d.w, p.width-x), bottom: min(height*superSide>>d.h, p.height-y)}
	}
	luma := &t.planes[0]
	t.syntax = newSyntax(luma.right/unitSide, luma.bottom/unitSide, f.quality.base, len(f.segments.changes), f.hasFilter)
	return t
}

// writer returns the list for the next symbols.
func (t *tile) writer() *symbols {
	if t.writing {
		return t.after
	}
	return t.before
}

// inPlane returns the position of a block in the tile and its size, in samples of a plane.
//
// Parameters:
//   - b: the block.
//   - plane: the plane.
func (t *tile) inPlane(b *block, plane int) (x, y int, size shape) {
	d := t.shapes[plane]
	return b.x * unitSide >> d.w, b.y * unitSide >> d.h, shape{b.w - d.w, b.h - d.h}
}

// transformOf returns the size of the transforms for a block.
//
// Parameters:
//   - size: the size of the block in the plane.
//   - plane: the plane.
func transformOf(size shape, plane int) shape {
	if plane > 0 {
		return size.coded()
	}
	return size
}

// chromaKinds has the kinds of the transforms for the modes of the chroma.
var chromaKinds = [modeLuma + 1]kind{
	modeVertical: sineColumns, mode113: sineColumns, mode67: sineColumns, modeSmoothVertical: sineColumns,
	modeHorizontal: sineRows, mode157: sineRows, mode203: sineRows, modeSmoothHorizontal: sineRows,
	mode135: sineColumns | sineRows, modeSmooth: sineColumns | sineRows, modePaeth: sineColumns | sineRows,
}

// kindOf returns the kind of a transform.
//
// Parameters:
//   - size: the size of the transform.
//   - plane: the plane.
//   - m: the mode.
func kindOf(size shape, plane int, m mode) kind {
	if plane == 0 || size.w >= 5 || size.h >= 5 {
		return 0
	}
	return chromaKinds[m]
}

// code predicts a plane of a block, and codes the differences. The plane gets the samples of the decoder.
//
// Parameters:
//   - b: the block.
//   - plane: the plane.
//   - g: the mode.
//   - q: the quantizer. If it is nil, the function only predicts.
//   - to: the result.
func (t *tile) code(b *block, plane int, g guess, q *quantizer, to *result) {
	left, top, within := t.inPlane(b, plane)
	size := transformOf(within, plane)
	kind := kindOf(size, plane, g.mode)
	coded, source := &t.planes[plane], t.source[plane]
	width, height, count := size.width(), size.height(), 1<<(size.coded().w+size.coded().h)
	to.ends = [4]int{}
	i := 0
	for dy := 0; dy < within.height(); dy += height {
		for dx := 0; dx < within.width(); dx += width {
			t.predictor.load(coded, b, within, dx, dy, left+dx, top+dy, size, t.Depth, needOf(g.angle))
			t.predictor.predict(coded.plane, size, g, t.memory.luma[:], t.Depth)
			if q == nil {
				continue
			}
			at := coded.at(coded.left+left+dx, coded.top+top+dy)
			for y := range height {
				a, b := source.samples[at+y*source.stride:][:width], coded.samples[at+y*coded.stride:][:width]
				out := t.memory.differences[y*width:][:width]
				for x := range out {
					out[x] = int16(a[x]) - int16(b[x])
				}
			}
			if len(to.levels) < (i+1)*count {
				to.levels = append(to.levels, make([]int32, count)...)
			}
			levels, values := to.levels[i*count:][:count], t.memory.values[:count]
			t.transformer.forward(t.memory.differences[:width*height], values, size, kind, t.Depth)
			to.ends[i] = q.quantize(values, levels, size)
			if to.ends[i] > 0 {
				q.restore(levels, values, size, t.Depth)
				t.transformer.inverseAdd(values, coded.samples[at:], coded.stride, size, kind, t.Depth)
			}
			i++
		}
	}
}

// writeResult writes the levels of a plane.
//
// Parameters:
//   - to: the list of symbols.
//   - b: the block.
//   - plane: the plane.
//   - luma: the mode of the luma.
//   - r: the levels.
func (t *tile) writeResult(to *symbols, b *block, plane int, luma mode, r *result) {
	d := t.shapes[plane]
	within := shape{b.w - d.w, b.h - d.h}
	size := transformOf(within, plane)
	coded := size.coded()
	at := spot{plane: plane, size: size, whole: size == within, w: size.width() << d.w / unitSide, h: size.height() << d.h / unitSide}
	count, i := 1<<(coded.w+coded.h), 0
	for at.y = b.y; at.y < b.y+b.height()/unitSide; at.y += at.h {
		for at.x = b.x; at.x < b.x+b.width()/unitSide; at.x += at.w {
			t.writeLevels(to, &at, r.levels[i*count:][:count], r.ends[i], luma)
			i++
		}
	}
}

// error returns the difference between a plane of the image and the plane of the decoder in a block, with the weights of the image
// and the plane. It does not include the samples after the end of the image.
//
// Parameters:
//   - b: the block.
//   - plane: the plane.
func (t *tile) error(b *block, plane int) uint64 {
	a, c, width, height := t.visible(b, plane)
	stride := t.coded[plane].stride
	sum := uint64(0)
	if plane == 0 {
		for y := 0; y < height; y += unitSide {
			for x := 0; x < width; x += unitSide {
				part := seenError(a[y*stride+x:], c[y*stride+x:], stride, min(width-x, unitSide), min(height-y, unitSide), t.Depth)
				sum += uint64(part)
			}
		}
	} else {
		sum = squares(a, c, stride, width, height)
	}
	return t.quality.weights[plane].of(sum)
}

// visible returns the samples of a block from the image and from the decoder. It returns the size without the samples after the
// end of the image too.
//
// Parameters:
//   - b: the block.
//   - plane: the plane.
func (t *tile) visible(b *block, plane int) (image, decoder []uint16, width, height int) {
	d := t.shapes[plane]
	x, y := (t.left+b.x)*unitSide, (t.top+b.y)*unitSide
	width, height = min(b.width(), t.width-x), min(b.height(), t.height-y)
	at := t.coded[plane].at(x>>d.w, y>>d.h)
	return t.source[plane].samples[at:], t.coded[plane].samples[at:], (width + 1<<d.w - 1) >> d.w, (height + 1<<d.h - 1) >> d.h
}

// squaresSide is the side of the parts of a block for [squares].
const squaresSide = 4

// squares returns the sum of the squares of the differences between two blocks. It ignores the last columns and rows if they are not a
// full part.
//
// Parameters:
//   - a, b: the blocks.
//   - stride: the distance between two rows.
//   - width, height: the size.
func squares(a, b []uint16, stride, width, height int) (sum uint64) {
	for y := 0; y+squaresSide <= height; y += squaresSide {
		for x := 0; x+squaresSide <= width; x += squaresSide {
			for row := range squaresSide {
				at := (y+row)*stride + x
				line, other := a[at:][:squaresSide], b[at:][:squaresSide]
				for i, v := range line {
					d := int32(v) - int32(other[i])
					sum += uint64(d * d)
				}
			}
		}
	}
	return sum
}

// areaDivisors has the reciprocals of the numbers from 1 to 64, with [areaBits] bits after the point.
var areaDivisors = makeDivisors()

// areaBits is the number of bits after the point in [areaDivisors].
const areaBits = 14

// makeDivisors computes the reciprocals.
func makeDivisors() (all [unitSide * unitSide]uint64) {
	for i := range all {
		n := uint64(i + 1)
		all[i] = (1<<areaBits + n/2) / n
	}
	return all
}

// seenError returns the difference between two blocks as a person sees it. The largest size is 8 × 8.
//
// Parameters:
//   - a, b: the blocks.
//   - stride: the distance between two rows.
//   - width, height: the size.
//   - depth: the bit depth.
func seenError(a, b []uint16, stride, width, height, depth int) uint32 {
	var sumA, sumB, squaresA, squaresB, both uint32
	for y := range height {
		line, other := a[y*stride:][:width], b[y*stride:][:width]
		for x, v := range line {
			v, w := uint32(v), uint32(other[x])
			sumA += v
			sumB += w
			squaresA += v * v
			squaresB += w * w
			both += v * w
		}
	}
	divisor := areaDivisors[width*height-1]
	variance := func(sum, squares uint32) uint32 {
		mean := uint32((uint64(sum)*uint64(sum)*divisor + 1<<(areaBits-1)) >> areaBits)
		if mean > squares {
			return 0
		}
		return uint32((uint64(squares-mean)*divisor + 1<<(areaBits-7)) >> (areaBits - 6))
	}
	return boost(squaresA+squaresB-2*both, variance(sumA, squaresA), variance(sumB, squaresB), depth)
}

// roughCost returns the sum of the values of a Hadamard transform of the differences between two blocks. It is an estimate for
// the size of the coefficients. The size of the blocks must be a multiple of 8.
//
// Parameters:
//   - a, b: the blocks.
//   - stride: the distance between two rows.
//   - size: the size.
func roughCost(a, b []uint16, stride int, size shape) uint32 {
	sum := uint32(0)
	for y := 0; y < size.height(); y += 8 {
		for x := 0; x < size.width(); x += 8 {
			var v [8][8]int32
			for row := range v {
				line, other := a[(y+row)*stride+x:][:8], b[(y+row)*stride+x:][:8]
				for i := range line {
					v[row][i] = int32(line[i]) - int32(other[i])
				}
				hadamard(&v[row][0], &v[row][1], &v[row][2], &v[row][3], &v[row][4], &v[row][5], &v[row][6], &v[row][7])
			}
			for i := range 8 {
				hadamard(&v[0][i], &v[1][i], &v[2][i], &v[3][i], &v[4][i], &v[5][i], &v[6][i], &v[7][i])
				for row := range v {
					sum += magnitude(v[row][i])
				}
			}
		}
	}
	return (sum + 4) >> 3
}

// hadamard does a Hadamard transform. The order of the results is not the usual one.
//
// Parameters:
//   - a, b, c, d, e, f, g, h: the values.
func hadamard(a, b, c, d, e, f, g, h *int32) {
	a0, a1, a2, a3 := *a+*b, *a-*b, *c+*d, *c-*d
	a4, a5, a6, a7 := *e+*f, *e-*f, *g+*h, *g-*h
	b0, b1, b2, b3 := a0+a2, a1+a3, a0-a2, a1-a3
	b4, b5, b6, b7 := a4+a6, a5+a7, a4-a6, a5-a7
	*a, *b, *c, *d = b0+b4, b1+b5, b2+b6, b3+b7
	*e, *f, *g, *h = b0-b4, b1-b5, b2-b6, b3-b7
}

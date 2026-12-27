// Copyright (c) 2021, Tampere University, ITU/ISO/IEC, project contributors
// Copyright 2026 The PictureMagic authors
// All rights reserved.
//
// Use of this source code is governed by the 3-clause BSD license in the file LICENSE of this directory.

// Changed: ported to Go from search.c, search_intra.c, intra.c and transform.c in Kvazaar 2.3.2.

package kvazaar

import "math"

// These are the limits of the tree of blocks. The depth 0 is a square with 64 samples on each side.
const (
	squareSize  = 64
	deepestUnit = 3 // The depth of a block with 8 samples on each side, which is the smallest coding unit.
	deepest     = 4 // The depth of a block with 4 samples on each side.
)

// These are the weights of the distortion.
const (
	weightLuma   = 0.8
	weightChroma = 1.5
)

// unit has the decisions for 4 × 4 samples.
type unit struct {
	coded     bool   // The unit has a mode.
	split     bool   // The coding unit has four modes for the luma.
	depth     uint8  // The depth of the coding unit.
	treeDepth uint8  // The depth of the transform.
	mode      uint8  // The mode of the prediction.
	filled    filled // The blocks with coefficients.
}

// filled has 5 bits for each plane. A bit tells that a block at a depth has coefficients. The highest bit is for the depth 0.
type filled uint16

// has tells if a block has coefficients at a depth or at a larger depth.
//
// Parameters:
//   - depth: the depth.
//   - plane: the plane.
func (f filled) has(depth, plane int) bool {
	return f&(0x1f>>depth<<(5*plane)) != 0
}

// set records that a block has coefficients.
//
// Parameters: refer to [filled.has].
func (f *filled) set(depth, plane int) {
	*f |= 0x10 >> depth << (5 * plane)
}

// clear removes the bits for a depth and for the larger depths.
//
// Parameters: refer to [filled.has].
func (f *filled) clear(depth, plane int) {
	*f &^= 0x1f >> depth << (5 * plane)
}

// tree has the decisions, the samples and the levels of one square. The search has one tree for each depth.
type tree struct {
	units  [17 * 17]unit // The first line and the first column are adjacent to the square.
	planes [3][]uint8    // The decoded samples.
	levels [3][]int16    // The levels of each block follow each other. The blocks are in the order of the file.
}

// at gives the unit at a position in the square.
//
// Parameters:
//   - x, y: the position in samples of the luma. The position -1 is adjacent to the square.
func (t *tree) at(x, y int) *unit {
	return &t.units[(y>>2+1)*17+x>>2+1]
}

// eachUnit calls a function for each unit of a block.
//
// Parameters:
//   - x, y: the position of the block in the square.
//   - size: the size of the block.
//   - work: the function.
func (t *tree) eachUnit(x, y, size int, work func(u *unit)) {
	for row := y; row < y+size; row += 4 {
		for column := x; column < x+size; column += 4 {
			work(t.at(column, row))
		}
	}
}

// place gives the position of a block in the order of the file, in samples.
//
// Parameters:
//   - x, y: the position of the block in samples.
func place(x, y int) int {
	result := 0
	for bit := 2; bit < 6; bit++ {
		result |= (x>>bit&1 | y>>bit&1<<1) << (2 * bit)
	}
	return result
}

// copyUnits copies the units of a block to a different tree.
//
// Parameters:
//   - to: the other tree.
//   - x, y: the position of the block in the square.
//   - size: the size of the block.
func (t *tree) copyUnits(to *tree, x, y, size int) {
	for row := y; row < y+size; row += 4 {
		start := (row>>2+1)*17 + x>>2 + 1
		copy(to.units[start:start+size>>2], t.units[start:])
	}
}

// copySamples copies the samples of a block to a different tree.
//
// Parameters: refer to [tree.copyUnits].
func (t *tree) copySamples(to *tree, x, y, size int) {
	for plane := range t.planes {
		shift := min(plane, 1)
		stride := squareSize >> shift
		if t.planes[plane] == nil || size>>shift < 4 && (x|y)&4 != 0 {
			continue
		}
		for row := y >> shift; row < (y+size)>>shift; row++ {
			start := row*stride + x>>shift
			copy(to.planes[plane][start:start+size>>shift], t.planes[plane][start:])
		}
	}
}

// copyLevels copies the levels of a block to a different tree.
//
// Parameters: refer to [tree.copyUnits].
func (t *tree) copyLevels(to *tree, x, y, size int) {
	for plane := range t.levels {
		if t.levels[plane] != nil {
			shift := 2 * min(plane, 1)
			start := place(x, y) >> shift
			copy(to.levels[plane][start:start+size*size>>shift], t.levels[plane][start:])
		}
	}
}

// searcher makes the decisions for the squares of one row.
type searcher struct {
	image      *image
	settings   *settings
	x, y       int // The position of the square in the image.
	real       *coder
	coder      coder // It calculates the costs.
	trees      [deepest + 1]*tree
	left       [3][squareSize]uint8 // The samples to the left of the square, before the filters.
	borders    borders
	prediction samples
	space      searchSpace
	values     block
}

// newSearcher makes a searcher.
//
// Parameters:
//   - m: the image.
//   - s: the settings.
//   - real: the coder of the row.
func newSearcher(m *image, s *settings, real *coder) *searcher {
	result := &searcher{image: m, settings: s, real: real}
	result.coder.counting = true
	for i := range result.trees {
		t := new(tree)
		for plane := range m.source {
			shift := 2 * min(plane, 1)
			t.planes[plane] = make([]uint8, squareSize*squareSize>>shift)
			t.levels[plane] = make([]int16, squareSize*squareSize>>shift)
		}
		result.trees[i] = t
	}
	return result
}

// square makes the decisions for one square. After it, the first tree has the results.
//
// Parameters:
//   - x, y: the position of the square in the image.
func (s *searcher) square(x, y int) {
	s.x, s.y = x, y
	s.coder.contexts = s.real.contexts
	s.coder.fixed = true
	first := s.trees[0]
	clear(first.units[:])
	for i := 0; i < squareSize; i += 4 {
		if y > 0 && x+i < s.image.width {
			*first.at(i, -1) = *s.image.unit(x+i, y-1)
		}
		if x > 0 && y+i < s.image.height {
			*first.at(-1, i) = *s.image.unit(x-1, y+i)
		}
	}
	for _, t := range s.trees[1:] {
		t.units = first.units
	}
	s.block(0, 0, 0)
	for plane, samples := range first.planes {
		if samples == nil {
			continue
		}
		size := squareSize >> min(plane, 1)
		for row := range size {
			s.left[plane][row] = samples[row*size+size-1]
		}
	}
}

// inside tells if a block is fully in the image.
//
// Parameters:
//   - x, y: the position of the block in the square.
//   - size: the size of the block.
func (s *searcher) inside(x, y, size int) bool {
	return s.x+x+size <= s.image.width && s.y+y+size <= s.image.height
}

// splitContext gives the context for the flag of a block that tells if there are smaller blocks.
//
// Parameters:
//   - t: the tree.
//   - x, y: the position of the block in the square.
//   - depth: the depth of the block.
func (s *searcher) splitContext(t *tree, x, y, depth int) int {
	context := contextSplit
	if s.x+x > 0 && int(t.at(x-1, y).depth) > depth {
		context++
	}
	if s.y+y > 0 && int(t.at(x, y-1).depth) > depth {
		context++
	}
	return context
}

// block finds the best decisions for a block and for the smaller blocks in it.
//
// Parameters:
//   - x, y: the position of the block in the square.
//   - depth: the depth of the block.
//
// The result is the cost.
func (s *searcher) block(x, y, depth int) float64 {
	if s.x+x >= s.image.width || s.y+y >= s.image.height {
		return 0
	}
	size := squareSize >> depth
	before := s.coder.contexts
	t := s.trees[depth]
	u := t.at(x, y)
	u.coded, u.split, u.depth, u.treeDepth = false, false, uint8(min(depth, deepestUnit)), uint8(max(depth, 1))
	total := math.MaxFloat64
	inside := s.inside(x, y, size)
	if inside && depth > 0 {
		total = s.tryBlock(t, x, y, depth)
	}
	if depth == deepest {
		return total
	}

	after := s.coder.contexts
	s.coder.contexts = before
	split := s.splitCost(t, x, y, depth)
	if !u.coded || u.filled.has(depth, 0) || u.filled.has(depth, 1) || u.filled.has(depth, 2) {
		half := size / 2
		for i := 0; i < 4 && split < total; i++ {
			split += s.block(x+i&1*half, y+i>>1*half, depth+1)
		}
	} else {
		split = math.MaxFloat64
	}
	if child := s.trees[depth+1].at(x, y); depth == 0 && inside && child.coded && child.depth == 1 {
		present := s.coder.contexts
		s.coder.contexts = before
		total = s.tryLargest(t, child.mode)
		after, s.coder.contexts = s.coder.contexts, present
	}
	if split < total {
		total = split
		s.trees[depth+1].copyUnits(t, x, y, size)
		s.trees[depth+1].copySamples(t, x, y, size)
		s.trees[depth+1].copyLevels(t, x, y, size)
	} else if depth > 0 {
		s.coder.contexts = after
		for _, lower := range s.trees[depth+1:] {
			t.copyUnits(lower, x, y, size)
			t.copySamples(lower, x, y, size)
		}
	}
	return total
}

// splitCost gives the cost of the flags for a block with smaller blocks.
//
// Parameters: refer to [searcher.splitContext].
func (s *searcher) splitCost(t *tree, x, y, depth int) float64 {
	s.coder.fixed, s.coder.cost = false, 0
	if depth < deepestUnit {
		s.coder.bit(s.splitContext(t, x, y, depth), 1)
	} else if t.at(x, y).coded {
		s.coder.bit(contextPart, 0)
	}
	s.coder.fixed = true
	return float64(s.coder.cost.bits() * s.settings.lambda)
}

// tryBlock codes a block without smaller blocks.
//
// Parameters:
//   - t: the tree.
//   - x, y: the position of the block in the square.
//   - depth: the depth of the block.
//
// The result is the cost.
func (s *searcher) tryBlock(t *tree, x, y, depth int) float64 {
	size := squareSize >> depth
	u := t.at(x, y)
	likely := s.likelyModes(t, x, y)
	s.buildBorders(t, 0, 6-depth, x, y)
	mode := s.bestMode(x, y, depth, likely)
	split := depth == deepest
	t.eachUnit(x, y, size, func(to *unit) {
		to.coded, to.split, to.depth, to.treeDepth, to.mode = true, split, u.depth, uint8(depth), uint8(mode)
	})
	s.recreate(t, x, y, depth, 0)
	hasChroma := s.image.hasChroma() && (x|y)&7 == 0
	if hasChroma {
		s.recreate(t, x, y, depth, 1)
	}

	s.coder.fixed, s.coder.cost = false, 0
	if split {
		for plane := 1; plane < 3; plane++ {
			if u.filled.has(3, plane) {
				for above := range deepest {
					mask := -squareSize >> above
					t.at(x&mask, y&mask).filled.set(above, plane)
				}
			}
		}
	} else if depth < deepestUnit {
		s.coder.bit(s.splitContext(t, x, y, depth), 0)
	} else {
		s.coder.bit(contextPart, 1)
	}
	if x == 0 && !split {
		// The original encoder does not use the square to the left for this estimate. The file is correct, because only the cost changes.
		above := modeAverage
		if y > 0 {
			above = int(t.at(x, y-1).mode)
		}
		likely = likelyModes(modeAverage, above)
	}
	s.modeCost(mode, likely)
	if hasChroma {
		s.coder.bit(contextChroma, 0)
	}
	total := float64(s.coder.cost.bits() * s.settings.lambda)
	total += s.blockCost(t, x, y, depth, u)
	s.coder.fixed = true
	return total
}

// tryLargest codes a full square with one mode.
//
// Parameters:
//   - t: the tree.
//   - mode: the mode.
//
// The result is the cost.
func (s *searcher) tryLargest(t *tree, mode uint8) float64 {
	s.coder.cost = 0
	s.coder.bit(s.splitContext(t, 0, 0, 0), 0)
	t.eachUnit(0, 0, squareSize, func(to *unit) {
		to.coded, to.split, to.depth, to.treeDepth, to.mode = true, false, 0, 1, mode
	})
	s.recreate(t, 0, 0, 0, 0)
	if s.image.hasChroma() {
		s.recreate(t, 0, 0, 0, 1)
		s.coder.bit(contextChroma, 0)
	}
	s.modeCost(int(mode), s.likelyModes(t, 0, 0))
	total := float64(s.coder.cost.bits() * s.settings.lambda)
	return total + s.blockCost(t, 0, 0, 0, t.at(0, 0))
}

// likelyModes gives the three modes that have a short code.
//
// Parameters:
//   - t: the tree.
//   - x, y: the position of the block in the square.
func (s *searcher) likelyModes(t *tree, x, y int) [3]int {
	left, above := modeAverage, modeAverage
	if u := t.at(x-1, y); s.x+x > 0 && u.coded {
		left = int(u.mode)
	}
	if u := t.at(x, y-1); y > 0 && u.coded {
		above = int(u.mode)
	}
	return likelyModes(left, above)
}

// likelyModes gives the three modes that have a short code.
//
// Parameters:
//   - left, above: the modes of the adjacent blocks.
func likelyModes(left, above int) [3]int {
	switch {
	case left == above && left > modeAverage:
		return [3]int{left, (left+29)%32 + 2, (left-1)%32 + 2}
	case left == above:
		return [3]int{modePlanar, modeAverage, modeVertical}
	case left != modePlanar && above != modePlanar:
		return [3]int{left, above, modePlanar}
	case left+above < 2:
		return [3]int{left, above, modeVertical}
	}
	return [3]int{left, above, modeAverage}
}

// modeCost adds the cost of a mode for the luma.
//
// Parameters:
//   - mode: the mode.
//   - likely: the modes that have a short code.
func (s *searcher) modeCost(mode int, likely [3]int) {
	switch mode {
	case likely[0]:
		s.coder.bit(contextMode, 1)
		s.coder.plain(0, 1)
	case likely[1], likely[2]:
		s.coder.bit(contextMode, 1)
		s.coder.plain(0, 2)
	default:
		s.coder.bit(contextMode, 0)
		s.coder.plain(0, 5)
	}
}

// modeList has the modes that the search compared.
type modeList struct {
	costs [modeCount]int // The cost of each mode, plus 1. A mode that the search did not compare has 0.
	modes [modeCount]int
	count int
}

// bestMode finds the best mode for the luma of a block. The function compares the predictions with the image, but it does not code them.
//
// Parameters:
//   - x, y: the position of the block in the square.
//   - depth: the depth of the block.
//   - likely: the modes that have a short code.
func (s *searcher) bestMode(x, y, depth int, likely [3]int) int {
	var list modeList
	log2 := 6 - depth
	source := &s.image.source[0]
	area := source.samples[(s.y+y)*source.stride+s.x+x:]
	compare := func(mode int) int {
		s.borders.predict(mode, false, &s.prediction)
		value := difference(area, source.stride, &s.prediction, log2)
		list.costs[mode] = value + 1
		list.modes[list.count] = mode
		list.count++
		return value
	}

	// Compare some directions. Then compare the directions adjacent to the best one, with a smaller and smaller distance.
	step := [4]int{2, 4, 8, 8}[log2-2]
	best, smallest, largest := 0, math.MaxInt, 0
	for mode := 2; mode < modeCount; mode += step {
		value := compare(mode)
		if value < smallest {
			best, smallest = mode, value
		}
		largest = max(largest, value)
	}
	if smallest != largest {
		for step > 1 {
			step /= 2
			for _, mode := range [2]int{best - step, best + step} {
				if mode >= 2 && mode < modeCount {
					if value := compare(mode); value < smallest {
						best, smallest = mode, value
					}
				}
			}
		}
	}
	for _, mode := range [5]int{likely[0], likely[1], likely[2], modePlanar, modeAverage} {
		if list.costs[mode] == 0 {
			compare(mode)
		}
	}

	bestCost := math.MaxFloat64
	for _, mode := range list.modes[:list.count] {
		s.coder.cost = 0
		s.modeCost(mode, likely)
		total := float64(list.costs[mode]-1) + float64(s.settings.lambdaRoot*s.coder.cost.bits())
		if total < bestCost {
			best, bestCost = mode, total
		}
	}
	return best
}

// buildBorders gets the samples adjacent to a block.
//
// Parameters:
//   - t: the tree.
//   - plane: the plane.
//   - log2: the binary logarithm of the size of the block.
//   - x, y: the position of the block in the square, in samples of the luma.
func (s *searcher) buildBorders(t *tree, plane, log2, x, y int) {
	shift := min(plane, 1)
	stride := squareSize >> shift
	imageX, imageY := s.x+x, s.y+y
	column, row := x>>shift, y>>shift
	size := 1 << log2
	s.borders.log2, s.borders.smoothed = log2, false
	above, left := s.borders.direct.above[:2*size+1], s.borders.direct.left[:2*size+1]
	samples := t.planes[plane]

	// The line above the square is in a buffer of the image.
	var line []uint8
	if imageY > 0 {
		if y > 0 {
			line = samples[(row-1)*stride+column:]
		} else {
			line = s.image.bottoms[plane][s.y/squareSize-1][imageX>>shift:]
		}
		count := min(int(samplesAbove[y>>2][x>>2])>>shift, 2*size, (s.image.width-imageX)>>shift)
		copy(above[1:], line[:count])
		fill(above[count+1:], line[count-1])
	}
	if imageX > 0 {
		count := min(int(samplesLeft[y>>2][x>>2])>>shift, 2*size, (s.image.height-imageY)>>shift)
		if x > 0 {
			for i := range count {
				left[i+1] = samples[(row+i)*stride+column-1]
			}
		} else {
			copy(left[1:], s.left[plane][row:row+count])
		}
		fill(left[count+1:], left[count])
	}
	switch {
	case imageX > 0 && imageY > 0:
		switch {
		case x == 0 && y == 0:
			left[0] = s.image.bottoms[plane][s.y/squareSize-1][imageX>>shift-1]
		case x == 0:
			left[0] = s.left[plane][row-1]
		case y == 0:
			left[0] = s.image.bottoms[plane][s.y/squareSize-1][imageX>>shift-1]
		default:
			left[0] = samples[(row-1)*stride+column-1]
		}
	case imageX > 0:
		left[0] = left[1]
		fill(above, left[1])
	case imageY > 0:
		fill(left, above[1])
	default:
		fill(left, 128)
		fill(above, 128)
	}
	above[0] = left[0]
}

// fill sets all the samples of a line to one value.
//
// Parameters:
//   - line: the line.
//   - value: the value.
func fill(line []uint8, value uint8) {
	for i := range line {
		line[i] = value
	}
}

// recreate codes the difference between the prediction and the image, and calculates the samples that a decoder gives.
//
// Parameters:
//   - t: the tree.
//   - x, y: the position of the block in the square.
//   - depth: the depth of the block.
//   - plane: 0 for the luma, or 1 for the two planes with chroma.
func (s *searcher) recreate(t *tree, x, y, depth, plane int) {
	u := t.at(x, y)
	planes := 1
	if plane > 0 {
		planes = 2
	}
	for p := plane; p < plane+planes; p++ {
		u.filled.clear(depth, p)
	}
	if int(u.treeDepth) > depth {
		half := squareSize >> depth / 2
		for i := range 4 {
			s.recreate(t, x+i&1*half, y+i>>1*half, depth+1, plane)
		}
		for p := plane; p < plane+planes; p++ {
			for i := 1; i < 4; i++ {
				if t.at(x+i&1*half, y+i>>1*half).filled.has(depth+1, p) {
					u.filled.set(depth, p)
				}
			}
		}
		return
	}
	log2 := 6 - depth
	if plane > 0 && depth < deepest {
		log2--
	}
	for p := plane; p < plane+planes; p++ {
		s.buildBorders(t, p, log2, x, y)
		s.borders.predict(int(u.mode), p > 0, &s.prediction)
		if s.code(t, p, log2, x, y, depth, u) {
			u.filled.set(depth, p)
		}
	}
}

// code codes the difference between the prediction and the image for one plane.
//
// Parameters:
//   - t: the tree.
//   - plane: the plane.
//   - log2: the binary logarithm of the size of the block.
//   - x, y: the position of the block in the square, in samples of the luma.
//   - depth: the depth of the block.
//   - u: the decisions for the block.
//
// The result tells if the block has coefficients.
func (s *searcher) code(t *tree, plane, log2, x, y, depth int, u *unit) bool {
	chroma := min(plane, 1)
	size := 1 << log2
	stride := squareSize >> chroma
	source := &s.image.source[plane]
	from := source.samples[(s.y+y)>>chroma*source.stride+(s.x+x)>>chroma:]
	to := t.planes[plane][y>>chroma*stride+x>>chroma:]
	values := s.values[:size*size]
	for row := range size {
		line, prediction, original := values[row<<log2:][:size], s.prediction[row<<log2:][:size], from[row*source.stride:][:size]
		for i := range line {
			line[i] = int16(original[i]) - int16(prediction[i])
		}
	}
	levels := t.levels[plane][place(x, y)>>(2*chroma):][:size*size]
	if s.settings.Lossless {
		copy(levels, values)
		for row := range size {
			copy(to[row*stride:][:size], from[row*source.stride:][:size])
		}
		for _, value := range values {
			if value != 0 {
				return true
			}
		}
		return false
	}

	sine := log2 == 2 && plane == 0
	forward(&s.values, log2, sine)
	quantizer := &s.settings.quantizers[chroma]
	any := false
	if log2 == 2 {
		quantizer.simple(values, log2)
		for _, value := range values {
			any = any || value != 0
		}
	} else {
		context := contextFlag + 1
		split := int(u.treeDepth - u.depth)
		if plane > 0 {
			context = contextFlag + 2 + split
		} else if split > 0 {
			context = contextFlag
		}
		any = quantizer.search(s.real, values, log2, chroma, scanOrder(int(u.mode), depth), context, &s.space)
	}
	if !any {
		for row := range size {
			copy(to[row*stride:][:size], s.prediction[row<<log2:])
		}
		return false
	}
	copy(levels, values)
	quantizer.restore(levels, values, log2)
	inverse(&s.values, log2, sine)
	for row := range size {
		line, prediction, out := values[row<<log2:][:size], s.prediction[row<<log2:][:size], to[row*stride:][:size]
		for i := range out {
			out[i] = limit8(int32(line[i]) + int32(prediction[i]))
		}
	}
	return true
}

// scanOrder gives the order of the coefficients of a block.
//
// Parameters:
//   - mode: the mode of the prediction.
//   - depth: the depth of the block.
func scanOrder(mode, depth int) order {
	switch {
	case depth >= deepestUnit && mode >= 6 && mode <= 14:
		return orderVertical
	case depth >= deepestUnit && mode >= 22 && mode <= 30:
		return orderHorizontal
	}
	return orderDiagonal
}

// blockCost gives the cost of the coefficients and of the distortion of a block.
//
// Parameters:
//   - t: the tree.
//   - x, y: the position of the block in the square.
//   - depth: the depth of the block.
//   - main: the decisions for the coding unit.
func (s *searcher) blockCost(t *tree, x, y, depth int, main *unit) float64 {
	u := t.at(x, y)
	lambda := s.settings.lambda
	below := depth - int(u.depth)
	s.coder.cost = 0
	var has [3]bool
	for plane := range s.image.source {
		has[plane] = u.filled.has(depth, plane)
	}
	for plane := 1; plane < len(s.image.source); plane++ {
		if below == 0 || u.filled.has(depth-1, plane) {
			s.coder.bit(contextFlag+2+below, number(has[plane]))
		}
	}
	if int(u.treeDepth) > depth {
		flags := s.coder.cost
		half := squareSize >> (depth + 1)
		sum := 0.0
		for i := range 4 {
			sum += s.blockCost(t, x+i&1*half, y+i>>1*half, depth+1, main)
		}
		return sum + float64(flags.bits()*lambda)
	}
	context := contextFlag
	if below == 0 {
		context++
	}
	s.coder.bit(context, number(has[0]))
	o := scanOrder(int(main.mode), depth)
	losses := [2]int{}
	for plane := range s.image.source {
		chroma := min(plane, 1)
		log2 := 6 - depth
		if plane > 0 {
			if (x|y)&7 != 0 {
				break
			}
			if depth < deepest {
				log2--
			}
		}
		if !s.settings.Lossless {
			source := &s.image.source[plane]
			from := source.samples[(s.y+y)>>chroma*source.stride+(s.x+x)>>chroma:]
			stride := squareSize >> chroma
			losses[chroma] += distortion(from, source.stride, t.planes[plane][y>>chroma*stride+x>>chroma:], stride, 1<<log2)
		}
		if has[plane] {
			s.coder.coefficients(t.levels[plane][place(x, y)>>(2*chroma):][:1<<(2*log2)], log2, chroma, o)
		}
	}
	return float64(float64(losses[0])*weightLuma) + float64(float64(losses[1])*weightChroma) + float64(s.coder.cost.bits()*lambda)
}

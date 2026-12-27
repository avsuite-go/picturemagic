// Copyright (c) 2017-2023, The rav1e contributors. All rights reserved
// Copyright 2026 The PictureMagic authors
//
// This source code is subject to the terms of the BSD 2 Clause License. It is in the file LICENSE of this directory.

// Changed: ported to Go from context/block_unit.rs and context/partition_unit.rs in rav1e 0.8.0.

package rav1e

import "math/bits"

// These are the sizes of the units of a tile. All blocks have at least 8 × 8 luma samples.
const (
	unitBits  = 3
	unitSide  = 1 << unitBits
	superBits = 6
	superSide = 1 << superBits       // The side of a superblock.
	unitsWide = superSide / unitSide // The number of units on the side of a superblock.
)

// cell has the data of a unit that later blocks use.
type cell struct {
	mode      mode    // The mode of the luma.
	skip      bool    // The block has no coefficients.
	segment   uint8   // The number of the segment.
	lastModes [2]mode // The modes of the luma and the chroma in the last trial.
}

// division is the method to divide a block.
type division uint8

// These are the methods.
const (
	divideNot division = iota
	divideRows
	divideColumns
	divideFour
)

// parts returns the size of the parts and the number of the parts.
//
// Parameters:
//   - size: the size of the block.
func (d division) parts(size shape) (part shape, columns, rows int) {
	part, columns, rows = size, 1, 1
	if d == divideColumns || d == divideFour {
		part.w--
		columns = 2
	}
	if d == divideRows || d == divideFour {
		part.h--
		rows = 2
	}
	return part, columns, rows
}

// surroundings has the data of the blocks above and on the left of a superblock.
type surroundings struct {
	above, left             [unitsWide]uint8    // The sizes of the blocks
	aboveLevels, leftLevels [3][unitsWide]uint8 // The sums of the levels and the sign of the first level. The index is the plane.
	writing                 bool                // A block in the superblock has coefficients, and the image uses a filter for directions.
}

// syntax writes the parts of the file for the blocks. It selects the probabilities for each symbol.
type syntax struct {
	*model
	surroundings
	columns, rows int     // The size of the tile in units.
	cells         []cell  // The data of all units.
	segmentCount  int     // The number of segments.
	filter        bool    // The image uses a filter for directions.
	wide          []strip // The data above the superblocks.
}

// strip has the data above one superblock.
type strip struct {
	above  [unitsWide]uint8
	levels [3][unitsWide]uint8
}

// newSyntax makes the syntax for a tile.
//
// Parameters:
//   - columns, rows: the size of the tile in units.
//   - quantizer: the quantizer of the image.
//   - segments: the number of segments.
//   - filter: the image uses a filter for directions.
func newSyntax(columns, rows, quantizer, segments int, filter bool) *syntax {
	return &syntax{
		model: newModel(quantizer), columns: columns, rows: rows, segmentCount: segments, filter: filter,
		cells: make([]cell, columns*rows), wide: make([]strip, (columns+unitsWide-1)/unitsWide),
	}
}

// start prepares the data for a superblock.
//
// Parameters:
//   - column: the number of the superblock in its row.
func (s *syntax) start(column int) {
	if column == 0 {
		s.surroundings = surroundings{}
	}
	s.above, s.aboveLevels, s.writing = s.wide[column].above, s.wide[column].levels, false
	s.forget()
}

// finish keeps the data of a superblock for the next row.
//
// Parameters:
//   - column: the number of the superblock in its row.
func (s *syntax) finish(column int) {
	s.wide[column] = strip{s.above, s.aboveLevels}
}

// state is a state of [syntax] to which it can go back. The cells are not in it.
type state struct {
	surroundings
	small, large int
}

// save returns the present state.
func (s *syntax) save() state {
	return state{s.surroundings, len(s.small), len(s.large)}
}

// load goes back to an earlier state.
//
// Parameters:
//   - to: the state.
func (s *syntax) load(to *state) {
	s.surroundings = to.surroundings
	s.model.back(to.small, to.large)
}

// inBlock calls a function for the cells of each row of a block. It does not use the cells after the end of the tile.
//
// Parameters:
//   - b: the block.
//   - change: the function.
func (s *syntax) inBlock(b block, change func(*cell)) {
	right, bottom := min(b.x+b.width()/unitSide, s.columns), min(b.y+b.height()/unitSide, s.rows)
	for y := b.y; y < bottom; y++ {
		row := s.cells[y*s.columns:]
		for x := b.x; x < right; x++ {
			change(&row[x])
		}
	}
}

// setSegment selects the segment of a block.
//
// Parameters:
//   - b: the block.
//   - segment: the number of the segment.
func (s *syntax) setSegment(b block, segment int) {
	s.inBlock(b, func(c *cell) { c.segment = uint8(segment) })
}

// around returns the cells above and on the left. The result is nil if there is no cell.
//
// Parameters:
//   - b: the block.
func (s *syntax) around(b block) (above, left *cell) {
	at := b.y*s.columns + b.x
	if b.y > 0 {
		above = &s.cells[at-s.columns]
	}
	if b.x > 0 {
		left = &s.cells[at-1]
	}
	return above, left
}

// nearSmooth tells if a block above or on the left uses a smooth mode.
//
// Parameters:
//   - b: the block.
//   - component: 0 for the luma, or 1 for the chroma.
func (s *syntax) nearSmooth(b block, component int) bool {
	above, left := s.around(b)
	return above != nil && above.lastModes[component].smooth() || left != nil && left.lastModes[component].smooth()
}

// writeDivision writes the method to divide a block.
//
// Parameters:
//   - to: the list of symbols.
//   - b: the block.
//   - d: the method.
func (s *syntax) writeDivision(to *symbols, b block, d division) {
	half := b.width() / unitSide / 2
	hasRight, hasBottom := b.x+half < s.columns, b.y+half < s.rows
	if !hasRight && !hasBottom {
		return
	}
	size := int(b.w) - unitBits
	context := int(s.left[b.y%unitsWide]>>size&1)*2 + int(s.above[b.x%unitsWide]>>size&1)
	at, count := modelPartitionSmall+context*4, 4
	if size > 0 {
		at, count = modelPartition+((size-1)*4+context)*10, 10
	}
	if hasRight && hasBottom {
		s.add(to, int(d), at, count)
		return
	}

	// The file has one bit only. Its probability is the sum of all methods that divide in the necessary direction.
	table := s.table(at, count)
	methods := [6]int{int(divideRows), int(divideFour), 4, 5, 6, 8}
	if hasRight {
		methods = [6]int{int(divideColumns), int(divideFour), 4, 6, 7, 9}
	}
	sum := uint16(0)
	for _, m := range methods {
		sum += table[m-1]
		if m < len(table) {
			sum -= table[m]
		}
	}
	if d == divideFour {
		to.add(interval{sum, 0, 1})
	} else {
		to.add(interval{32768, sum, 2})
	}
}

// setDivision keeps the size of the parts of a block for later blocks.
//
// Parameters:
//   - b: the block.
//   - part: the size of the parts.
func (s *syntax) setDivision(b block, part shape) {
	x, y, count := b.x%unitsWide, b.y%unitsWide, b.width()/unitSide
	for i := range count {
		s.above[x+i] = uint8(0x1F << (part.w - 2) & 0x1F)
		s.left[y+i] = uint8(0x1F << (part.h - 2) & 0x1F)
	}
}

// writeSkip writes the flag for a block without coefficients, and the segment of the block.
//
// Parameters:
//   - to: the list of symbols.
//   - b: the block.
//   - skip: the block has no coefficients.
func (s *syntax) writeSkip(to *symbols, b block, skip bool) {
	s.inBlock(b, func(c *cell) { c.skip = skip })
	above, left := s.around(b)
	context, symbol := 0, 0
	if above != nil && above.skip {
		context++
	}
	if left != nil && left.skip {
		context++
	}
	if skip {
		symbol = 1
	}
	s.add(to, symbol, modelSkip+context*2, 2)

	// Predict the segment from the blocks around this block.
	predicted, context := 0, 0
	switch {
	case above != nil && left != nil:
		corner := s.cells[(b.y-1)*s.columns+b.x-1].segment
		predicted = int(left.segment)
		if corner == above.segment {
			predicted = int(above.segment)
			context = 1
			if corner == left.segment {
				context = 2
			}
		} else if corner == left.segment || above.segment == left.segment {
			context = 1
		}
	case above != nil:
		predicted = int(above.segment)
	case left != nil:
		predicted = int(left.segment)
	}
	if skip {
		s.setSegment(b, predicted)
	} else {
		segment := int(s.cells[b.y*s.columns+b.x].segment)
		s.add(to, interleave(segment, predicted, s.segmentCount), modelSegment+context*8, 8)
		s.writing = s.filter
	}
}

// interleave converts a number to its rank in the list of the numbers by their distance from a predicted number.
//
// Parameters:
//   - v: the number.
//   - predicted: the predicted number.
//   - count: the number of possible values.
func interleave(v, predicted, count int) int {
	if predicted == 0 {
		return v
	}
	if predicted >= count-1 {
		return count - 1 - v
	}
	difference := v - predicted
	rank := -2 * difference
	if difference > 0 {
		rank = 2*difference - 1
	}
	if 2*predicted < count {
		if max(difference, -difference) <= predicted {
			return rank
		}
		return v
	}
	if max(difference, -difference) < count-predicted {
		return rank
	}
	return count - 1 - v
}

// modeClasses has the class of each mode for the selection of the probabilities.
var modeClasses = [lumaModes]int{0, 1, 2, 3, 4, 4, 4, 4, 3, 0, 1, 2, 0}

// modeTable returns the position of the table for the mode of the luma.
//
// Parameters:
//   - b: the block.
func (s *syntax) modeTable(b block) int {
	above, left := s.around(b)
	a, l := modeMean, modeMean
	if above != nil {
		a = above.mode
	}
	if left != nil {
		l = left.mode
	}
	return modelLumaMode + (modeClasses[a]*5+modeClasses[l])*13
}

// choice is a selection of the modes for a block.
type choice struct {
	luma, chroma             mode
	lumaChange, chromaChange int    // The changes of the angles, from -3 to 3.
	factors                  [2]int // The factors for the mode [modeLuma], multiplied by 8.
	segment                  int
	empty                    bool    // The block has no coefficients.
	cost                     float64 // The size and the error.
}

// lumaGuess returns the parameters to predict the luma.
func (c *choice) lumaGuess() guess {
	return guess{mode: c.luma, angle: modeAngles[c.luma] + c.lumaChange*angleStep}
}

// chromaGuess returns the parameters to predict the chroma.
//
// Parameters:
//   - plane: the plane, 1 or 2.
func (c *choice) chromaGuess(plane int) guess {
	g := guess{mode: c.chroma, angle: modeAngles[c.chroma] + c.chromaChange*angleStep}
	if c.chroma == modeLuma {
		g.factor = c.factors[plane-1]
	}
	return g
}

// writeModes writes the modes of a block.
//
// Parameters:
//   - to: the list of symbols.
//   - b: the block.
//   - c: the modes.
func (s *syntax) writeModes(to *symbols, b block, c *choice) {
	table := s.modeTable(b)
	s.inBlock(b, func(u *cell) { u.mode, u.lastModes = c.luma, [2]mode{c.luma, c.chroma} })
	s.add(to, int(c.luma), table, 13)
	if c.luma.directional() {
		s.add(to, c.lumaChange+largestChange, modelAngle+int(c.luma-modeVertical)*7, 7)
	}
	if fromLuma(b.shape) {
		s.add(to, int(c.chroma), modelChromaModeLuma+int(c.luma)*14, 14)
	} else {
		s.add(to, int(c.chroma), modelChromaMode+int(c.luma)*13, 13)
	}
	if c.chroma == modeLuma {
		var signs [2]int // 0 for the factor 0, 1 for a negative factor, or 2 for a positive factor
		for i, f := range c.factors {
			if f < 0 {
				signs[i] = 1
			} else if f > 0 {
				signs[i] = 2
			}
		}
		s.add(to, signs[0]*3+signs[1]-1, modelLumaSign, 8)
		for i, f := range c.factors {
			if f != 0 {
				s.add(to, max(f, -f)-1, modelLumaFactor+((signs[i]-1)*3+signs[1-i])*16, 16)
			}
		}
	}
	if c.chroma.directional() {
		s.add(to, c.chromaChange+largestChange, modelAngle+int(c.chroma-modeVertical)*7, 7)
	}

	// The program does not use palettes.
	if c.luma == modeMean {
		s.add(to, 0, modelPaletteLuma+int(b.w+b.h-6)*3*2, 2)
	}
	if c.chroma == modeMean {
		s.add(to, 0, modelPaletteChroma, 2)
	}
}

// fromLuma tells if a block can predict the chroma from the luma.
//
// Parameters:
//   - size: the size of the block.
func fromLuma(size shape) bool { return size.w <= 5 && size.h <= 5 }

// These are the parts of a value in aboveLevels and leftLevels of [surroundings].
const (
	levelsMask   = 63
	signNegative = 1 << 6
	signPositive = 2 << 6
)

// spot is a transform in a plane.
type spot struct {
	plane int
	x, y  int   // The position in units.
	w, h  int   // The size in units.
	size  shape // The size of the transform.
	whole bool  // The transform has the size of the block.
}

// setLevels keeps the sum of the levels of a transform for later blocks.
//
// Parameters:
//   - at: the transform.
//   - v: the sum and the sign.
func (s *syntax) setLevels(at *spot, v uint8) {
	above, left := s.aboveLevels[at.plane][at.x%unitsWide:], s.leftLevels[at.plane][at.y%unitsWide:]
	for i := range at.w {
		above[i] = v
	}
	for i := range at.h {
		left[i] = v
	}
}

// levelContexts returns the contexts for the flag of an empty transform and for the sign of the first coefficient.
//
// Parameters:
//   - at: the transform.
func (s *syntax) levelContexts(at *spot) (empty, sign int) {
	sum := 0
	count := func(list []uint8, weight int) int {
		all := uint8(0)
		for _, v := range list {
			all |= v
			if v&signNegative != 0 {
				sum -= weight
			} else if v&signPositive != 0 {
				sum += weight
			}
		}
		if all != 0 {
			return 1
		}
		return 0
	}
	x, y := at.x%unitsWide, at.y%unitsWide
	// The weight of a unit is its size in this plane.
	near := count(s.aboveLevels[at.plane][x:x+min(at.w, s.columns-at.x)], at.size.width()/at.w) +
		count(s.leftLevels[at.plane][y:y+min(at.h, s.rows-at.y)], at.size.height()/at.h)
	if sum < 0 {
		sign = 1
	} else if sum > 0 {
		sign = 2
	}
	if at.plane == 0 {
		return 0, sign
	}
	if at.whole {
		return 7 + near, sign
	}
	return 10 + near, sign
}

// levelPadding is the number of additional levels at the end of a column.
const levelPadding = 4

// writeLevels writes the levels of a transform.
//
// Parameters:
//   - to: the list of symbols.
//   - at: the transform.
//   - levels: the levels, in columns.
//   - end: the number of levels to the last one that is not 0.
//   - luma: the mode of the luma.
func (s *syntax) writeLevels(to *symbols, at *spot, levels []int32, end int, luma mode) {
	size := at.size.mean()
	component := min(at.plane, 1)
	emptyContext, signContext := s.levelContexts(at)
	emptyTable := modelEmpty + (size*13+emptyContext)*2
	if end == 0 {
		s.add(to, 1, emptyTable, 2)
		s.setLevels(at, 0)
		return
	}
	s.add(to, 0, emptyTable, 2)
	if at.plane == 0 && at.size.w <= 4 && at.size.h <= 4 {
		// The kind of the transform is always the cosine transform.
		s.add(to, 1, modelTransformKind+(int(min(at.size.w, at.size.h)-2)*13+int(luma))*5, 5)
	}
	s.writeEnd(to, end, at.size, size, component)

	coded := at.size.coded()
	order, classes := scanOf(at.size)[:end], classesOf(at.size)
	stride := coded.height() + levelPadding
	var small [(32 + 2) * (32 + levelPadding)]uint8 // The levels with space on two sides
	for _, i := range order {
		small[int(i)+int(i>>coded.h)*levelPadding] = uint8(min(magnitude(levels[i]), 127))
	}
	levelTable := modelLevel + (size*2+component)*42*4
	moreTable := modelMore + (min(size, 3)*2+component)*21*4
	for i := end - 1; i >= 0; i-- {
		position := order[i]
		v := int(small[int(position)+int(position>>coded.h)*levelPadding])
		near := small[int(position)+int(position>>coded.h)*levelPadding:][:2*stride+1]
		if i == end-1 {
			context := 0
			switch area := len(classes); {
			case i == 0:
			case i <= area/8:
				context = 1
			case i <= area/4:
				context = 2
			default:
				context = 3
			}
			s.add(to, min(v, 3)-1, modelLastLevel+((size*2+component)*4+context)*3, 3)
		} else {
			context := 0
			if i > 0 {
				sum := min(near[1], 3) + min(near[stride], 3) + min(near[stride+1], 3) + min(near[2], 3) + min(near[2*stride], 3)
				context = int(min((sum+1)>>1, 4) + classes[position])
			}
			s.add(to, min(v, 3), levelTable+context*4, 4)
		}
		if v > 2 {
			context := min((int(near[1])+int(near[stride])+int(near[stride+1])+1)>>1, 6)
			switch {
			case i == 0:
			case position>>coded.h < 2 && position&(1<<coded.h-1) < 2:
				context += 7
			default:
				context += 14
			}
			for rest, steps := v-3, 0; steps < 4; steps++ {
				part := min(rest, 3)
				s.add(to, part, moreTable+context*4, 4)
				if part < 3 {
					break
				}
				rest -= 3
			}
		}
	}

	sum := uint32(0)
	for i, position := range order {
		v := levels[position]
		if v == 0 {
			continue
		}
		negative := uint32(v) >> 31
		if i == 0 {
			s.add(to, int(negative), modelFirstSign+(component*3+signContext)*2, 2)
		} else {
			to.bit(negative)
		}
		level := magnitude(v)
		sum += level
		if level > 14 {
			to.golomb(level - 15)
		}
	}
	sum = min(sum, levelsMask)
	if levels[0] < 0 {
		sum |= signNegative
	} else if levels[0] > 0 {
		sum |= signPositive
	}
	s.setLevels(at, uint8(sum))
}

// writeEnd writes the number of levels.
//
// Parameters:
//   - to: the list of symbols.
//   - end: the number of levels to the last one that is not 0.
//   - size: the size of the transform.
//   - class: the class of the size.
//   - component: 0 for the luma, or 1 for the chroma.
func (s *syntax) writeEnd(to *symbols, end int, size shape, class, component int) {
	tables := [7]int{modelEnd16, modelEnd32, modelEnd64, modelEnd128, modelEnd256, modelEnd512, modelEnd1024}
	i := min(int(size.w+size.h)-4, 6)
	group := bits.Len(uint(end - 1)) // The group 1 has 1 number. Each later group has two times more numbers.
	s.add(to, group, tables[i]+component*(5+i), 5+i)
	if group < 2 {
		return
	}
	rest := uint32(end - 1<<(group-1) - 1)
	s.add(to, int(rest>>(group-2)), modelEndBit+((class*2+component)*9+group-2)*2, 2)
	for bit := group - 3; bit >= 0; bit-- {
		to.bit(rest >> bit & 1)
	}
}

// scans has the order of the coefficients for each size. The first coefficient is the most important one.
var scans = makeScans()

// makeScans computes the order of the coefficients for all sizes. The indexes are the logarithms of the width and the height,
// minus 2.
func makeScans() (all [4][4][]uint16) {
	for w := range all {
		for h := range all[w] {
			width, height := 4<<w, 4<<h
			for d := range width + height - 1 {
				for i := range d + 1 {
					column := i
					if w < h || w == h && d&1 != 0 {
						column = d - i
					}
					if row := d - column; column < width && row < height {
						all[w][h] = append(all[w][h], uint16(column*height+row))
					}
				}
			}
		}
	}
	return all
}

// scanOf returns the order of the coefficients of a transform.
//
// Parameters:
//   - size: the size of the transform.
func scanOf(size shape) []uint16 {
	size = size.coded()
	return scans[size.w-2][size.h-2]
}

// levelClasses has the class of each coefficient for the selection of the probabilities.
var levelClasses = makeClasses()

// makeClasses computes the classes for all sizes. The indexes are the logarithms of the width and the height, minus 2.
func makeClasses() (all [5][5][]uint8) {
	for w := range all {
		for h := range all[w] {
			coded := shape{uint8(w + 2), uint8(h + 2)}.coded()
			list := make([]uint8, 1<<(coded.w+coded.h))
			for i := range list {
				column, row := i>>coded.h, i&(1<<coded.h-1)
				switch {
				case i == 0:
				case w < h && row < 2:
					list[i] = 11
				case w > h && column < 2:
					list[i] = 16
				case column+row < 2:
					list[i] = 1
				case column+row < 4:
					list[i] = 6
				default:
					list[i] = 21
				}
			}
			all[w][h] = list
		}
	}
	return all
}

// classesOf returns the classes of the coefficients of a transform.
//
// Parameters:
//   - size: the size of the transform.
func classesOf(size shape) []uint8 { return levelClasses[size.w-2][size.h-2] }

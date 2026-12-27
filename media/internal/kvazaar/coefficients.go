// Copyright (c) 2021, Tampere University, ITU/ISO/IEC, project contributors
// Copyright 2026 The PictureMagic authors
// All rights reserved.
//
// Use of this source code is governed by the 3-clause BSD license in the file LICENSE of this directory.

// Changed: ported to Go from strategies/generic/encode_coding_tree-generic.c and context.h in Kvazaar 2.3.2.

package kvazaar

import "math/bits"

// order is the sequence in which the file has the coefficients of a block.
type order uint8

const (
	orderDiagonal order = iota
	orderHorizontal
	orderVertical
)

// These are the largest numbers of coefficients in a group that have flags for the levels 2 and 3.
const (
	flagsForTwo   = 8
	flagsForThree = 1
)

// blockShape has the tables for one size of block and one order of its coefficients.
type blockShape struct {
	positions []uint16 // The position in the block of each coefficient.
	groups    []uint8  // The position of each group of 16 coefficients.

	// nonzero gives the contexts of the flags for the coefficients that are not zero. The indexes are luma or chroma, the first group
	// or a subsequent group, the groups to the right and below that have coefficients, and the coefficient in the group.
	nonzero [2][2][4][16]uint8
}

// shapes has the tables for blocks with 4, 8, 16 and 32 samples on each side.
var shapes = makeShapes()

// lastGroup gives the class of the row or the column of the last coefficient. lastStart gives the first row of each class.
var (
	lastGroup = [32]uint8{0, 1, 2, 3, 4, 4, 5, 5, 6, 6, 6, 6, 7, 7, 7, 7, 8, 8, 8, 8, 8, 8, 8, 8, 9, 9, 9, 9, 9, 9, 9, 9}
	lastStart = [10]uint8{0, 1, 2, 3, 4, 6, 8, 12, 16, 24}
)

// makeShapes calculates the tables for all the sizes and orders.
func makeShapes() (result [4][3]blockShape) {
	// Only the blocks with 4 and 8 samples on each side use all the orders.
	for i := range result {
		for o := range result[i] {
			s := &result[i][o]
			shift := i + 2
			for _, g := range walk(1<<i, order(o)) {
				s.groups = append(s.groups, uint8(g[1]<<i+g[0]))
				for _, p := range walk(4, order(o)) {
					s.positions = append(s.positions, uint16((g[1]*4+p[1])<<shift+g[0]*4+p[0]))
				}
			}
			for chroma := range 2 {
				for later := range 2 {
					for pattern := range 4 {
						for n, p := range walk(4, order(o)) {
							s.nonzero[chroma][later][pattern][n] = nonzeroContext(shift, order(o), chroma, later, pattern, p[0], p[1])
						}
					}
				}
			}
		}
	}
	return result
}

// walk lists the columns and the rows of a square in the sequence of an order.
//
// Parameters:
//   - size: the size of the square.
//   - o: the order.
func walk(size int, o order) (result [][2]int) {
	switch o {
	case orderDiagonal:
		for sum := range 2*size - 1 {
			for x := range size {
				if y := sum - x; y >= 0 && y < size {
					result = append(result, [2]int{x, y})
				}
			}
		}
	default:
		for a := range size {
			for b := range size {
				if o == orderHorizontal {
					result = append(result, [2]int{b, a})
				} else {
					result = append(result, [2]int{a, b})
				}
			}
		}
	}
	return result
}

// nonzeroContext gives the context of the flag for a coefficient that is not zero.
//
// Parameters:
//   - shift: the binary logarithm of the size of the block.
//   - o: the order of the coefficients.
//   - chroma: 0 for luma and 1 for chroma.
//   - later: 0 for the first group and 1 for the other groups.
//   - pattern: 1 if the group to the right has coefficients, plus 2 if the group below has them.
//   - x, y: the position in the group.
func nonzeroContext(shift int, o order, chroma, later, pattern, x, y int) uint8 {
	first := contextNonzero + 27*chroma
	if later == 0 && x+y == 0 {
		return uint8(first)
	}
	if shift == 2 {
		return uint8(first) + [16]uint8{0, 1, 4, 5, 2, 3, 4, 5, 6, 6, 8, 8, 7, 7, 8, 8}[4*y+x]
	}
	offset := 21
	switch {
	case shift == 3 && (o == orderDiagonal || chroma == 1):
		offset = 9
	case shift == 3:
		offset = 15
	case chroma == 1:
		offset = 12
	}
	add := 2
	switch pattern {
	case 0:
		add = max(0, 2-x-y)
		if x+y > 0 && x+y <= 2 {
			add = 1
		}
	case 1:
		add = max(0, 2-y)
	case 2:
		add = max(0, 2-x)
	}
	if chroma == 0 {
		offset += 3 * later
	}
	return uint8(first + offset + add)
}

// lastTables gives the first context and the shift for the position of the last coefficient.
//
// Parameters:
//   - log2: the binary logarithm of the size of the block.
//   - chroma: 0 for luma and 1 for chroma.
func lastTables(log2, chroma int) (first, shift int) {
	i := log2 - 2
	if chroma == 1 {
		return 15, i
	}
	return i*3 + (i+1)/4, (i + 3) / 4
}

// neighbors finds the groups to the right and below that have coefficients.
//
// Parameters:
//   - filled: one bit for each group with coefficients.
//   - group: the position of the group.
//   - log2: the binary logarithm of the number of groups on each side.
//
// The result is 1 if the group to the right has coefficients, plus 2 if the group below has them.
func neighbors(filled uint64, group uint8, log2 int) int {
	size := uint8(1) << log2
	pattern := 0
	if group&(size-1) != size-1 {
		pattern = int(filled >> (group + 1) & 1)
	}
	if group>>log2 != size-1 {
		pattern |= int(filled>>(group+size)&1) << 1
	}
	return pattern
}

// lastPosition writes the position of the last coefficient.
//
// Parameters:
//   - x, y: the position.
//   - log2: the binary logarithm of the size of the block.
//   - chroma: 0 for luma and 1 for chroma.
//   - o: the order of the coefficients.
func (c *coder) lastPosition(x, y, log2, chroma int, o order) {
	if o == orderVertical {
		x, y = y, x
	}
	first, shift := lastTables(log2, chroma)
	largest := lastGroup[1<<log2-1]
	for i, value := range [2]int{x, y} {
		context := contextLastX + i*(contextLastY-contextLastX) + first
		class := int(lastGroup[value])
		for n := range class {
			c.bit(context+n>>shift, 1)
		}
		if class < int(largest) {
			c.bit(context+class>>shift, 0)
		}
	}
	for _, value := range [2]int{x, y} {
		if class := lastGroup[value]; class > 3 {
			c.plain(uint32(value-int(lastStart[class])), int(class-2)/2)
		}
	}
}

// coefficients writes the coefficients of a block. At least one coefficient must be other than zero.
//
// Parameters:
//   - values: the coefficients.
//   - log2: the binary logarithm of the size of the block.
//   - chroma: 0 for luma and 1 for chroma.
//   - o: the order of the coefficients.
func (c *coder) coefficients(values []int16, log2, chroma int, o order) {
	shape := &shapes[log2-2][o]
	groupShift := log2 - 2
	var filled uint64
	lastFilled := 0
	for i, g := range shape.groups {
		start := int(g>>groupShift)<<(log2+2) + int(g&(1<<groupShift-1))<<2
		var any int16
		for row := range 4 {
			line := values[start+row<<log2:][:4]
			any |= line[0] | line[1] | line[2] | line[3]
		}
		if any != 0 {
			filled |= 1 << g
			lastFilled = i
		}
	}
	last := lastFilled*16 + 15
	for values[shape.positions[last]] == 0 {
		last--
	}
	position := int(shape.positions[last])
	c.lastPosition(position&(1<<log2-1), position>>log2, log2, chroma, o)

	twoSeen := false // A coefficient of the last group had a level of more than 1.
	for i := lastFilled; i >= 0; i-- {
		group := shape.groups[i]
		pattern := neighbors(filled, group, groupShift)
		var levels [16]uint32
		var signs uint32
		count := 0
		next := i*16 + 15
		if i == lastFilled {
			value := values[position]
			levels[0], signs, count = magnitude(value), sign(value), 1
			next = last - 1
		} else if i > 0 {
			present := uint32(filled >> group & 1)
			c.bit(contextGroup+2*chroma+(pattern|pattern>>1)&1, present)
			if present == 0 {
				continue
			}
		}
		nonzero := &shape.nonzero[chroma][min(i, 1)][pattern]
		for n := next; n >= i*16; n-- {
			value := values[shape.positions[n]]
			if n > i*16 || i == 0 || count > 0 {
				c.bit(int(nonzero[n&15]), number(value != 0))
			}
			if value != 0 {
				levels[count&15] = magnitude(value)
				signs = signs<<1 | sign(value)
				count++
			}
		}
		if count > 0 {
			set := 0
			if i > 0 && chroma == 0 {
				set = 2
			}
			if twoSeen {
				set++
			}
			twoSeen = c.levels(levels[:count], signs, chroma, set)
		}
	}
}

// levels writes the levels and the signs of the coefficients of a group.
//
// Parameters:
//   - levels: the levels, which are the coefficients without the signs.
//   - signs: the signs. The bit for the last coefficient is the lowest.
//   - chroma: 0 for luma and 1 for chroma.
//   - set: the set of contexts.
//
// The result tells if one of the first coefficients has a level of more than 1.
func (c *coder) levels(levels []uint32, signs uint32, chroma, set int) bool {
	one := 1
	firstTwo := -1
	context := contextOne + 16*chroma + 4*set
	for i, level := range levels[:min(len(levels), flagsForTwo)] {
		if level > 1 {
			c.bit(context+one, 1)
			one = 0
			if firstTwo < 0 {
				firstTwo = i
			}
		} else {
			c.bit(context+one, 0)
			if one > 0 && one < 3 {
				one++
			}
		}
	}
	if firstTwo >= 0 {
		c.bit(contextTwo+4*chroma+set, number(levels[firstTwo] > 2))
	}
	c.plain(signs, len(levels))
	if firstTwo < 0 && len(levels) <= flagsForTwo {
		return false
	}
	rice := 0
	twos := 0
	for i, level := range levels {
		base := uint32(1)
		if i < flagsForTwo {
			base = 2
			if twos < flagsForThree {
				base = 3
			}
		}
		if level >= base {
			c.remainder(level-base, rice)
			if level > 3<<rice {
				rice = min(rice+1, 4)
			}
		}
		if level >= 2 {
			twos++
		}
	}
	return firstTwo >= 0
}

// remainder writes the part of a level that the flags do not give.
//
// Parameters:
//   - value: the remainder.
//   - rice: the number of bits without a prefix.
func (c *coder) remainder(value uint32, rice int) {
	prefix, length := remainderSize(value, rice)
	if c.counting {
		c.cost += cost(prefix+length) * oneBit
		return
	}
	c.plain(1<<prefix-2, prefix)
	if value >= 3<<rice {
		value -= 3 << rice
		value -= 1<<length - 1<<rice
	}
	c.plain(value&(1<<length-1), length)
}

// remainderSize gives the number of bits in the two parts of a remainder.
//
// Parameters: refer to [coder.remainder].
func remainderSize(value uint32, rice int) (prefix, length int) {
	if value < 3<<rice {
		return int(value>>rice) + 1, rice
	}
	// The length starts at rice, and each length has 1<<length values.
	length = bits.Len32(value-3<<rice+1<<rice) - 1
	return 4 + length - rice, length
}

// magnitude gives the level of a coefficient.
//
// Parameters:
//   - value: the coefficient.
func magnitude(value int16) uint32 {
	if value < 0 {
		return uint32(-int32(value))
	}
	return uint32(value)
}

// sign gives 1 for a negative coefficient.
//
// Parameters:
//   - value: the coefficient.
func sign(value int16) uint32 {
	return uint32(uint16(value) >> 15)
}

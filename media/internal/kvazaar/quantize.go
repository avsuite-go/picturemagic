// Copyright (c) 2021, Tampere University, ITU/ISO/IEC, project contributors
// Copyright 2026 The PictureMagic authors
// All rights reserved.
//
// Use of this source code is governed by the 3-clause BSD license in the file LICENSE of this directory.

// Changed: ported to Go from rdo.c, scalinglist.c and strategies/generic/quant-generic.c in Kvazaar 2.3.2.

package kvazaar

import "math"

// quantizer changes the coefficients of a block to levels.
type quantizer struct {
	lambda  float64 // The price of one bit, as a distortion.
	scale   int32   // The factor for the levels.
	inverse int32   // The factor for the coefficients.
	shift   int     // The number of bits of the levels, for a block with 32 samples on each side.
}

// These are the factors for the levels and the coefficients. The index is the quantizer, modulo 6.
var (
	levelScales = [6]int32{26214, 23302, 20560, 18396, 16384, 14564}
	valueScales = [6]int32{40, 45, 51, 57, 64, 72}
)

// newQuantizer makes a quantizer for the luma or for the chroma.
//
// Parameters:
//   - level: the strength of the quantization from 0 to 51.
//   - lambda: the price of one bit, as a distortion.
func newQuantizer(level int, lambda float64) quantizer {
	return quantizer{lambda: lambda, scale: levelScales[level%6], inverse: valueScales[level%6] << (level / 6), shift: 16 + level/6}
}

// simple changes the coefficients of a block to the nearest levels, with a tendency to smaller levels.
//
// Parameters:
//   - values: the coefficients, which the levels replace.
//   - log2: the binary logarithm of the size of the block.
func (q *quantizer) simple(values []int16, log2 int) {
	shift := q.shift + 5 - log2
	add := int64(171) << (shift - 9)
	for i, value := range values {
		level := int32((int64(magnitude(value))*int64(q.scale) + add) >> shift)
		if value < 0 {
			level = -level
		}
		values[i] = limit16(level)
	}
}

// restore changes levels to coefficients.
//
// Parameters:
//   - levels: the levels.
//   - values: the function writes the coefficients here.
//   - log2: the binary logarithm of the size of the block.
func (q *quantizer) restore(levels, values []int16, log2 int) {
	shift := log2 - 1
	add := int32(1) << (shift - 1)
	for i, level := range levels {
		if level == 0 {
			values[i] = 0
			continue
		}
		values[i] = limit16((int32(level)*q.inverse + add) >> shift)
	}
}

// levelState has the data that selects the contexts for the next level.
type levelState struct {
	set   int // The set of contexts.
	one   int // The context in the set for the flag of the level 2.
	two   int // The context in the set for the flag of the level 3.
	rice  int // The number of bits without a prefix.
	ones  int // The number of levels in the group that are not zero.
	twos  int // The number of levels in the group that are more than 1.
	first int // The first context for the flags of the level 2.
	next  int // The first context for the flags of the level 3.
}

// base gives the first level that the flags do not give.
func (s *levelState) base() uint32 {
	if s.ones >= flagsForTwo {
		return 1
	}
	if s.twos < flagsForThree {
		return 3
	}
	return 2
}

// add records a level that is not zero.
//
// Parameters:
//   - level: the level.
func (s *levelState) add(level uint32) {
	if level >= s.base() && level > 3<<s.rice {
		s.rice = min(s.rice+1, 4)
	}
	s.ones++
	if level > 1 {
		s.one = 0
		s.two = min(s.two+1, 2)
		s.twos++
	} else if s.one < 3 && s.one > 0 {
		s.one++
	}
}

// nextGroup prepares the state for the next group.
//
// Parameters:
//   - set: the set of contexts for the group.
func (s *levelState) nextGroup(set int) {
	if s.one == 0 {
		set++
	}
	s.set, s.one, s.two, s.rice, s.ones, s.twos = set, 1, 0, 0, 0, 0
}

// levelCost gives the cost of a level that is not zero, with its sign.
//
// Parameters:
//   - level: the level.
//   - s: the state before the level.
func (c *coder) levelCost(level uint32, s *levelState) int32 {
	const bit = int32(oneBit)
	rate := bit
	base := s.base()
	one, two := c.contexts[(s.first+4*s.set+s.one)%contextCount], c.contexts[(s.next+s.set+s.two)%contextCount]
	switch {
	case level >= base:
		prefix, length := remainderSize(level-base, s.rice)
		rate += int32(prefix+length) * bit
		if s.ones < flagsForTwo {
			rate += int32(bitCost[(one^1)&127])
			if s.twos < flagsForThree {
				rate += int32(bitCost[(two^1)&127])
			}
		}
	case level == 1:
		rate += int32(bitCost[one&127])
	case level == 2:
		rate += int32(bitCost[(one^1)&127]) + int32(bitCost[two&127])
	}
	return rate
}

// lastCosts calculates the cost of each class for the row or the column of the last coefficient.
//
// Parameters:
//   - context: the first context.
//   - log2: the binary logarithm of the size of the block.
//   - chroma: 0 for luma and 1 for chroma.
func (c *coder) lastCosts(context, log2, chroma int) (costs [10]float64) {
	first, shift := lastTables(log2, chroma)
	total := uint32(0)
	largest := lastGroup[1<<log2-1]
	for class := range largest + 1 {
		costs[class] = float64(total)
		if class < largest {
			state := c.contexts[context+first+int(class)>>shift]
			costs[class] += float64(bitCost[state])
			total += bitCost[state^1]
		}
		if class > 3 {
			costs[class] += float64(oneBit) * float64((class-2)>>1)
		}
	}
	return costs
}

// searchSpace has the costs of the coefficients of a block. The index is the position in the sequence of the coefficients.
type searchSpace struct {
	total   [32 * 32]float64 // The cost of the selected level, with the flag.
	zero    [32 * 32]float64 // The distortion of the level 0.
	flag    [32 * 32]float64 // The cost of the flag.
	groups  [64]float64      // The cost of the flag for each group.
	levels  [32 * 32]uint32  // The selected levels.
	ordered [32 * 32]int32   // The coefficients with the factor for the levels.
}

// search changes the coefficients of a block to the levels with the best relation between the size of the file and the distortion.
//
// Parameters:
//   - c: the coder with the present contexts.
//   - values: the coefficients, which the levels replace.
//   - log2: the binary logarithm of the size of the block.
//   - chroma: 0 for luma and 1 for chroma.
//   - o: the order of the coefficients.
//   - filledFlag: the context of the flag for a block with coefficients.
//   - space: memory for the function.
//
// The result tells if a level is other than zero.
func (q *quantizer) search(c *coder, values []int16, log2, chroma int, o order, filledFlag int, space *searchSpace) bool {
	shape := &shapes[log2-2][o]
	shift := q.shift + 5 - log2
	positions := shape.positions[:len(values)]
	round := int32(1) << (shift - 1)
	last := len(positions) - 1
	for ; last >= 0; last-- {
		scaled := int32(magnitude(values[positions[last]])) * q.scale
		if scaled+round >= 1<<shift {
			break
		}
	}
	if last < 0 {
		clear(values)
		return false
	}

	lambda := q.lambda
	lossScale := math.Ldexp(float64(oneBit), 2*(log2-7)) / float64(q.scale) / float64(q.scale)
	groupShift := log2 - 2
	lastFilled := last / 16
	state := levelState{one: 1, first: contextOne + 16*chroma, next: contextTwo + 4*chroma}
	if lastFilled > 0 && chroma == 0 {
		state.set = 2
	}
	var filled uint64
	base, uncoded := 0.0, 0.0
	for i := lastFilled; i >= 0; i-- {
		group := shape.groups[i]
		pattern := neighbors(filled, group, groupShift)
		nonzero := &shape.nonzero[chroma][min(i, 1)][pattern]
		var flags, flagOfFirst, coded, lost float64
		others := 0 // The number of levels that are not zero, without the first one of the group.
		present := false
		for n := min(last, i*16+15); n >= i*16; n-- {
			scaled := int32(magnitude(values[positions[n]])) * q.scale
			space.ordered[n] = scaled
			largest := uint32(scaled+round) >> shift
			loss := float64(scaled)
			zero := float64(float64(loss*loss) * lossScale)
			uncoded += zero

			level, flag, total := uint32(0), 0.0, math.MaxFloat64
			flagCost := 0.0
			if n != last {
				context := c.contexts[nonzero[n&15]%contextCount]
				if largest < 3 {
					flag = float64(lambda * float64(bitCost[context&127]))
					total = zero + flag
				}
				if largest > 0 {
					flagCost = float64(lambda * float64(bitCost[(context^1)&127]))
				}
			}
			if largest > 0 {
				for try := largest; try >= max(largest-1, 1); try-- {
					loss := float64(scaled - int32(try<<shift))
					now := float64(float64(loss*loss)*lossScale) + float64(lambda*float64(c.levelCost(try, &state)))
					now += flagCost
					if now < total {
						level, flag, total = try, flagCost, now
					}
				}
			}
			space.levels[n], space.total[n], space.zero[n], space.flag[n] = level, total, zero, flag
			base += total
			flags += flag
			if n == i*16 {
				flagOfFirst = flag
			}
			if level > 0 {
				state.add(level)
				present = true
				coded += total - flag
				lost += zero
				if n != i*16 {
					others++
				}
			}
		}
		if i > 0 {
			set := 2
			if i == 1 || chroma == 1 {
				set = 0
			}
			state.nextGroup(set)
		}
		space.groups[i] = 0
		if i == 0 {
			filled |= 1 << group
			break
		}
		context := c.contexts[contextGroup+2*chroma+(pattern|pattern>>1)&1]
		without := float64(lambda * float64(bitCost[context]))
		if !present {
			space.groups[i] = without
			base += without - flags
			continue
		}
		filled |= 1 << group
		if i == lastFilled {
			continue
		}
		if others == 0 {
			base -= flagOfFirst
			flags -= flagOfFirst
		}
		// Find if it is better to set all the levels of the group to zero.
		empty := base
		space.groups[i] = float64(lambda * float64(bitCost[context^1]))
		base += space.groups[i]
		empty += without
		empty += lost
		empty -= coded
		empty -= flags
		if empty < base {
			filled &^= 1 << group
			base = empty
			space.groups[i] = without
			for n := i * 16; n < i*16+16; n++ {
				if space.levels[n] != 0 {
					space.levels[n], space.total[n], space.flag[n] = 0, space.zero[n], 0
				}
			}
		}
	}

	filledState := c.contexts[filledFlag]
	best := uncoded + float64(lambda*float64(bitCost[filledState]))
	base += float64(lambda * float64(bitCost[filledState^1]))
	count := q.findLast(c, space, shape, log2, chroma, o, last, filled, base, best)
	for n, position := range positions {
		level := int16(0)
		if n < count {
			level = int16(space.levels[n])
			if values[position] < 0 {
				level = -level
			}
		}
		values[position] = level
	}
	return count > 0
}

// findLast finds the best position for the last level that is not zero.
//
// Parameters:
//   - c: the coder with the present contexts.
//   - space: the costs of the coefficients.
//   - shape: the tables for the block.
//   - log2, chroma, o: refer to [quantizer.search].
//   - last: the last position with a level.
//   - filled: the groups with levels.
//   - base: the cost of all the levels.
//   - best: the cost of a block without levels.
//
// The result is the number of positions before the end of the levels.
func (q *quantizer) findLast(c *coder, space *searchSpace, shape *blockShape, log2, chroma int, o order, last int, filled uint64,
	base, best float64) int {
	count := 0
	columns, rows := c.lastCosts(contextLastX, log2, chroma), c.lastCosts(contextLastY, log2, chroma)
	for i := last / 16; i >= 0; i-- {
		base -= space.groups[i]
		if filled>>shape.groups[i]&1 == 0 {
			continue
		}
		for n := min(last, i*16+15); n >= i*16; n-- {
			if space.levels[n] == 0 {
				base -= space.flag[n]
				continue
			}
			x, y := int(shape.positions[n])&(1<<log2-1), int(shape.positions[n])>>log2
			if o == orderVertical {
				x, y = y, x
			}
			total := base + float64(q.lambda*(columns[lastGroup[x]]+rows[lastGroup[y]])) - space.flag[n]
			if total < best {
				count, best = n+1, total
			}
			if space.levels[n] > 1 {
				return count
			}
			base -= space.total[n]
			base += space.zero[n]
		}
	}
	return count
}

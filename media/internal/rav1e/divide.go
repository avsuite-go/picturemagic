// Copyright (c) 2017-2023, The rav1e contributors. All rights reserved
// Copyright 2026 The PictureMagic authors
//
// This source code is subject to the terms of the BSD 2 Clause License. It is in the file LICENSE of this directory.

// Changed: ported to Go from encoder.rs and rdo.rs in rav1e 0.8.0.

package rav1e

import "math"

// codeBlock codes a block with the selected modes.
//
// Parameters:
//   - b: the block.
//   - c: the modes.
//   - mayBeEmpty: use the flag for a block without coefficients, if possible.
func (t *tile) codeBlock(b block, c *choice, mayBeEmpty bool) {
	empty := c.empty && mayBeEmpty
	smooth := [2]bool{t.nearSmooth(b, 0), t.nearSmooth(b, 1)}
	t.setSegment(b, c.segment)
	t.writeSkip(t.writer(), b, empty)
	to := t.writer()
	t.writeModes(to, b, c)
	for plane := range t.planes {
		g := c.lumaGuess()
		if plane > 0 {
			g = c.chromaGuess(plane)
		}
		g.smooth = smooth[min(plane, 1)]
		if plane == 1 && c.chroma == modeLuma {
			x, y, _ := t.inPlane(&b, 0)
			_, _, size := t.inPlane(&b, 1)
			luma := &t.planes[0]
			lumaDifferences(t.memory.luma[:], luma.plane, luma.left+x, luma.top+y, size, t.Sampling)
		}
		r := &t.memory.special[0]
		if empty {
			t.code(&b, plane, g, nil, r)
			t.setLevels(&spot{plane: plane, x: b.x, y: b.y, w: b.width() / unitSide, h: b.height() / unitSide}, 0)
			continue
		}
		t.code(&b, plane, g, &t.quantizers[c.segment][plane], r)
		t.writeResult(to, &b, plane, c.luma, r)
	}
}

// position is a state of a [tile] to which it can go back.
type position struct {
	state
	before, after place
}

// mark returns the present position.
func (t *tile) mark() position {
	return position{t.save(), t.before.place(), t.after.place()}
}

// goBack goes back to an earlier position.
//
// Parameters:
//   - p: the position.
func (t *tile) goBack(p *position) {
	t.load(&p.state)
	t.before.back(p.before)
	t.after.back(p.after)
}

// addDivision writes the method to divide a block, and returns its cost.
//
// Parameters:
//   - b: the block.
//   - d: the method.
func (t *tile) addDivision(b block, d division) float64 {
	to := t.writer()
	before := to.cost()
	t.writeDivision(to, b, d)
	return t.costOf(to.cost()-before, 0)
}

// plan is a method to divide a block, with the modes of its parts.
type plan struct {
	division division
	cost     float64
	choices  []choice
}

// options tells how the program can divide a block.
//
// Parameters:
//   - b: the block.
func (t *tile) options(b block) (must, can bool) {
	if b.w != b.h {
		return false, false
	}
	half := b.width() / unitSide / 2
	must = b.w > t.limits.most || b.x+half >= t.columns || b.y+half >= t.rows
	return must, must || b.w > t.limits.least
}

// children returns the parts of a block that start in the tile.
//
// Parameters:
//   - b: the block.
//   - d: the method to divide the block.
func (t *tile) children(b block, d division) (list []block) {
	part, columns, rows := d.parts(b.shape)
	for i := range columns * rows {
		child := block{b.x + i%columns*part.width()/unitSide, b.y + i/columns*part.height()/unitSide, part}
		if child.x < t.columns && child.y < t.rows {
			list = append(list, child)
		}
	}
	return list
}

// divide codes a block that is fully in the tile. It selects the method to divide the block before it codes the parts.
//
// Parameters:
//   - b: the block.
//   - known: the modes of the block, or nil if they are not known.
func (t *tile) divide(b block, known *choice) {
	must, can := t.options(b)
	p := plan{division: divideFour}
	if !must {
		p.division = divideNot
		if known != nil {
			p = plan{divideNot, known.cost, []choice{*known}}
		}
		if can {
			p = t.compare(b, known)
		}
	}
	t.addDivision(b, p.division)
	if p.division == divideNot {
		if p.choices == nil {
			// This is after addDivision, because that function changes the probabilities.
			p.choices = []choice{t.decide(b)}
		}
		t.codeBlock(b, &p.choices[0], false)
		t.setDivision(b, b.shape)
		return
	}
	for i, child := range t.children(b, divideFour) {
		if p.choices == nil {
			t.divide(child, nil)
		} else {
			t.divide(child, &p.choices[i])
		}
	}
}

// compare selects between a block and its four parts.
//
// Parameters:
//   - b: the block.
//   - known: the modes of the block, or nil if they are not known.
func (t *tile) compare(b block, known *choice) plan {
	best := plan{cost: math.MaxFloat64}
	if known != nil {
		best = plan{divideNot, known.cost, []choice{*known}}
	}
	start := t.mark()
	if p, ok := t.planFour(b, best.cost); ok && p.cost < best.cost {
		best = p
	}
	t.goBack(&start)
	if known == nil {
		if c := t.decide(b); c.cost < best.cost {
			best = plan{divideNot, c.cost, []choice{c}}
		}
		t.goBack(&start)
	}
	return best
}

// planFour selects the modes for the four parts of a block.
//
// Parameters:
//   - b: the block.
//   - limit: the function stops if the cost of the parts is larger.
func (t *tile) planFour(b block, limit float64) (p plan, ok bool) {
	p.division = divideFour
	cost, sum := t.addDivision(b, divideFour), 0.0
	for _, child := range t.children(b, divideFour) {
		c := t.decide(child)
		sum += c.cost
		if sum > limit {
			return p, false
		}
		t.writeDivision(t.writer(), child, divideNot)
		t.codeBlock(child, &c, true)
		p.choices = append(p.choices, c)
	}
	p.cost = cost + sum
	return p, true
}

// join codes a block at the end of the tile. It tries all sizes, from the smallest one. It returns the cost, and the modes of the
// block if the best method does not divide the block.
//
// Parameters:
//   - b: the block.
//   - limit: the function can stop if the cost is larger.
func (t *tile) join(b block, limit float64) (float64, *choice) {
	must, can := t.options(b)
	best := plan{cost: math.MaxFloat64, division: divideFour}
	start := t.mark()
	if !must {
		cost := 0.0
		if b.w == b.h {
			cost = t.addDivision(b, divideNot)
		}
		c := t.decide(b)
		best = plan{divideNot, c.cost + cost, []choice{c}}
		if !can {
			t.codeBlock(b, &c, true)
		}
	}
	if can {
		for _, d := range t.methods(b) {
			t.goBack(&start)
			p, ok := t.joinParts(b, d, best.cost, limit, must)
			if ok && p.cost < best.cost {
				if d == divideFour {
					p.choices = nil
				}
				best = p
			}
		}
		if best.division != divideFour {
			t.goBack(&start)
			t.addDivision(b, best.division)
			for i, child := range t.children(b, best.division) {
				t.codeBlock(child, &best.choices[i], true)
			}
		}
	}
	if b.w == b.h && best.division != divideFour {
		part, _, _ := best.division.parts(b.shape)
		t.setDivision(b, part)
	}
	if best.division != divideNot {
		return best.cost, nil
	}
	return best.cost, &best.choices[0]
}

// methods returns the methods to divide a block that [tile.join] tries.
//
// Parameters:
//   - b: the block.
func (t *tile) methods(b block) (list []division) {
	side := b.width() / unitSide
	if b.x+side > t.columns || b.y+side > t.rows {
		if b.x+side/2 < t.columns {
			list = append(list, divideRows)
		}
		if b.y+side/2 < t.rows && t.Sampling != Sampling422 {
			list = append(list, divideColumns)
		}
	}
	return append(list, divideFour)
}

// joinParts codes the parts of a block, and returns the cost and the modes.
//
// Parameters:
//   - b: the block.
//   - d: the method to divide the block.
//   - least, limit: the function stops if the cost is not smaller than these values.
//   - must: the function must not stop.
func (t *tile) joinParts(b block, d division, least, limit float64, must bool) (p plan, ok bool) {
	p = plan{division: d, cost: t.addDivision(b, d)}
	for _, child := range t.children(b, d) {
		cost, c := t.join(child, least)
		if cost == math.MaxFloat64 {
			continue
		}
		p.cost += cost
		if !must && (p.cost >= least || p.cost >= limit) {
			return p, false
		}
		if c != nil {
			p.choices = append(p.choices, *c)
		}
	}
	return p, true
}

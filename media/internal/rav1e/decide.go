// Copyright (c) 2017-2023, The rav1e contributors. All rights reserved
// Copyright 2026 The PictureMagic authors
//
// This source code is subject to the terms of the BSD 2 Clause License. It is in the file LICENSE of this directory.

// Changed: ported to Go from rdo.rs in rav1e 0.8.0.

package rav1e

import (
	"math"
	"slices"
)

// trialModes has the modes of the luma in the order of their importance.
var trialModes = [lumaModes]mode{
	modeMean, modeHorizontal, modeVertical, modeSmooth, modeSmoothHorizontal, modeSmoothVertical, modePaeth,
	mode45, mode135, mode113, mode157, mode203, mode67,
}

// modesToTry is the number of modes that the encoder tries fully.
const modesToTry = 3

// likelyModes returns the modes of the luma that have the best estimates.
//
// Parameters:
//   - b: the block.
//   - smooth: a block above or on the left uses a smooth mode.
func (t *tile) likelyModes(b *block, smooth bool) []mode {
	table := t.table(t.modeTable(*b), lumaModes)
	probability := func(m mode) int {
		high, low := 32768, 0
		if m > 0 {
			high = int(table[m-1])
		}
		if int(m) < len(table) {
			low = int(table[m])
		}
		return high>>6 - low>>6
	}
	modes := trialModes
	slices.SortStableFunc(modes[:], func(a, b mode) int { return probability(b) - probability(a) })

	// The most probable mode does not need an estimate.
	others := modes[modesToTry/2:]
	left, top, size := t.inPlane(b, 0)
	coded := &t.planes[0]
	t.predictor.load(coded, b, size, 0, 0, left, top, size, t.Depth, needAboveRight|needBelowLeft)
	at := coded.at(coded.left+left, coded.top+top)
	var costs [lumaModes]uint32
	for _, m := range others {
		t.predictor.predict(coded.plane, size, guess{mode: m, angle: modeAngles[m], smooth: smooth}, nil, t.Depth)
		costs[m] = roughCost(t.source[0].samples[at:], coded.samples[at:], coded.stride, size)
	}
	slices.SortStableFunc(others, func(a, b mode) int { return int(costs[a]) - int(costs[b]) })
	return modes[:modesToTry]
}

// decision selects the modes for a block.
type decision struct {
	*tile
	block  *block
	smooth [2]bool // A block above or on the left uses a smooth mode. The index is 0 for the luma, or 1 for the chroma.
	best   choice
}

// resultOf returns the result of a mode for a plane. It keeps the result for later calls.
//
// Parameters:
//   - plane: the plane.
//   - g: the mode.
//   - change: the change of the angle.
func (d *decision) resultOf(plane int, g guess, change int) *result {
	r := &d.memory.results[plane][int(g.mode)*angleChanges+change+largestChange]
	if !r.done {
		d.measure(plane, g, r)
	}
	return r
}

// measure codes a plane of the block and computes the error.
//
// Parameters:
//   - plane: the plane.
//   - g: the mode.
//   - r: the result.
func (d *decision) measure(plane int, g guess, r *result) {
	g.smooth = d.smooth[min(plane, 1)]
	d.code(d.block, plane, g, &d.quantizers[d.best.segment][plane], r)
	r.error, r.done = d.error(d.block, plane), true
}

// try computes the cost of a selection of modes, and keeps it if it is better than the best one.
//
// Parameters:
//   - c: the modes.
func (d *decision) try(c choice) {
	results := [3]*result{d.resultOf(0, c.lumaGuess(), c.lumaChange)}
	for i := range 2 {
		if c.chroma == modeLuma {
			results[i+1] = &d.memory.special[i]
			d.measure(i+1, c.chromaGuess(i+1), results[i+1])
		} else {
			results[i+1] = d.resultOf(i+1, c.chromaGuess(i+1), c.chromaChange)
		}
	}

	start := d.save()
	d.trials.reset()
	before := d.trials.cost()
	if d.block.w == d.block.h && c.chroma != modeLuma { // rav1e does not count the division for this mode.
		d.writeDivision(d.trials, *d.block, divideNot)
	}
	d.writeSkip(d.trials, *d.block, false)
	d.writeModes(d.trials, *d.block, &c)
	sum := uint64(0)
	c.empty = true
	for plane, r := range results {
		d.writeResult(d.trials, d.block, plane, c.luma, r)
		sum += r.error
		c.empty = c.empty && r.empty()
	}
	c.cost = d.costOf(d.trials.cost()-before, sum)
	d.load(&start)
	if c.cost < d.best.cost {
		d.best = c
	}
}

// costOf joins a size and an error.
//
// Parameters:
//   - size: the size in units of 1/8 bit.
//   - e: the error.
func (f *frame) costOf(size int, e uint64) float64 {
	return math.FMA(f.quality.lambda, float64(size)/8, float64(e))
}

// decide selects the modes for a block.
//
// Parameters:
//   - b: the block.
func (t *tile) decide(b block) choice {
	d := &decision{tile: t, block: &b, smooth: [2]bool{t.nearSmooth(b, 0), t.nearSmooth(b, 1)}}
	for i := range t.memory.results {
		for k := range t.memory.results[i] {
			t.memory.results[i][k].done = false
		}
	}
	modes := t.likelyModes(&b, d.smooth[0])
	d.best = choice{cost: math.MaxFloat64, segment: t.segments.of(t.activity.of(t.left+b.x, t.top+b.y, b.shape))}
	t.setSegment(b, d.best.segment)
	for _, m := range modes {
		c := choice{luma: m, chroma: m, segment: d.best.segment}
		d.try(c)
		if m != modeMean {
			c.chroma = modeMean
			d.try(c)
		}
	}

	// Try other angles.
	d.tryAngles(d.best.luma, func(c *choice) *int { return &c.lumaChange })
	d.tryAngles(d.best.chroma, func(c *choice) *int { return &c.chromaChange })

	if fromLuma(b.shape) {
		if factors := d.lumaFactors(); factors != [2]int{} {
			c := d.best
			c.chroma, c.chromaChange, c.factors = modeLuma, 0, factors
			d.try(c)
		}
	}
	t.inBlock(b, func(c *cell) { c.mode = d.best.luma })
	return d.best
}

// tryAngles tries all changes of an angle.
//
// Parameters:
//   - m: the mode with the angle.
//   - change: returns the change of the angle in a selection.
func (d *decision) tryAngles(m mode, change func(*choice) *int) {
	if !m.directional() {
		return
	}
	for v := -largestChange; v <= largestChange; v++ {
		c := d.best
		if *change(&c) != v {
			*change(&c) = v
			d.try(c)
		}
	}
}

// lumaFactors returns the best factors to predict the chroma from the luma. The factors are 0 if this mode is not good.
func (d *decision) lumaFactors() (factors [2]int) {
	b, memory := d.block, &d.memory
	g := d.best.lumaGuess()
	g.smooth = d.smooth[0]
	d.code(b, 0, g, &d.quantizers[d.best.segment][0], &memory.special[0]) // Get the samples of the decoder again.
	left, top, size := d.inPlane(b, 1)
	x, y, _ := d.inPlane(b, 0)
	luma := &d.planes[0]
	lumaDifferences(memory.luma[:], luma.plane, luma.left+x, luma.top+y, size, d.Sampling)
	for i := range factors {
		coded := &d.planes[i+1]
		d.predictor.load(coded, b, size, 0, 0, left, top, size, d.Depth, 0)
		image, decoder, width, height := d.visible(b, i+1)
		cost := func(factor int) uint64 {
			d.predictor.predict(coded.plane, size, guess{mode: modeLuma, factor: factor}, memory.luma[:], d.Depth)
			return squares(image, decoder, coded.stride, width, height)
		}
		least := cost(0)
		for v, limit := 1, 2; v <= 16; v++ {
			plus, minus := cost(v), cost(-v)
			if plus < least {
				least, factors[i] = plus, v
				limit += 2
			}
			if minus < least {
				least, factors[i] = minus, -v
				limit += 2
			}
			if limit < v {
				break
			}
		}
	}
	return factors
}

// Copyright (c) 2017-2023, The rav1e contributors. All rights reserved
// Copyright 2026 The PictureMagic authors
//
// This source code is subject to the terms of the BSD 2 Clause License. It is in the file LICENSE of this directory.

// Changed: ported to Go from activity.rs, segmentation.rs and util/kmeans.rs in rav1e 0.8.0.

package rav1e

import (
	"math/bits"
	"slices"
)

// activitySide is the side of the blocks that have an activity.
const activitySide = 8

// activity has the factors for the errors in the blocks of an image. An error in a smooth block is easier to see.
type activity struct {
	width, height int
	weights       []weight // The weights of the blocks.
	mean          weight   // A factor that makes the mean of all weights 1.
}

// newActivity computes the factors.
//
// Parameters:
//   - luma: the luma of the image.
//   - depth: the bit depth.
func newActivity(luma *plane, depth int) *activity {
	a := &activity{width: luma.width / activitySide, height: luma.height / activitySide}
	a.weights = make([]weight, a.width*a.height)
	sum := int64(0)
	for i := range a.weights {
		at := luma.at(i%a.width*activitySide, i/a.width*activitySide)
		var total, squares uint64
		for y := range activitySide {
			for _, v := range luma.samples[at+y*luma.stride:][:activitySide] {
				total += uint64(v)
				squares += uint64(v) * uint64(v)
			}
		}
		variance := uint32(squares - (total*total+32)>>6)
		a.weights[i] = weight(boost(uint32(sameWeight), variance, variance, depth))
		sum += int64(logarithm11(uint32(a.weights[i])))
	}
	mean := int64(2*weightBits<<11) - sum/int64(len(a.weights))
	a.mean = weight(max(min(power2(fixed(mean)<<(57-11)), largestWeight), 1))
	return a
}

// boost makes an error larger if the block is smooth.
//
// Parameters:
//   - v: the error.
//   - a, b: the variances of the block in the two images.
//   - depth: the bit depth.
func boost(v, a, b uint32, depth int) uint32 {
	const c1, c2, c3 = 3355, 16128, 12338
	const factor = (c1<<15/c3 + 1) >> 1
	va, vb := uint64(a>>(2*(depth-8))), uint64(b>>(2*(depth-8)))

	// Compute the reciprocal of a square root. Use an approximation with a polynomial.
	x := c1*c1 + va*vb
	shift := (bits.Len64(x)-1)&^1 - 14
	var t int32
	if shift > 0 {
		t = int32(uint16(x >> shift))
	} else {
		t = int32(uint16(x << -shift))
	}
	t -= 32768
	root := uint64(23557 + (t*(-13490+t*6711>>15))>>15)
	return uint32(uint64(v) * (factor * (va + vb + c2) * root >> 14) >> (14 + (shift+16)>>1))
}

// of returns the mean factor for a block.
//
// Parameters:
//   - x, y: the position of the block, in units of 8 samples.
//   - size: the size of the block.
func (a *activity) of(x, y int, size shape) weight {
	right, bottom := min(x+size.width()/activitySide, a.width), min(y+size.height()/activitySide, a.height)
	sum := uint64(0)
	base := uint64(sameWeight.times(a.mean))
	for row := y; row < bottom; row++ {
		for _, w := range a.weights[row*a.width+x : row*a.width+right] {
			sum += base * uint64(w)
		}
	}
	count := uint64((right-x)*(bottom-y)) << weightBits
	return weight((sum + count/2) / count)
}

// mostSegments is the largest number of segments.
const mostSegments = 8

// segments divides the blocks of an image into groups. Each group has its own quantizer.
type segments struct {
	changes []int                    // The differences of the quantizers from the quantizer of the image.
	limits  [mostSegments - 1]weight // The limits between the activities of the segments.
}

// newSegments selects the segments.
//
// Parameters:
//   - a: the activity of the image.
//   - base: the quantizer of the image.
//   - depth: the bit depth.
func newSegments(a *activity, base, depth int) *segments {
	logarithms := make([]int16, len(a.weights))
	for i, w := range a.weights {
		logarithms[i] = int16(logarithm11(uint32(sameWeight.times(w).times(a.mean))) - weightBits<<11)
	}
	slices.Sort(logarithms)

	// Use the number of segments that has the most equal distances between the segments.
	var best []int16
	least := int64(-1)
	for count := mostSegments; count >= 3; count-- {
		centers := cluster(logarithms, count)
		sum, squares := int64(0), int64(0)
		for i := range count - 1 {
			sum += int64(centers[i+1]) - int64(centers[i])
		}
		mean := sum / int64(count-1)
		for i := range count - 1 {
			d := int64(centers[i+1]) - int64(centers[i]) - mean
			squares += d * d
		}
		if least < 0 || squares <= least {
			best, least = centers, squares
		}
	}

	s := &segments{}
	steps := &otherSteps[(depth-8)/2]
	step := logarithm(int64(steps[base]))
	slices.Reverse(best)
	for _, center := range best {
		q := nearest(power2(step-fixed(center)<<(57-11-1)), steps)
		s.changes = append(s.changes, max(max(q, 1)-base, 1-base))
	}
	at := func(i int) uint64 { return uint64(steps[max(min(base+int(int8(s.changes[i])), 255), 0)]) }
	for i := range len(s.changes) - 1 {
		s.limits[i] = ratio(uint64(steps[base])*uint64(steps[base]), at(i)*at(i+1))
	}
	return s
}

// of returns the segment for a block.
//
// Parameters:
//   - w: the mean factor of the block.
func (s *segments) of(w weight) int {
	for i, limit := range s.limits {
		if w >= limit {
			return i
		}
	}
	return len(s.limits)
}

// group is a set of sequential values.
type group struct {
	from, to int
	sum      int64
}

// move puts the end or the start of a group at a limit.
//
// Parameters:
//   - values: all values.
//   - i: the present position of the end or the start.
//   - sum: the sum of the values. The function changes it.
//   - before: 1 if the values before the position are in the group, or -1.
//   - outside: tells if a value is after the limit.
func move(values []int16, i int, sum *int64, before int64, outside func(int16) bool) int {
	for i > 0 && outside(values[i-1]) {
		i--
		*sum -= before * int64(values[i])
	}
	for i < len(values) && !outside(values[i]) {
		*sum += before * int64(values[i])
		i++
	}
	return i
}

// cluster finds the centers of groups of values with the k-means algorithm.
//
// Parameters:
//   - values: the values in increasing order.
//   - count: the number of groups.
func cluster(values []int16, count int) []int16 {
	centers := make([]int16, count)
	groups := make([]group, count)
	for i := range groups {
		at := i * (len(values) - 1) / (count - 1)
		centers[i] = values[at]
		groups[i] = group{from: at, to: at}
	}
	groups[count-1].to = len(values)
	groups[count-1].sum = int64(centers[count-1])

	for range 2 * bits.Len(uint(len(values))) {
		for i := range count - 1 {
			limit := int16((int64(centers[i]) + int64(centers[i+1]) + 1) >> 1)
			a, b := &groups[i], &groups[i+1]
			a.to = move(values, a.to, &a.sum, 1, func(v int16) bool { return v > limit })
			b.from = move(values, b.from, &b.sum, -1, func(v int16) bool { return v >= limit })
		}
		changed := false
		for i, g := range groups {
			size := int64(g.to - g.from)
			if size == 0 {
				continue
			}
			center := int16((g.sum + size>>1) / size)
			changed = changed || center != centers[i]
			centers[i] = center
		}
		if !changed {
			break
		}
	}
	return centers
}

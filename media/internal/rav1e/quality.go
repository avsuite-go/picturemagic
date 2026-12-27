// Copyright (c) 2017-2023, The rav1e contributors. All rights reserved
// Copyright 2026 The PictureMagic authors
//
// This source code is subject to the terms of the BSD 2 Clause License. It is in the file LICENSE of this directory.

// Changed: ported to Go from quantize/mod.rs and rate.rs in rav1e 0.8.0.

package rav1e

import (
	"math"
	"math/big"
	"math/bits"
)

// weight is a factor for errors, with 14 bits after the point.
type weight uint32

// These are the limits of a [weight].
const (
	weightBits           = 14
	sameWeight    weight = 1 << weightBits
	largestWeight        = 1<<28 - 1
)

// ratio returns the weight for a fraction.
//
// Parameters:
//   - numerator, denominator: the fraction.
func ratio(numerator, denominator uint64) weight {
	return weight(min((numerator<<weightBits+denominator/2)/denominator, largestWeight))
}

// times multiplies two weights.
//
// Parameters:
//   - other: the second weight.
func (w weight) times(other weight) weight {
	return weight(max(min((uint64(w)*uint64(other)+1<<(weightBits-1))>>weightBits, largestWeight), 1))
}

// of multiplies an error by the weight.
//
// Parameters:
//   - v: the error.
func (w weight) of(v uint64) uint64 {
	return (uint64(w)*v + 1<<(weightBits-1)) >> weightBits
}

// nearest returns the quantizer that has a step near to a value.
//
// Parameters:
//   - step: the value.
//   - steps: the steps of all quantizers.
func nearest(step int64, steps *[256]uint16) int {
	if step < int64(steps[0]) {
		return 0
	}
	if step >= int64(steps[255]) {
		return 255
	}
	low, high := 0, 255 // steps[low] is not larger than the value. steps[high] is larger.
	for high-low > 1 {
		if mid := (low + high) / 2; int64(steps[mid]) <= step {
			low = mid
		} else {
			high = mid
		}
	}
	// The limit is the geometric mean of the two steps.
	if step*step < int64(steps[low])*int64(steps[high]) {
		return low
	}
	return high
}

// quality has the values that control the size and the quality of an image.
type quality struct {
	base    int       // The quantizer for the luma.
	first   [3]int    // The differences of the quantizers for the first coefficient. The index is the plane.
	other   [3]int    // The differences of the quantizers for the other coefficients. The index is the plane.
	step    int64     // The step for the filters, multiplied by 8.
	lambda  float64   // The error that is as bad as one bit.
	weights [3]weight // The weights of the errors. The index is the plane.
}

// chromaOffsets returns the logarithms of the factors for the steps of the two chroma planes.
//
// Parameters:
//   - step: the logarithm of the step.
//   - sampling: the sampling of the chroma.
func chromaOffsets(step fixed, sampling Sampling) (cb, cr fixed) {
	x := max(step, 0)
	var y fixed
	switch sampling {
	case Sampling420:
		y = x>>2 + x>>6
	case Sampling422:
		y = x>>3 + x>>4 - x>>7
	default:
		y = x>>4 + x>>5 + x>>8
	}
	return logarithm(7) - logarithm(4) - y, logarithm(5) - logarithm(4) - y
}

// newQuality computes the values for an image.
//
// Parameters:
//   - quantizer: the quantizer that the user selected.
//   - depth: the bit depth.
//   - sampling: the sampling of the chroma.
//   - activity: the logarithm of the mean factor for the activity of the image.
func newQuality(quantizer, depth int, sampling Sampling, activity fixed) *quality {
	firsts, others := &firstSteps[(depth-8)/2], &otherSteps[(depth-8)/2]
	unit := fixedOf(3 + depth - 8)

	// Use the mean of the steps for the two kinds of coefficients.
	step := int64(others[quantizer])
	target := (logarithm(step) + logarithm(int64(firsts[nearest(step, firsts)])) - 2*unit + 1) >> 1
	numerator, denominator := 33810170.0, 86043287.0 // An image that is not in a video uses a smaller step.
	target = (target+1<<11)>>12*4096 - fixed(numerator/denominator*(1<<57))

	q := &quality{step: power2(target + fixedOf(3))}
	cb, cr := chromaOffsets(target+activity, sampling)
	for plane, offset := range [3]fixed{0, cb, cr} {
		step := power2(target + offset + activity + unit)
		first, other := nearest(step, firsts), nearest(step, others)
		if plane == 0 {
			q.base = max(other, 1)
		}
		low, high := max(q.base-63, 1), min(q.base+63, 255)
		q.first[plane] = max(min(first, high), low) - q.base
		q.other[plane] = max(min(other, high), low) - q.base
		w := float64(power2(-offset*2+fixedOf(16))) / 65536
		q.weights[plane] = ratio(uint64(w*(1<<(weightBits+1))), 1<<(weightBits+1))
	}
	ln2 := math.Ln2 // A variable, because a constant has more digits.
	q.lambda = ln2 / 6 * exponential(float64(target+activity)*(2*ln2/(1<<57))) * float64(int(1)<<(2*(depth-8)))
	return q
}

// divider divides numbers by a constant with a multiplication.
type divider struct {
	factor, offset uint64
	shift          uint8
}

// newDivider makes a divider.
//
// Parameters:
//   - by: the constant.
func newDivider(by uint32) divider {
	shift := bits.Len32(by) - 1
	if by&(by-1) == 0 {
		return divider{1<<32 - 1, 1<<32 - 1, uint8(shift)}
	}
	factor := uint64(1) << (shift + 32) / uint64(by)
	if uint64(uint32(factor*uint64(by)+uint64(by))) <= 1<<shift {
		return divider{factor + 1, 0, uint8(shift)}
	}
	return divider{factor, factor, uint8(shift)}
}

// divide returns the quotient of a number and the constant.
//
// Parameters:
//   - v: the number.
func (d *divider) divide(v uint32) uint32 {
	return uint32((d.factor*uint64(v) + d.offset) >> 32 >> (d.shift & 31))
}

// quantizer converts coefficients to levels, and levels to coefficients.
type quantizer struct {
	first, other            uint32 // The steps.
	firstDivider, divider   divider
	firstOffset             uint32
	zeroOffset, levelOffset uint32 // The offsets after a zero, and after other levels.
	endOffset               uint32 // The offset for the last coefficient.
}

// newQuantizer makes a quantizer.
//
// Parameters:
//   - first: the quantizer for the first coefficient.
//   - other: the quantizer for the other coefficients.
//   - depth: the bit depth.
func newQuantizer(first, other, depth int) quantizer {
	at := func(steps *[3][256]uint16, i int) uint32 { return uint32(steps[(depth-8)/2][max(min(i, 255), 0)]) }
	a, b := at(&firstSteps, first), at(&otherSteps, other)
	return quantizer{
		first: a, other: b,
		firstDivider: newDivider(a), divider: newDivider(b),
		firstOffset: a * 109 / 256,
		zeroOffset:  b * 98 / 256, levelOffset: b * 109 / 256,
		endOffset: b * 88 / 256,
	}
}

// scaleOf returns the number of bits that make the coefficients of a large transform smaller.
//
// Parameters:
//   - size: the size of the transform.
func scaleOf(size shape) uint8 {
	switch samples := size.w + size.h; {
	case samples <= 8:
		return 0
	case samples <= 10:
		return 1
	}
	return 2
}

// quantize converts coefficients to levels. It returns the number of coefficients to the last one that is not 0.
//
// Parameters:
//   - in: the coefficients, in columns.
//   - out: the memory for the levels.
//   - size: the size of the transform.
func (q *quantizer) quantize(in, out []int32, size shape) int {
	order := scanOf(size)
	scale := scaleOf(size)
	in, out = in[:len(order)], out[:len(order)]
	clear(out)
	out[0] = withSign(q.firstDivider.divide(magnitude(in[0])<<scale+q.firstOffset), in[0])

	limit := int32((q.other - q.endOffset + 1<<scale - 1) >> scale)
	end := len(order) - 1
	for ; end > 0; end-- {
		if v := in[order[end]]; v >= limit || v <= -limit {
			break
		}
	}
	if end == 0 {
		if out[0] == 0 {
			return 0
		}
		return 1
	}

	// After a zero, the next level is easier to be a zero.
	afterZero := false
	for _, at := range order[1 : end+1] {
		v := magnitude(in[at]) << scale
		level := q.divider.divide(v)
		offset := q.zeroOffset
		if level > 1 || level == 1 && !afterZero {
			offset = q.levelOffset
		}
		if v+offset >= (level+1)*q.other {
			level++
		}
		if level == 0 {
			afterZero = true
		} else if level > 1 {
			afterZero = false
		}
		out[at] = withSign(level, in[at])
	}
	return end + 1
}

// restore converts levels to coefficients.
//
// Parameters:
//   - in: the levels, in columns.
//   - out: the memory for the coefficients.
//   - size: the size of the transform.
//   - depth: the bit depth.
func (q *quantizer) restore(in, out []int32, size shape, depth int) {
	scale := scaleOf(size)
	step := int32(q.first)
	for i, v := range in {
		v *= step
		v = (v + v>>31&(1<<scale-1)) >> scale
		if depth == 8 {
			v = int32(int16(v))
		}
		out[i] = v
		step = int32(q.other)
	}
}

// magnitude returns a number without its sign.
//
// Parameters:
//   - v: the number.
func magnitude(v int32) uint32 {
	return uint32((v ^ v>>31) - v>>31)
}

// withSign returns a number with the sign of a different one.
//
// Parameters:
//   - v: the number.
//   - sign: the number with the sign.
func withSign(v uint32, sign int32) int32 {
	mask := sign >> 31
	return (int32(v) ^ mask) - mask
}

// exponential returns e to the power of a number. The result is the nearest one on all computers.
//
// Parameters:
//   - v: the exponent.
func exponential(v float64) float64 {
	const precision = 256
	x := new(big.Float).SetPrec(precision).SetFloat64(v)
	sum := big.NewFloat(1).SetPrec(precision)
	term := big.NewFloat(1).SetPrec(precision)
	for i := 1; i < 200; i++ {
		term.Quo(term.Mul(term, x), new(big.Float).SetPrec(precision).SetInt64(int64(i)))
		sum.Add(sum, term)
	}
	result, _ := sum.Float64()
	return result
}

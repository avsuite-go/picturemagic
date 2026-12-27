// Copyright (c) 2017-2023, The rav1e contributors. All rights reserved
// Copyright 2026 The PictureMagic authors
//
// This source code is subject to the terms of the BSD 2 Clause License. It is in the file LICENSE of this directory.

// Changed: ported to Go from transform/forward_shared.rs in rav1e 0.8.0.

package rav1e

import "slices"

// pair is a sum or a difference with its half.
type pair struct {
	half, full int32
}

// scale multiplies a value by a fraction, and rounds the result.
//
// Parameters:
//   - v: the value.
//   - factor: the numerator of the fraction.
//   - shift: the number of bits of the fraction.
func scale(v, factor int32, shift uint) int32 {
	return (v*factor + 1<<shift>>1) >> shift
}

// halve returns the half of a value, rounded to zero.
//
// Parameters:
//   - v: the value.
func halve(v int32) int32 {
	return (v - v>>31) >> 1
}

// open returns a value with its half.
//
// Parameters:
//   - v: the value.
func open(v int32) pair {
	return pair{halve(v), v}
}

// addSub returns the sum of two values, and the half of their difference.
//
// Parameters:
//   - a, b: the values.
func addSub(a, b int32) (pair, int32) {
	sum := open(a + b)
	return sum, b - sum.half
}

// subAdd returns the difference of two values, and the half of their sum.
//
// Parameters:
//   - a, b: the values.
func subAdd(a, b int32) (pair, int32) {
	difference := open(a - b)
	return difference, b + difference.half
}

// subSub returns the half of the sum of two values, and their difference.
//
// Parameters:
//   - a, b: the values.
func subSub(a, b int32) (int32, pair) {
	difference := open(a - b)
	return a - difference.half, difference
}

// closeAdd completes a butterfly step with a sum.
//
// Parameters:
//   - a: the first value, with its half.
//   - b: the half of the second value.
func closeAdd(a pair, b int32) (int32, int32) {
	b += a.half
	return a.full - b, b
}

// closeSub completes a butterfly step with a difference.
//
// Parameters:
//   - a: the first value, with its half.
//   - b: the half of the second value.
func closeSub(a pair, b int32) (int32, int32) {
	b -= a.half
	return a.full + b, b
}

// closeNeg completes a butterfly step, and changes the sign of the second value.
//
// Parameters:
//   - a: the half of the first value.
//   - b: the second value, with its half.
func closeNeg(a int32, b pair) (int32, int32) {
	a += b.half
	return a, a - b.full
}

// turnAdd turns two values. It multiplies the sum of the values one time only.
//
// Parameters:
//   - a, b: the values.
//   - f0, s0: the fraction for a.
//   - f1, s1: the fraction for b.
//   - f2, s2: the fraction for the two values together.
func turnAdd(a, b, f0 int32, s0 uint, f1 int32, s1 uint, f2 int32, s2 uint) (int32, int32) {
	mid := scale(b+a, f2, s2)
	return scale(b, f1, s1) + mid, scale(a, f0, s0) - mid
}

// turnAddMean turns two values. It multiplies the half of the sum of the values one time only.
//
// Parameters:
//   - a, b: the values.
//   - f0, s0: the fraction for a.
//   - f1, s1: the fraction for b.
//   - f2, s2: the fraction for the two values together.
func turnAddMean(a, b, f0 int32, s0 uint, f1 int32, s1 uint, f2 int32, s2 uint) (int32, int32) {
	mid := scale((b+a)>>1, f2, s2)
	return scale(b, f1, s1) + mid, scale(a, f0, s0) - mid
}

// turnAddHalf turns two values. It multiplies the sum of the values one time only.
//
// Parameters:
//   - a, b: the values.
//   - f0, s0: the fraction for a.
//   - f1, s1: the fraction for b.
//   - f2, s2: the fraction for the two values together.
func turnAddHalf(a, b, f0 int32, s0 uint, f1 int32, s1 uint, f2 int32, s2 uint) (int32, int32) {
	mid := scale(b+a, f2, s2)
	return scale(b, f1, s1) + mid, scale(a, f0, s0) - halve(mid)
}

// turnAddPair turns two values. It multiplies the sum of the values one time only.
//
// Parameters:
//   - a, b: the values. The first one is with its half.
//   - f0, s0: the fraction for a.
//   - f1, s1: the fraction for b.
//   - f2, s2: the fraction for the two values together.
func turnAddPair(a pair, b, f0 int32, s0 uint, f1 int32, s1 uint, f2 int32, s2 uint) (int32, int32) {
	mid := scale(b+a.half, f2, s2)
	return scale(b, f1, s1) + mid, scale(a.full, f0, s0) - mid
}

// turnAddHalfPair turns two values. It multiplies the sum of the values one time only.
//
// Parameters:
//   - a, b: the values. The first one is with its half.
//   - f0, s0: the fraction for a.
//   - f1, s1: the fraction for b.
//   - f2, s2: the fraction for the two values together.
func turnAddHalfPair(a pair, b, f0 int32, s0 uint, f1 int32, s1 uint, f2 int32, s2 uint) (int32, int32) {
	mid := scale(b+a.half, f2, s2)
	return scale(b, f1, s1) + mid, scale(a.full, f0, s0) - halve(mid)
}

// quarterAdd turns two values by 45 degrees.
//
// Parameters:
//   - a, b: the values.
//   - f0, s0: the fraction for a.
//   - f1, s1: the fraction for the two values together.
func quarterAdd(a, b, f0 int32, s0 uint, f1 int32, s1 uint) (int32, int32) {
	first := scale(b+a, f1, s1)
	return first, scale(a, f0, s0) - first
}

// quarterAddMean turns two values by 45 degrees.
//
// Parameters:
//   - a, b: the values.
//   - f0, s0: the fraction for a.
//   - f1, s1: the fraction for the two values together.
func quarterAddMean(a, b, f0 int32, s0 uint, f1 int32, s1 uint) (int32, int32) {
	first := scale((b+a)>>1, f1, s1)
	return first, scale(a, f0, s0) - first
}

// turnSub turns two values. It multiplies the difference of the values one time only.
//
// Parameters:
//   - a, b: the values.
//   - f0, s0: the fraction for a.
//   - f1, s1: the fraction for b.
//   - f2, s2: the fraction for the two values together.
func turnSub(a, b, f0 int32, s0 uint, f1 int32, s1 uint, f2 int32, s2 uint) (int32, int32) {
	mid := scale(b-a, f2, s2)
	return scale(b, f1, s1) + mid, scale(a, f0, s0) + mid
}

// turnSubMean turns two values. It multiplies the half of the difference of the values one time only.
//
// Parameters:
//   - a, b: the values.
//   - f0, s0: the fraction for a.
//   - f1, s1: the fraction for b.
//   - f2, s2: the fraction for the two values together.
func turnSubMean(a, b, f0 int32, s0 uint, f1 int32, s1 uint, f2 int32, s2 uint) (int32, int32) {
	mid := scale((b-a)>>1, f2, s2)
	return scale(b, f1, s1) + mid, scale(a, f0, s0) + mid
}

// turnSubHalf turns two values. It multiplies the difference of the values one time only.
//
// Parameters:
//   - a, b: the values.
//   - f0, s0: the fraction for a.
//   - f1, s1: the fraction for b.
//   - f2, s2: the fraction for the two values together.
func turnSubHalf(a, b, f0 int32, s0 uint, f1 int32, s1 uint, f2 int32, s2 uint) (int32, int32) {
	mid := scale(b-a, f2, s2)
	return scale(b, f1, s1) + mid, scale(a, f0, s0) + halve(mid)
}

// turnSubPair turns two values. It multiplies the difference of the values one time only.
//
// Parameters:
//   - a, b: the values. The first one is with its half.
//   - f0, s0: the fraction for a.
//   - f1, s1: the fraction for b.
//   - f2, s2: the fraction for the two values together.
func turnSubPair(a pair, b, f0 int32, s0 uint, f1 int32, s1 uint, f2 int32, s2 uint) (int32, int32) {
	mid := scale(b-a.half, f2, s2)
	return scale(b, f1, s1) + mid, scale(a.full, f0, s0) + mid
}

// turnSubHalfPair turns two values. It multiplies the difference of the values one time only.
//
// Parameters:
//   - a, b: the values. The first one is with its half.
//   - f0, s0: the fraction for a.
//   - f1, s1: the fraction for b.
//   - f2, s2: the fraction for the two values together.
func turnSubHalfPair(a pair, b, f0 int32, s0 uint, f1 int32, s1 uint, f2 int32, s2 uint) (int32, int32) {
	mid := scale(b-a.half, f2, s2)
	return scale(b, f1, s1) + mid, scale(a.full, f0, s0) + halve(mid)
}

// quarterSub turns two values by 45 degrees.
//
// Parameters:
//   - a, b: the values.
//   - f0, s0: the fraction for a.
//   - f1, s1: the fraction for the two values together.
func quarterSub(a, b, f0 int32, s0 uint, f1 int32, s1 uint) (int32, int32) {
	first := scale(b-a, f1, s1)
	return first, scale(a, f0, s0) + first
}

// quarterSubMean turns two values by 45 degrees.
//
// Parameters:
//   - a, b: the values.
//   - f0, s0: the fraction for a.
//   - f1, s1: the fraction for the two values together.
func quarterSubMean(a, b, f0 int32, s0 uint, f1 int32, s1 uint) (int32, int32) {
	first := scale((b-a)>>1, f1, s1)
	return first, scale(a, f0, s0) + first
}

// turnNeg turns two values, and changes the sign of a result.
//
// Parameters:
//   - a, b: the values.
//   - f0, s0: the fraction for a.
//   - f1, s1: the fraction for b.
//   - f2, s2: the fraction for the two values together.
func turnNeg(a, b, f0 int32, s0 uint, f1 int32, s1 uint, f2 int32, s2 uint) (int32, int32) {
	mid := scale(a-b, f2, s2)
	return scale(b, f1, s1) - mid, mid - scale(a, f0, s0)
}

// turnNegMean turns two values, and changes the sign of a result.
//
// Parameters:
//   - a, b: the values.
//   - f0, s0: the fraction for a.
//   - f1, s1: the fraction for b.
//   - f2, s2: the fraction for the two values together.
func turnNegMean(a, b, f0 int32, s0 uint, f1 int32, s1 uint, f2 int32, s2 uint) (int32, int32) {
	mid := scale((a-b)>>1, f2, s2)
	return scale(b, f1, s1) - mid, mid - scale(a, f0, s0)
}

// cosineHalf2 does the cosine transform for 2 values. It gets the values from a butterfly step that is not complete.
//
// Parameters:
//   - p0h to p1p: the values.
func cosineHalf2(p0h int32, p1p pair) (a, b int32) {
	return closeNeg(p0h, p1p)
}

// sineHalf2 does the sine transform for 2 values. It gets the values from a butterfly step that is not complete.
//
// Parameters:
//   - p0p to p1h: the values.
func sineHalf2(p0p pair, p1h int32) (a, b int32) {
	return turnAddPair(p0p, p1h, 473, 9, 3135, 12, 4433, 13)
}

// cosine4 does the cosine transform for 4 values.
//
// Parameters:
//   - q0 to q3: the values.
//   - out: the results.
func cosine4(q0, q1, q2, q3 int32, out *[4]int32) {
	q0h, q3p := subSub(q0, q3)
	q1p, q2h := addSub(q1, q2)
	q0, q1 = cosineHalf2(q0h, q1p)
	q3, q2 = sineHalf2(q3p, q2h)
	*out = [4]int32{q0, q1, q2, q3}
}

// cosine2 does the cosine transform for 2 values.
//
// Parameters:
//   - p0 to p1: the values.
func cosine2(p0, p1 int32) (a, b int32) {
	p1, p0 = quarterSubMean(p1, p0, 11585, 13, 11585, 13)
	return p0, p1
}

// sine2 does the sine transform for 2 values.
//
// Parameters:
//   - p0 to p1: the values.
func sine2(p0, p1 int32) (a, b int32) {
	return turnAddMean(p0, p1, 10703, 13, 8867, 14, 3135, 12)
}

// cosineHalf4 does the cosine transform for 4 values. It gets the values from a butterfly step that is not complete.
//
// Parameters:
//   - q0h to q3p: the values.
//   - out: the results.
func cosineHalf4(q0h int32, q1p pair, q2h int32, q3p pair, out *[4]int32) {
	q0, q3 := closeNeg(q0h, q3p)
	q1, q2 := closeSub(q1p, q2h)
	q0, q1 = cosine2(q0, q1)
	q3, q2 = sine2(q3, q2)
	*out = [4]int32{q0, q1, q2, q3}
}

// sineHalf4 does the sine transform for 4 values. It gets the values from a butterfly step that is not complete.
//
// Parameters:
//   - q0p to q3h: the values.
//   - out: the results.
func sineHalf4(q0p pair, q1h int32, q2p pair, q3h int32, out *[4]int32) {
	q0, q3 := turnAddHalfPair(q0p, q3h, 9633, 14, 12873, 13, 12785, 15)
	q2, q1 := turnSubHalfPair(q2p, q1h, 11363, 14, 18081, 15, 4551, 12)
	q2, q3 = closeSub(open(q2), q3)
	q0, q1 = closeSub(open(q0), q1)
	q2, q1 = quarterAddMean(q2, q1, 11585, 13, 11585, 13)
	*out = [4]int32{q0, q1, q2, q3}
}

// cosine8 does the cosine transform for 8 values.
//
// Parameters:
//   - r0 to r7: the values.
//   - out: the results.
func cosine8(r0, r1, r2, r3, r4, r5, r6, r7 int32, out *[8]int32) {
	r0h, r7p := subSub(r0, r7)
	r1p, r6h := addSub(r1, r6)
	r2h, r5p := subSub(r2, r5)
	r3p, r4h := addSub(r3, r4)
	cosineHalf4(r0h, r1p, r2h, r3p, (*[4]int32)(out[0:4]))
	sineHalf4(r7p, r6h, r5p, r4h, (*[4]int32)(out[4:8]))
	slices.Reverse(out[4:8])
}

// sine8 does the sine transform for 8 values.
//
// Parameters:
//   - r0 to r7: the values.
//   - out: the results.
func sine8(r0, r1, r2, r3, r4, r5, r6, r7 int32, out *[8]int32) {
	r0, r7 = turnAdd(r0, r7, 17911, 14, 14699, 14, 803, 13)
	r6, r1 = turnSub(r6, r1, 20435, 14, 21845, 15, 1189, 12)
	r2, r5 = turnAdd(r2, r5, 22173, 14, 3363, 13, 15447, 15)
	r4, r3 = turnSub(r4, r3, 23059, 14, 2271, 14, 5197, 13)
	r0p, r3h := addSub(r0, r3)
	r2p, r1h := subAdd(r2, r1)
	r5p, r6h := addSub(r5, r6)
	r7p, r4h := subAdd(r7, r4)
	r7, r6 = closeAdd(r7p, r6h)
	r5, r3 = closeAdd(r5p, r3h)
	r2, r4 = closeAdd(r2p, r4h)
	r0, r1 = closeSub(r0p, r1h)
	r3, r4 = turnSubMean(r3, r4, 10703, 13, 8867, 14, 3135, 12)
	r2, r5 = turnNegMean(r2, r5, 10703, 13, 8867, 14, 3135, 12)
	r1, r6 = quarterSubMean(r1, r6, 11585, 13, 11585, 13)
	*out = [8]int32{r0, r1, r2, r3, r4, r5, r6, r7}
}

// sine4 does the sine transform for 4 values.
//
// Parameters:
//   - q0 to q3: the values.
//   - out: the results.
func sine4(q0, q1, q2, q3 int32, out *[4]int32) {
	q0, q3 = turnAddHalf(q0, q3, 13623, 14, 4551, 12, 565, 11)
	q2, q1 = turnSubHalf(q2, q1, 16069, 14, 12785, 15, 1609, 11)
	q2, q3 = closeSub(open(q2), q3)
	q0, q1 = closeSub(open(q0), q1)
	q2, q1 = quarterAddMean(q2, q1, 11585, 13, 11585, 13)
	*out = [4]int32{q0, q1, q2, q3}
}

// cosineHalf8 does the cosine transform for 8 values. It gets the values from a butterfly step that is not complete.
//
// Parameters:
//   - r0h to r7p: the values.
//   - out: the results.
func cosineHalf8(r0h int32, r1p pair, r2h int32, r3p pair, r4h int32, r5p pair, r6h int32, r7p pair, out *[8]int32) {
	r0, r7 := closeNeg(r0h, r7p)
	r1, r6 := closeSub(r1p, r6h)
	r2, r5 := closeNeg(r2h, r5p)
	r3, r4 := closeSub(r3p, r4h)
	cosine4(r0, r1, r2, r3, (*[4]int32)(out[0:4]))
	sine4(r7, r6, r5, r4, (*[4]int32)(out[4:8]))
	slices.Reverse(out[4:8])
}

// sineHalf8 does the sine transform for 8 values. It gets the values from a butterfly step that is not complete.
//
// Parameters:
//   - r0p to r7h: the values.
//   - out: the results.
func sineHalf8(r0p pair, r1h int32, r2p pair, r3h int32, r4p pair, r5h int32, r6p pair, r7h int32, out *[8]int32) {
	r0, r7 := turnAddPair(r0p, r7h, 12665, 14, 5197, 12, 2271, 14)
	r6, r1 := turnSubPair(r6p, r1h, 14449, 14, 30893, 15, 3363, 13)
	r2, r5 := turnAddPair(r2p, r5h, 15679, 14, 1189, 11, 5461, 13)
	r4, r3 := turnSubPair(r4p, r3h, 16305, 14, 803, 12, 14699, 14)
	r0p, r3h = addSub(r0, r3)
	r2p, r1h = subAdd(r2, r1)
	r5p, r6h := addSub(r5, r6)
	r7p, r4h := subAdd(r7, r4)
	r7, r6 = closeAdd(r7p, r6h)
	r5, r3 = closeAdd(r5p, r3h)
	r2, r4 = closeAdd(r2p, r4h)
	r0, r1 = closeSub(r0p, r1h)
	r3, r4 = turnSubMean(r3, r4, 669, 9, 8867, 14, 3135, 12)
	r2, r5 = turnNegMean(r2, r5, 669, 9, 8867, 14, 3135, 12)
	r1, r6 = quarterSubMean(r1, r6, 5793, 12, 11585, 13)
	*out = [8]int32{r0, r1, r2, r3, r4, r5, r6, r7}
}

// cosine16 does the cosine transform for 16 values.
//
// Parameters:
//   - s0 to sf: the values.
//   - out: the results.
func cosine16(s0, s1, s2, s3, s4, s5, s6, s7, s8, s9, sa, sb, sc, sd, se, sf int32, out *[16]int32) {
	s0h, sfp := subSub(s0, sf)
	s1p, seh := addSub(s1, se)
	s2h, sdp := subSub(s2, sd)
	s3p, sch := addSub(s3, sc)
	s4h, sbp := subSub(s4, sb)
	s5p, sah := addSub(s5, sa)
	s6h, s9p := subSub(s6, s9)
	s7p, s8h := addSub(s7, s8)
	cosineHalf8(s0h, s1p, s2h, s3p, s4h, s5p, s6h, s7p, (*[8]int32)(out[0:8]))
	sineHalf8(sfp, seh, sdp, sch, sbp, sah, s9p, s8h, (*[8]int32)(out[8:16]))
	slices.Reverse(out[8:16])
}

// sine16 does the sine transform for 16 values.
//
// Parameters:
//   - s0 to sf: the values.
//   - out: the results.
func sine16(s0, s1, s2, s3, s4, s5, s6, s7, s8, s9, sa, sb, sc, sd, se, sf int32, out *[16]int32) {
	s0, sf = turnAddHalf(s0, sf, 24279, 15, 11003, 13, 1137, 14)
	se, s1 = turnSubHalf(se, s1, 1645, 11, 305, 8, 425, 11)
	s2, sd = turnAddHalf(s2, sd, 14053, 14, 8423, 13, 2815, 13)
	sc, s3 = turnSubHalf(sc, s3, 14811, 14, 7005, 13, 3903, 13)
	s4, sb = turnAddHalf(s4, sb, 30853, 15, 11039, 14, 9907, 14)
	sa, s5 = turnSubHalf(sa, s5, 15893, 14, 3981, 13, 1489, 11)
	s6, s9 = turnAddHalf(s6, s9, 32413, 15, 601, 11, 13803, 14)
	s8, s7 = turnSubHalf(s8, s7, 32729, 15, 201, 11, 1945, 11)
	s0, s7 = closeSub(open(s0), s7)
	s8, sf = closeSub(open(s8), sf)
	s4, s3 = closeAdd(open(s4), s3)
	sc, sb = closeAdd(open(sc), sb)
	s2, s5 = closeSub(open(s2), s5)
	sa, sd = closeSub(open(sa), sd)
	s6, s1 = closeAdd(open(s6), s1)
	se, s9 = closeAdd(open(se), s9)
	s8p, s4h := addSub(s8, s4)
	s8 = s8p.full
	s7p, sbh := addSub(s7, sb)
	s7 = s7p.full
	sap, s6h := subAdd(sa, s6)
	sa = sap.full
	s5p, s9h := subAdd(s5, s9)
	s5 = s5p.full
	s0p, s3h := addSub(s0, s3)
	sdp, seh := addSub(sd, se)
	s2p, s1h := subAdd(s2, s1)
	sfp, sch := subAdd(sf, sc)
	s8, s7 = turnAddMean(s8, s7, 301, 8, 1609, 11, 12785, 15)
	s9, s6 = turnAdd(s9h, s6h, 11363, 13, 9041, 15, 4551, 13)
	s5, sa = turnNegMean(s5, sa, 5681, 12, 9041, 15, 4551, 12)
	s4, sb = turnNeg(s4h, sbh, 9633, 13, 12873, 14, 6393, 15)
	s2, sc = closeAdd(s2p, sch)
	s0, s1 = closeSub(s0p, s1h)
	sf, se = closeAdd(sfp, seh)
	sd, s3 = closeAdd(sdp, s3h)
	s7, s6 = closeAdd(open(s7), s6)
	s8, s9 = closeSub(open(s8), s9)
	sa, sb = closeSub(open(sa), sb)
	s5, s4 = closeAdd(open(s5), s4)
	sc, s3 = turnAddMean(sc, s3, 669, 9, 8867, 14, 3135, 12)
	s2, sd = turnNegMean(s2, sd, 669, 9, 8867, 14, 3135, 12)
	sa, s5 = quarterAddMean(sa, s5, 5793, 12, 11585, 13)
	s6, s9 = quarterAddMean(s6, s9, 5793, 12, 11585, 13)
	se, s1 = quarterAddMean(se, s1, 5793, 12, 11585, 13)
	*out = [16]int32{s0, s1, s2, s3, s4, s5, s6, s7, s8, s9, sa, sb, sc, sd, se, sf}
}

// cosineHalf16 does the cosine transform for 16 values. It gets the values from a butterfly step that is not complete.
//
// Parameters:
//   - s0h to sfp: the values.
//   - out: the results.
func cosineHalf16(s0h int32, s1p pair, s2h int32, s3p pair, s4h int32, s5p pair, s6h int32, s7p pair, s8h int32, s9p pair, sah int32, sbp pair, sch int32, sdp pair, seh int32, sfp pair, out *[16]int32) {
	s0, sf := closeNeg(s0h, sfp)
	s1, se := closeSub(s1p, seh)
	s2, sd := closeNeg(s2h, sdp)
	s3, sc := closeSub(s3p, sch)
	s4, sb := closeNeg(s4h, sbp)
	s5, sa := closeSub(s5p, sah)
	s6, s9 := closeNeg(s6h, s9p)
	s7, s8 := closeSub(s7p, s8h)
	cosine8(s0, s1, s2, s3, s4, s5, s6, s7, (*[8]int32)(out[0:8]))
	sine8(sf, se, sd, sc, sb, sa, s9, s8, (*[8]int32)(out[8:16]))
	slices.Reverse(out[8:16])
}

// sineHalf16 does the sine transform for 16 values. It gets the values from a butterfly step that is not complete.
//
// Parameters:
//   - s0p to sfh: the values.
//   - out: the results.
func sineHalf16(s0p pair, s1h int32, s2p pair, s3h int32, s4p pair, s5h int32, s6p pair, s7h int32, s8p pair, s9h int32, sap pair, sbh int32, scp pair, sdh int32, sep pair, sfh int32, out *[16]int32) {
	s0, sf := turnAddHalfPair(s0p, sfh, 1073, 11, 62241, 15, 201, 11)
	se, s1 := turnSubHalfPair(sep, s1h, 18611, 15, 55211, 15, 601, 11)
	s2, sd := turnAddHalfPair(s2p, sdh, 9937, 14, 1489, 10, 3981, 13)
	sc, s3 := turnSubHalfPair(scp, s3h, 10473, 14, 39627, 15, 11039, 14)
	s4, sb := turnAddHalfPair(s4p, sbh, 2727, 12, 3903, 12, 7005, 13)
	sa, s5 := turnSubHalfPair(sap, s5h, 5619, 13, 2815, 12, 8423, 13)
	s6, s9 := turnAddHalfPair(s6p, s9h, 2865, 12, 13599, 15, 305, 8)
	s8, s7 := turnSubHalfPair(s8p, s7h, 23143, 15, 1137, 13, 11003, 13)
	s0, s7 = closeSub(open(s0), s7)
	s8, sf = closeSub(open(s8), sf)
	s4, s3 = closeAdd(open(s4), s3)
	sc, sb = closeAdd(open(sc), sb)
	s2, s5 = closeSub(open(s2), s5)
	sa, sd = closeSub(open(sa), sd)
	s6, s1 = closeAdd(open(s6), s1)
	se, s9 = closeAdd(open(se), s9)
	s8p, s4h := addSub(s8, s4)
	s8 = s8p.full
	s7p, sbh := addSub(s7, sb)
	s7 = s7p.full
	sap, s6h := subAdd(sa, s6)
	sa = sap.full
	s5p, s9h := subAdd(s5, s9)
	s5 = s5p.full
	s0p, s3h = addSub(s0, s3)
	sdp, seh := addSub(sd, se)
	s2p, s1h = subAdd(s2, s1)
	sfp, sch := subAdd(sf, sc)
	s8, s7 = turnAdd(s8, s7, 9633, 13, 12873, 14, 6393, 15)
	s9, s6 = turnAdd(s9h, s6h, 22725, 14, 9041, 15, 4551, 13)
	s5, sa = turnNeg(s5, sa, 11363, 13, 9041, 15, 4551, 13)
	s4, sb = turnNeg(s4h, sbh, 9633, 13, 12873, 14, 6393, 15)
	s2, sc = closeAdd(s2p, sch)
	s0, s1 = closeSub(s0p, s1h)
	sf, se = closeAdd(sfp, seh)
	sd, s3 = closeAdd(sdp, s3h)
	s7, s6 = closeAdd(open(s7), s6)
	s8, s9 = closeSub(open(s8), s9)
	sa, sb = closeSub(open(sa), sb)
	s5, s4 = closeAdd(open(s5), s4)
	sc, s3 = turnAdd(sc, s3, 10703, 13, 8867, 14, 3135, 13)
	s2, sd = turnNeg(s2, sd, 10703, 13, 8867, 14, 3135, 13)
	sa, s5 = quarterAdd(sa, s5, 11585, 13, 5793, 13)
	s6, s9 = quarterAdd(s6, s9, 11585, 13, 5793, 13)
	se, s1 = quarterAdd(se, s1, 11585, 13, 5793, 13)
	*out = [16]int32{s0, s1, s2, s3, s4, s5, s6, s7, s8, s9, sa, sb, sc, sd, se, sf}
}

// cosine32 does the cosine transform for 32 values.
//
// Parameters:
//   - t0 to tv: the values.
//   - out: the results.
func cosine32(t0, t1, t2, t3, t4, t5, t6, t7, t8, t9, ta, tb, tc, td, te, tf, tg, th, ti, tj, tk, tl, tm, tn, to, tp, tq, tr, ts, tt, tu, tv int32, out *[32]int32) {
	t0h, tvp := subSub(t0, tv)
	t1p, tuh := addSub(t1, tu)
	t2h, ttp := subSub(t2, tt)
	t3p, tsh := addSub(t3, ts)
	t4h, trp := subSub(t4, tr)
	t5p, tqh := addSub(t5, tq)
	t6h, tpp := subSub(t6, tp)
	t7p, toh := addSub(t7, to)
	t8h, tnp := subSub(t8, tn)
	t9p, tmh := addSub(t9, tm)
	tah, tlp := subSub(ta, tl)
	tbp, tkh := addSub(tb, tk)
	tch, tjp := subSub(tc, tj)
	tdp, tih := addSub(td, ti)
	teh, thp := subSub(te, th)
	tfp, tgh := addSub(tf, tg)
	cosineHalf16(t0h, t1p, t2h, t3p, t4h, t5p, t6h, t7p, t8h, t9p, tah, tbp, tch, tdp, teh, tfp, (*[16]int32)(out[0:16]))
	sineHalf16(tvp, tuh, ttp, tsh, trp, tqh, tpp, toh, tnp, tmh, tlp, tkh, tjp, tih, thp, tgh, (*[16]int32)(out[16:32]))
	slices.Reverse(out[16:32])
}

// cosineHalf32 does the cosine transform for 32 values. It gets the values from a butterfly step that is not complete.
//
// Parameters:
//   - t0h to tvp: the values.
//   - out: the results.
func cosineHalf32(t0h int32, t1p pair, t2h int32, t3p pair, t4h int32, t5p pair, t6h int32, t7p pair, t8h int32, t9p pair, tah int32, tbp pair, tch int32, tdp pair, teh int32, tfp pair, tgh int32, thp pair, tih int32, tjp pair, tkh int32, tlp pair, tmh int32, tnp pair, toh int32, tpp pair, tqh int32, trp pair, tsh int32, ttp pair, tuh int32, tvp pair, out *[32]int32) {
	t0, tv := closeNeg(t0h, tvp)
	t1, tu := closeSub(t1p, tuh)
	t2, tt := closeNeg(t2h, ttp)
	t3, ts := closeSub(t3p, tsh)
	t4, tr := closeNeg(t4h, trp)
	t5, tq := closeSub(t5p, tqh)
	t6, tp := closeNeg(t6h, tpp)
	t7, to := closeSub(t7p, toh)
	t8, tn := closeNeg(t8h, tnp)
	t9, tm := closeSub(t9p, tmh)
	ta, tl := closeNeg(tah, tlp)
	tb, tk := closeSub(tbp, tkh)
	tc, tj := closeNeg(tch, tjp)
	td, ti := closeSub(tdp, tih)
	te, th := closeNeg(teh, thp)
	tf, tg := closeSub(tfp, tgh)
	cosine16(t0, t1, t2, t3, t4, t5, t6, t7, t8, t9, ta, tb, tc, td, te, tf, (*[16]int32)(out[0:16]))
	sine16(tv, tu, tt, ts, tr, tq, tp, to, tn, tm, tl, tk, tj, ti, th, tg, (*[16]int32)(out[16:32]))
	slices.Reverse(out[16:32])
}

// sineHalf32 does the sine transform for 32 values. It gets the values from a butterfly step that is not complete.
//
// Parameters:
//   - t0p to tvh: the values.
//   - out: the results.
func sineHalf32(t0p pair, t1h int32, t2p pair, t3h int32, t4p pair, t5h int32, t6p pair, t7h int32, t8p pair, t9h int32, tap pair, tbh int32, tcp pair, tdh int32, tep pair, tfh int32, tgp pair, thh int32, tip pair, tjh int32, tkp pair, tlh int32, tmp pair, tnh int32, top pair, tph int32, tqp pair, trh int32, tsp pair, tth int32, tup pair, tvh int32, out *[32]int32) {
	t0, tv := turnAddPair(t0p, tvh, 5933, 13, 22595, 14, 1137, 15)
	tu, t1 := turnSubPair(tup, t1h, 6203, 13, 21403, 14, 3409, 15)
	t2, tt := turnAddPair(t2p, tth, 25833, 15, 315, 8, 5673, 15)
	ts, t3 := turnSubPair(tsp, t3h, 26791, 15, 4717, 12, 7923, 15)
	t4, tr := turnAddPair(t4p, trh, 6921, 13, 17531, 14, 10153, 15)
	tq, t5 := turnSubPair(tqp, t5h, 28511, 15, 32303, 15, 1545, 12)
	t6, tp := turnAddPair(t6p, tph, 29269, 15, 14733, 14, 1817, 12)
	to, t7 := turnSubPair(top, t7h, 29957, 15, 13279, 14, 8339, 14)
	t8, tn := turnAddPair(t8p, tnh, 7643, 13, 11793, 14, 18779, 15)
	tm, t9 := turnSubPair(tmp, t9h, 15557, 14, 20557, 15, 20835, 15)
	ta, tl := turnAddPair(tap, tlh, 31581, 15, 17479, 15, 22841, 15)
	tk, tb := turnSubPair(tkp, tbh, 7993, 13, 14359, 15, 3099, 12)
	tc, tj := turnAddPair(tcp, tjh, 16143, 14, 2801, 13, 26683, 15)
	ti, td := turnSubPair(tip, tdh, 16261, 14, 4011, 14, 14255, 14)
	te, th := turnAddPair(tep, thh, 32679, 15, 4821, 15, 30269, 15)
	tg, tf := turnSubPair(tgp, tfh, 16379, 14, 201, 12, 15977, 14)
	t0p, tfh = addSub(t0, tf)
	tvp, tgh := subAdd(tv, tg)
	thp, tuh := addSub(th, tu)
	tep, t1h = subAdd(te, t1)
	t2p, tdh = addSub(t2, td)
	ttp, tih := subAdd(tt, ti)
	tjp, tsh := addSub(tj, ts)
	tcp, t3h = subAdd(tc, t3)
	t4p, tbh = addSub(t4, tb)
	trp, tkh := subAdd(tr, tk)
	tlp, tqh := addSub(tl, tq)
	tap, t5h = subAdd(ta, t5)
	t6p, t9h = addSub(t6, t9)
	tpp, tmh := subAdd(tp, tm)
	tnp, toh := addSub(tn, to)
	t8p, t7h = subAdd(t8, t7)
	t0, t7 = closeSub(t0p, t7h)
	tv, to = closeAdd(tvp, toh)
	tp, tu = closeSub(tpp, tuh)
	t6, t1 = closeAdd(t6p, t1h)
	t2, t5 = closeSub(t2p, t5h)
	tt, tq = closeAdd(ttp, tqh)
	tr, ts = closeSub(trp, tsh)
	t4, t3 = closeAdd(t4p, t3h)
	t8, tg = closeAdd(t8p, tgh)
	te, tm = closeSub(tep, tmh)
	tn, tf = closeAdd(tnp, tfh)
	th, t9 = closeSub(thp, t9h)
	ta, ti = closeAdd(tap, tih)
	tc, tk = closeSub(tcp, tkh)
	tl, td = closeAdd(tlp, tdh)
	tj, tb = closeSub(tjp, tbh)
	tf, tg = turnSub(tf, tg, 17911, 14, 14699, 14, 803, 13)
	th, te = turnAdd(th, te, 10217, 13, 5461, 13, 1189, 12)
	ti, td = turnAdd(ti, td, 5543, 12, 3363, 13, 7723, 14)
	tc, tj = turnSub(tc, tj, 11529, 13, 2271, 14, 5197, 13)
	tb, tk = turnNeg(tb, tk, 11529, 13, 2271, 14, 5197, 13)
	ta, tl = turnNeg(ta, tl, 5543, 12, 3363, 13, 7723, 14)
	t9, tm = turnNeg(t9, tm, 10217, 13, 5461, 13, 1189, 12)
	t8, tn = turnNeg(t8, tn, 17911, 14, 14699, 14, 803, 13)
	t3p, t0h := subAdd(t3, t0)
	tsp, tvh = addSub(ts, tv)
	tup, tth = subAdd(tu, tt)
	t1p, t2h := addSub(t1, t2)
	top, t4h := addSub(to, t4)
	to = top.full
	tqp, t6h := subAdd(tq, t6)
	tq = tqp.full
	t7p, trh := addSub(t7, tr)
	t7 = t7p.full
	t5p, tph := subAdd(t5, tp)
	t5 = t5p.full
	tbp, t8h := subAdd(tb, t8)
	tkp, tnh = addSub(tk, tn)
	tmp, tlh = subAdd(tm, tl)
	t9p, tah := addSub(t9, ta)
	tfp, tch := subAdd(tf, tc)
	tgp, tjh = addSub(tg, tj)
	tip, thh = subAdd(ti, th)
	tdp, teh := addSub(td, te)
	to, t7 = turnAdd(to, t7, 301, 8, 1609, 11, 6393, 15)
	tph, t6h = turnAdd(tph, t6h, 11363, 13, 9041, 15, 4551, 13)
	t5, tq = turnNeg(t5, tq, 5681, 12, 9041, 15, 4551, 13)
	t4h, trh = turnNeg(t4h, trh, 9633, 13, 12873, 14, 6393, 15)
	t1, t0 = closeAdd(t1p, t0h)
	tu, tv = closeSub(tup, tvh)
	ts, t2 = closeSub(tsp, t2h)
	t3, tt = closeSub(t3p, tth)
	t5, t4 = closeAdd(open(t5), t4h)
	tq, tr = closeSub(open(tq), trh)
	t7, t6 = closeAdd(open(t7), t6h)
	to, tp = closeSub(open(to), tph)
	t9, t8 = closeAdd(t9p, t8h)
	tm, tn = closeSub(tmp, tnh)
	tk, ta = closeSub(tkp, tah)
	tb, tl = closeSub(tbp, tlh)
	ti, tc = closeAdd(tip, tch)
	td, tj = closeAdd(tdp, tjh)
	tf, te = closeAdd(tfp, teh)
	tg, th = closeSub(tgp, thh)
	t2, tt = turnNeg(t2, tt, 669, 9, 8867, 14, 3135, 13)
	ts, t3 = turnAdd(ts, t3, 669, 9, 8867, 14, 3135, 13)
	ta, tl = turnNeg(ta, tl, 669, 9, 8867, 14, 3135, 13)
	tk, tb = turnAdd(tk, tb, 669, 9, 8867, 14, 3135, 13)
	tc, tj = turnAdd(tc, tj, 669, 9, 8867, 14, 3135, 13)
	ti, td = turnNeg(ti, td, 669, 9, 8867, 14, 3135, 13)
	tu, t1 = quarterAdd(tu, t1, 5793, 12, 5793, 13)
	tq, t5 = quarterAdd(tq, t5, 5793, 12, 5793, 13)
	tp, t6 = quarterSub(tp, t6, 5793, 12, 5793, 13)
	tm, t9 = quarterAdd(tm, t9, 5793, 12, 5793, 13)
	te, th = quarterAdd(te, th, 5793, 12, 5793, 13)
	*out = [32]int32{t0, t1, t2, t3, t4, t5, t6, t7, t8, t9, ta, tb, tc, td, te, tf, tg, th, ti, tj, tk, tl, tm, tn, to, tp, tq, tr, ts, tt, tu, tv}
}

// cosine64 does the cosine transform for 64 values.
//
// Parameters:
//   - in: the values.
//   - out: the results.
func cosine64(in, out *[64]int32) {
	var h [32]int32 // Halves
	var p [32]pair  // Values with their halves
	for i := range 16 {
		h[i], p[31-i] = subSub(in[2*i], in[63-2*i])
		p[i], h[31-i] = addSub(in[2*i+1], in[62-2*i])
	}
	cosineHalf32(h[0], p[0], h[1], p[1], h[2], p[2], h[3], p[3], h[4], p[4], h[5], p[5], h[6], p[6], h[7], p[7], h[8], p[8], h[9], p[9], h[10], p[10], h[11], p[11], h[12], p[12], h[13], p[13], h[14], p[14], h[15], p[15], (*[32]int32)(out[0:32]))
	sineHalf32(p[31], h[31], p[30], h[30], p[29], h[29], p[28], h[28], p[27], h[27], p[26], h[26], p[25], h[25], p[24], h[24], p[23], h[23], p[22], h[22], p[21], h[21], p[20], h[20], p[19], h[19], p[18], h[18], p[17], h[17], p[16], h[16], (*[32]int32)(out[32:64]))
	slices.Reverse(out[32:64])
}

// forwardSine4 does the sine transform for 4 values.
//
// Parameters:
//   - v: the values. The results are there too.
func forwardSine4(v *[4]int32) {
	a := scale(v[1]+v[3], 7021, 14)
	b := scale(v[1]+(v[0]-v[1]-v[3])>>1, 37837, 15)
	c := scale(v[0]-v[1], 21513, 15)
	d := scale(v[2], 37837, 15)
	half := halve(d)
	e := scale(v[0]+v[3], 467, 11) + half
	*v = [4]int32{a + e, b, a + c - half, c + d - e}
}

// Copyright (c) 2017-2023, The rav1e contributors. All rights reserved
// Copyright 2026 The PictureMagic authors
//
// This source code is subject to the terms of the BSD 2 Clause License. It is in the file LICENSE of this directory.

// Changed: ported to Go from transform/inverse.rs in rav1e 0.8.0.

package rav1e

// turn turns two values. The factors are the cosine and the sine of the angle, multiplied by 4096.
//
// Parameters:
//   - a, b: the values.
//   - cosine, sine: the factors.
func turn(a, b, cosine, sine int32) (int32, int32) {
	return (a*cosine - b*sine + 2048) >> 12, (a*sine + b*cosine + 2048) >> 12
}

// limited returns a value in the permitted range.
//
// Parameters:
//   - v: the value.
//   - limit: the largest permitted value. The smallest one is -limit - 1.
func limited(v, limit int32) int32 {
	return max(min(v, limit), -limit-1)
}

// cross returns the sum and the difference of two values.
//
// Parameters:
//   - a, b: the values.
//   - limit: the largest result.
func cross(a, b, limit int32) (int32, int32) {
	return limited(a+b, limit), limited(a-b, limit)
}

// join does the last step of an inverse cosine transform. It uses the two halves of the values.
//
// Parameters:
//   - v: the values.
//   - limit: the largest result.
func join(v []int32, limit int32) {
	for i, j := 0, len(v)-1; i < j; i, j = i+1, j-1 {
		v[i], v[j] = cross(v[i], v[j], limit)
	}
}

// restoreSine4 does the inverse sine transform for 4 values.
//
// Parameters:
//   - v: the values.
func restoreSine4(v *[4]int32) {
	const s1, s2, s3, s4 = 1321, 2482, 3344, 3803 // The sines, multiplied by 4096 × 2√2 / 3
	a := s1*v[0] + s4*v[2] + s2*v[3]
	b := s2*v[0] - s1*v[2] - s4*v[3]
	c := s3 * (v[0] - v[2] + v[3])
	d := s3 * v[1]
	v[0] = (a + d + 2048) >> 12
	v[1] = (b + d + 2048) >> 12
	v[2] = (c + 2048) >> 12
	v[3] = (a + b - d + 2048) >> 12
}

// restoreCosine4 does the inverse cosine transform for 4 values.
//
// Parameters:
//   - v: the values. The bits of their indexes are in the opposite order.
//   - limit: the largest result.
func restoreCosine4(v *[4]int32, limit int32) {
	v[0], v[1] = (v[0]*2896+v[1]*2896+2048)>>12, (v[0]*2896-v[1]*2896+2048)>>12
	v[2], v[3] = turn(v[2], v[3], 1567, 3784)
	join(v[:], limit)
}

// restoreCosine8 does the inverse cosine transform for 8 values.
//
// Parameters:
//   - v: the values. The bits of their indexes are in the opposite order.
//   - limit: the largest result.
func restoreCosine8(v *[8]int32, limit int32) {
	restoreCosine4((*[4]int32)(v[0:4]), limit)
	x := (*[4]int32)(v[4:8])
	x[0], x[3] = turn(x[0], x[3], 799, 4017)
	x[1], x[2] = turn(x[1], x[2], 3406, 2276)

	x[0], x[1] = cross(x[0], x[1], limit)
	x[3], x[2] = cross(x[3], x[2], limit)

	x[2], x[1] = turn(x[1], x[2], 2896, -2896)

	join(v[:], limit)
}

// restoreCosine16 does the inverse cosine transform for 16 values.
//
// Parameters:
//   - v: the values. The bits of their indexes are in the opposite order.
//   - limit: the largest result.
func restoreCosine16(v *[16]int32, limit int32) {
	restoreCosine8((*[8]int32)(v[0:8]), limit)
	x := (*[8]int32)(v[8:16])
	x[0], x[7] = turn(x[0], x[7], 401, 4076)
	x[1], x[6] = turn(x[1], x[6], 3166, 2598)
	x[2], x[5] = turn(x[2], x[5], 1931, 3612)
	x[3], x[4] = turn(x[3], x[4], 3920, 1189)

	x[0], x[1] = cross(x[0], x[1], limit)
	x[3], x[2] = cross(x[3], x[2], limit)
	x[4], x[5] = cross(x[4], x[5], limit)
	x[7], x[6] = cross(x[7], x[6], limit)

	x[6], x[1] = turn(x[1], x[6], 1567, -3784)
	x[5], x[2] = turn(x[2], x[5], -3784, -1567)

	x[0], x[3] = cross(x[0], x[3], limit)
	x[1], x[2] = cross(x[1], x[2], limit)
	x[7], x[4] = cross(x[7], x[4], limit)
	x[6], x[5] = cross(x[6], x[5], limit)

	x[5], x[2] = turn(x[2], x[5], 2896, -2896)
	x[4], x[3] = turn(x[3], x[4], 2896, -2896)

	join(v[:], limit)
}

// restoreCosine32 does the inverse cosine transform for 32 values.
//
// Parameters:
//   - v: the values. The bits of their indexes are in the opposite order.
//   - limit: the largest result.
func restoreCosine32(v *[32]int32, limit int32) {
	restoreCosine16((*[16]int32)(v[0:16]), limit)
	x := (*[16]int32)(v[16:32])
	x[0], x[15] = turn(x[0], x[15], 201, 4091)
	x[1], x[14] = turn(x[1], x[14], 3035, 2751)
	x[2], x[13] = turn(x[2], x[13], 1751, 3703)
	x[3], x[12] = turn(x[3], x[12], 3857, 1380)
	x[4], x[11] = turn(x[4], x[11], 995, 3973)
	x[5], x[10] = turn(x[5], x[10], 3513, 2106)
	x[6], x[9] = turn(x[6], x[9], 2440, 3290)
	x[7], x[8] = turn(x[7], x[8], 4052, 601)

	x[0], x[1] = cross(x[0], x[1], limit)
	x[3], x[2] = cross(x[3], x[2], limit)
	x[4], x[5] = cross(x[4], x[5], limit)
	x[7], x[6] = cross(x[7], x[6], limit)
	x[8], x[9] = cross(x[8], x[9], limit)
	x[11], x[10] = cross(x[11], x[10], limit)
	x[12], x[13] = cross(x[12], x[13], limit)
	x[15], x[14] = cross(x[15], x[14], limit)

	x[14], x[1] = turn(x[1], x[14], 799, -4017)
	x[13], x[2] = turn(x[2], x[13], -4017, -799)
	x[10], x[5] = turn(x[5], x[10], 3406, -2276)
	x[9], x[6] = turn(x[6], x[9], -2276, -3406)

	x[0], x[3] = cross(x[0], x[3], limit)
	x[1], x[2] = cross(x[1], x[2], limit)
	x[7], x[4] = cross(x[7], x[4], limit)
	x[6], x[5] = cross(x[6], x[5], limit)
	x[8], x[11] = cross(x[8], x[11], limit)
	x[9], x[10] = cross(x[9], x[10], limit)
	x[15], x[12] = cross(x[15], x[12], limit)
	x[14], x[13] = cross(x[14], x[13], limit)

	x[13], x[2] = turn(x[2], x[13], 1567, -3784)
	x[12], x[3] = turn(x[3], x[12], 1567, -3784)
	x[11], x[4] = turn(x[4], x[11], -3784, -1567)
	x[10], x[5] = turn(x[5], x[10], -3784, -1567)

	x[0], x[7] = cross(x[0], x[7], limit)
	x[1], x[6] = cross(x[1], x[6], limit)
	x[2], x[5] = cross(x[2], x[5], limit)
	x[3], x[4] = cross(x[3], x[4], limit)
	x[15], x[8] = cross(x[15], x[8], limit)
	x[14], x[9] = cross(x[14], x[9], limit)
	x[13], x[10] = cross(x[13], x[10], limit)
	x[12], x[11] = cross(x[12], x[11], limit)

	x[11], x[4] = turn(x[4], x[11], 2896, -2896)
	x[10], x[5] = turn(x[5], x[10], 2896, -2896)
	x[9], x[6] = turn(x[6], x[9], 2896, -2896)
	x[8], x[7] = turn(x[7], x[8], 2896, -2896)

	join(v[:], limit)
}

// restoreCosine64 does the inverse cosine transform for 64 values.
//
// Parameters:
//   - v: the values. The bits of their indexes are in the opposite order.
//   - limit: the largest result.
func restoreCosine64(v *[64]int32, limit int32) {
	restoreCosine32((*[32]int32)(v[0:32]), limit)
	x := (*[32]int32)(v[32:64])
	x[0], x[31] = turn(x[0], x[31], 101, 4095)
	x[1], x[30] = turn(x[1], x[30], 2967, 2824)
	x[2], x[29] = turn(x[2], x[29], 1660, 3745)
	x[3], x[28] = turn(x[3], x[28], 3822, 1474)
	x[4], x[27] = turn(x[4], x[27], 897, 3996)
	x[5], x[26] = turn(x[5], x[26], 3461, 2191)
	x[6], x[25] = turn(x[6], x[25], 2359, 3349)
	x[7], x[24] = turn(x[7], x[24], 4036, 700)
	x[8], x[23] = turn(x[8], x[23], 501, 4065)
	x[9], x[22] = turn(x[9], x[22], 3229, 2520)
	x[10], x[21] = turn(x[10], x[21], 2019, 3564)
	x[11], x[20] = turn(x[11], x[20], 3948, 1092)
	x[12], x[19] = turn(x[12], x[19], 1285, 3889)
	x[13], x[18] = turn(x[13], x[18], 3659, 1842)
	x[14], x[17] = turn(x[14], x[17], 2675, 3102)
	x[15], x[16] = turn(x[15], x[16], 4085, 301)

	x[0], x[1] = cross(x[0], x[1], limit)
	x[3], x[2] = cross(x[3], x[2], limit)
	x[4], x[5] = cross(x[4], x[5], limit)
	x[7], x[6] = cross(x[7], x[6], limit)
	x[8], x[9] = cross(x[8], x[9], limit)
	x[11], x[10] = cross(x[11], x[10], limit)
	x[12], x[13] = cross(x[12], x[13], limit)
	x[15], x[14] = cross(x[15], x[14], limit)
	x[16], x[17] = cross(x[16], x[17], limit)
	x[19], x[18] = cross(x[19], x[18], limit)
	x[20], x[21] = cross(x[20], x[21], limit)
	x[23], x[22] = cross(x[23], x[22], limit)
	x[24], x[25] = cross(x[24], x[25], limit)
	x[27], x[26] = cross(x[27], x[26], limit)
	x[28], x[29] = cross(x[28], x[29], limit)
	x[31], x[30] = cross(x[31], x[30], limit)

	x[30], x[1] = turn(x[1], x[30], 401, -4076)
	x[29], x[2] = turn(x[2], x[29], -4076, -401)
	x[26], x[5] = turn(x[5], x[26], 3166, -2598)
	x[25], x[6] = turn(x[6], x[25], -2598, -3166)
	x[22], x[9] = turn(x[9], x[22], 1931, -3612)
	x[21], x[10] = turn(x[10], x[21], -3612, -1931)
	x[18], x[13] = turn(x[13], x[18], 3920, -1189)
	x[17], x[14] = turn(x[14], x[17], -1189, -3920)

	x[0], x[3] = cross(x[0], x[3], limit)
	x[1], x[2] = cross(x[1], x[2], limit)
	x[7], x[4] = cross(x[7], x[4], limit)
	x[6], x[5] = cross(x[6], x[5], limit)
	x[8], x[11] = cross(x[8], x[11], limit)
	x[9], x[10] = cross(x[9], x[10], limit)
	x[15], x[12] = cross(x[15], x[12], limit)
	x[14], x[13] = cross(x[14], x[13], limit)
	x[16], x[19] = cross(x[16], x[19], limit)
	x[17], x[18] = cross(x[17], x[18], limit)
	x[23], x[20] = cross(x[23], x[20], limit)
	x[22], x[21] = cross(x[22], x[21], limit)
	x[24], x[27] = cross(x[24], x[27], limit)
	x[25], x[26] = cross(x[25], x[26], limit)
	x[31], x[28] = cross(x[31], x[28], limit)
	x[30], x[29] = cross(x[30], x[29], limit)

	x[29], x[2] = turn(x[2], x[29], 799, -4017)
	x[28], x[3] = turn(x[3], x[28], 799, -4017)
	x[27], x[4] = turn(x[4], x[27], -4017, -799)
	x[26], x[5] = turn(x[5], x[26], -4017, -799)
	x[21], x[10] = turn(x[10], x[21], 3406, -2276)
	x[20], x[11] = turn(x[11], x[20], 3406, -2276)
	x[19], x[12] = turn(x[12], x[19], -2276, -3406)
	x[18], x[13] = turn(x[13], x[18], -2276, -3406)

	x[0], x[7] = cross(x[0], x[7], limit)
	x[1], x[6] = cross(x[1], x[6], limit)
	x[2], x[5] = cross(x[2], x[5], limit)
	x[3], x[4] = cross(x[3], x[4], limit)
	x[15], x[8] = cross(x[15], x[8], limit)
	x[14], x[9] = cross(x[14], x[9], limit)
	x[13], x[10] = cross(x[13], x[10], limit)
	x[12], x[11] = cross(x[12], x[11], limit)
	x[16], x[23] = cross(x[16], x[23], limit)
	x[17], x[22] = cross(x[17], x[22], limit)
	x[18], x[21] = cross(x[18], x[21], limit)
	x[19], x[20] = cross(x[19], x[20], limit)
	x[31], x[24] = cross(x[31], x[24], limit)
	x[30], x[25] = cross(x[30], x[25], limit)
	x[29], x[26] = cross(x[29], x[26], limit)
	x[28], x[27] = cross(x[28], x[27], limit)

	x[27], x[4] = turn(x[4], x[27], 1567, -3784)
	x[26], x[5] = turn(x[5], x[26], 1567, -3784)
	x[25], x[6] = turn(x[6], x[25], 1567, -3784)
	x[24], x[7] = turn(x[7], x[24], 1567, -3784)
	x[23], x[8] = turn(x[8], x[23], -3784, -1567)
	x[22], x[9] = turn(x[9], x[22], -3784, -1567)
	x[21], x[10] = turn(x[10], x[21], -3784, -1567)
	x[20], x[11] = turn(x[11], x[20], -3784, -1567)

	x[0], x[15] = cross(x[0], x[15], limit)
	x[1], x[14] = cross(x[1], x[14], limit)
	x[2], x[13] = cross(x[2], x[13], limit)
	x[3], x[12] = cross(x[3], x[12], limit)
	x[4], x[11] = cross(x[4], x[11], limit)
	x[5], x[10] = cross(x[5], x[10], limit)
	x[6], x[9] = cross(x[6], x[9], limit)
	x[7], x[8] = cross(x[7], x[8], limit)
	x[31], x[16] = cross(x[31], x[16], limit)
	x[30], x[17] = cross(x[30], x[17], limit)
	x[29], x[18] = cross(x[29], x[18], limit)
	x[28], x[19] = cross(x[28], x[19], limit)
	x[27], x[20] = cross(x[27], x[20], limit)
	x[26], x[21] = cross(x[26], x[21], limit)
	x[25], x[22] = cross(x[25], x[22], limit)
	x[24], x[23] = cross(x[24], x[23], limit)

	x[23], x[8] = turn(x[8], x[23], 2896, -2896)
	x[22], x[9] = turn(x[9], x[22], 2896, -2896)
	x[21], x[10] = turn(x[10], x[21], 2896, -2896)
	x[20], x[11] = turn(x[11], x[20], 2896, -2896)
	x[19], x[12] = turn(x[12], x[19], 2896, -2896)
	x[18], x[13] = turn(x[13], x[18], 2896, -2896)
	x[17], x[14] = turn(x[14], x[17], 2896, -2896)
	x[16], x[15] = turn(x[15], x[16], 2896, -2896)

	join(v[:], limit)
}

// restoreSine8 does the inverse sine transform for 8 values.
//
// Parameters:
//   - v: the values.
//   - limit: the largest result.
func restoreSine8(v *[8]int32, limit int32) {
	x := [8]int32{v[7], v[0], v[5], v[2], v[3], v[4], v[1], v[6]}
	x[1], x[0] = turn(x[0], x[1], 401, 4076)
	x[3], x[2] = turn(x[2], x[3], 1931, 3612)
	x[5], x[4] = turn(x[4], x[5], 3166, 2598)
	x[7], x[6] = turn(x[6], x[7], 3920, 1189)

	x[0], x[4] = cross(x[0], x[4], limit)
	x[1], x[5] = cross(x[1], x[5], limit)
	x[2], x[6] = cross(x[2], x[6], limit)
	x[3], x[7] = cross(x[3], x[7], limit)

	x[5], x[4] = turn(x[4], x[5], 1567, 3784)
	x[7], x[6] = turn(x[6], x[7], 3784, -1567)

	x[0], x[2] = cross(x[0], x[2], limit)
	x[1], x[3] = cross(x[1], x[3], limit)
	x[4], x[6] = cross(x[4], x[6], limit)
	x[5], x[7] = cross(x[5], x[7], limit)

	x[3], x[2] = turn(x[2], x[3], 2896, 2896)
	x[7], x[6] = turn(x[6], x[7], 2896, 2896)

	*v = [8]int32{x[0], -x[4], x[6], -x[2], x[3], -x[7], x[5], -x[1]}
}

// restoreSine16 does the inverse sine transform for 16 values.
//
// Parameters:
//   - v: the values.
//   - limit: the largest result.
func restoreSine16(v *[16]int32, limit int32) {
	x := [16]int32{v[15], v[0], v[13], v[2], v[11], v[4], v[9], v[6], v[7], v[8], v[5], v[10], v[3], v[12], v[1], v[14]}
	x[1], x[0] = turn(x[0], x[1], 201, 4091)
	x[3], x[2] = turn(x[2], x[3], 995, 3973)
	x[5], x[4] = turn(x[4], x[5], 1751, 3703)
	x[7], x[6] = turn(x[6], x[7], 2440, 3290)
	x[9], x[8] = turn(x[8], x[9], 3035, 2751)
	x[11], x[10] = turn(x[10], x[11], 3513, 2106)
	x[13], x[12] = turn(x[12], x[13], 3857, 1380)
	x[15], x[14] = turn(x[14], x[15], 4052, 601)

	x[0], x[8] = cross(x[0], x[8], limit)
	x[1], x[9] = cross(x[1], x[9], limit)
	x[2], x[10] = cross(x[2], x[10], limit)
	x[3], x[11] = cross(x[3], x[11], limit)
	x[4], x[12] = cross(x[4], x[12], limit)
	x[5], x[13] = cross(x[5], x[13], limit)
	x[6], x[14] = cross(x[6], x[14], limit)
	x[7], x[15] = cross(x[7], x[15], limit)

	x[9], x[8] = turn(x[8], x[9], 799, 4017)
	x[11], x[10] = turn(x[10], x[11], 3406, 2276)
	x[13], x[12] = turn(x[12], x[13], 4017, -799)
	x[15], x[14] = turn(x[14], x[15], 2276, -3406)

	x[0], x[4] = cross(x[0], x[4], limit)
	x[1], x[5] = cross(x[1], x[5], limit)
	x[2], x[6] = cross(x[2], x[6], limit)
	x[3], x[7] = cross(x[3], x[7], limit)
	x[8], x[12] = cross(x[8], x[12], limit)
	x[9], x[13] = cross(x[9], x[13], limit)
	x[10], x[14] = cross(x[10], x[14], limit)
	x[11], x[15] = cross(x[11], x[15], limit)

	x[5], x[4] = turn(x[4], x[5], 1567, 3784)
	x[7], x[6] = turn(x[6], x[7], 3784, -1567)
	x[13], x[12] = turn(x[12], x[13], 1567, 3784)
	x[15], x[14] = turn(x[14], x[15], 3784, -1567)

	x[0], x[2] = cross(x[0], x[2], limit)
	x[1], x[3] = cross(x[1], x[3], limit)
	x[4], x[6] = cross(x[4], x[6], limit)
	x[5], x[7] = cross(x[5], x[7], limit)
	x[8], x[10] = cross(x[8], x[10], limit)
	x[9], x[11] = cross(x[9], x[11], limit)
	x[12], x[14] = cross(x[12], x[14], limit)
	x[13], x[15] = cross(x[13], x[15], limit)

	x[3], x[2] = turn(x[2], x[3], 2896, 2896)
	x[7], x[6] = turn(x[6], x[7], 2896, 2896)
	x[11], x[10] = turn(x[10], x[11], 2896, 2896)
	x[15], x[14] = turn(x[14], x[15], 2896, 2896)

	*v = [16]int32{x[0], -x[8], x[12], -x[4], x[6], -x[14], x[10], -x[2], x[3], -x[11], x[15], -x[7], x[5], -x[13], x[9], -x[1]}
}

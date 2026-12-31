// Copyright (c) 2017-2018, Arm Limited.
// The MIT license applies to this file. See the file LICENSE.MIT.
//
// Changed: ported to Go from math/powf.c, math/powf_log2_data.c and math/exp2f_data.c in the Arm Optimized Routines.

package libraw

import "math"

// logStep has the values for one part of the range of the logarithm: 1/c and log2(c).
type logStep struct{ inverse, log float64 }

// log2Steps divides the range from about 0.7 to 1.4 into 16 parts.
var log2Steps = [16]logStep{
	{0x1.661ec79f8f3bep+0, -0x1.efec65b963019p-2},
	{0x1.571ed4aaf883dp+0, -0x1.b0b6832d4fca4p-2},
	{0x1.49539f0f010bp+0, -0x1.7418b0a1fb77bp-2},
	{0x1.3c995b0b80385p+0, -0x1.39de91a6dcf7bp-2},
	{0x1.30d190c8864a5p+0, -0x1.01d9bf3f2b631p-2},
	{0x1.25e227b0b8eap+0, -0x1.97c1d1b3b7afp-3},
	{0x1.1bb4a4a1a343fp+0, -0x1.2f9e393af3c9fp-3},
	{0x1.12358f08ae5bap+0, -0x1.960cbbf788d5cp-4},
	{0x1.0953f419900a7p+0, -0x1.a6f9db6475fcep-5},
	{0x1p+0, 0x0p+0},
	{0x1.e608cfd9a47acp-1, 0x1.338ca9f24f53dp-4},
	{0x1.ca4b31f026aap-1, 0x1.476a9543891bap-3},
	{0x1.b2036576afce6p-1, 0x1.e840b4ac4e4d2p-3},
	{0x1.9c2d163a1aa2dp-1, 0x1.40645f0c6651cp-2},
	{0x1.886e6037841edp-1, 0x1.88e9c2c1b9ff8p-2},
	{0x1.767dcf5534862p-1, 0x1.ce0a44eb17bccp-2},
}

// exp2Steps has the bits of 2^(i/32), without i/32 of an exponent step.
var exp2Steps = [32]uint64{
	0x3ff0000000000000, 0x3fefd9b0d3158574, 0x3fefb5586cf9890f, 0x3fef9301d0125b51,
	0x3fef72b83c7d517b, 0x3fef54873168b9aa, 0x3fef387a6e756238, 0x3fef1e9df51fdee1,
	0x3fef06fe0a31b715, 0x3feef1a7373aa9cb, 0x3feedea64c123422, 0x3feece086061892d,
	0x3feebfdad5362a27, 0x3feeb42b569d4f82, 0x3feeab07dd485429, 0x3feea47eb03a5585,
	0x3feea09e667f3bcd, 0x3fee9f75e8ec5f74, 0x3feea11473eb0187, 0x3feea589994cce13,
	0x3feeace5422aa0db, 0x3feeb737b0cdc5e5, 0x3feec49182a3f090, 0x3feed503b23e255d,
	0x3feee89f995ad3ad, 0x3feeff76f2fb5e47, 0x3fef199bdd85529c, 0x3fef3720dcef9069,
	0x3fef5818dcfba487, 0x3fef7c97337b9b5f, 0x3fefa4afa2a490da, 0x3fefd0765b6e4540,
}

// pow32 calculates x^y with 32-bit precision.
//
// The result is the same as the result of the C library that most Linux programs use. That result is
// not always the nearest number, and the interpolation of colors shows a difference in the last bit.
//
// Parameters:
//   - x: the base.
//   - y: the exponent.
func pow32(x, y float32) float32 {
	const smallestNormal = 0x1p-126
	if !(x >= smallestNormal && x <= math.MaxFloat32) {
		return float32(math.Pow(float64(x), float64(y))) // The special values.
	}
	product := float64(y) * log2(x)
	if !(math.Abs(product) < 126) {
		return float32(math.Pow(float64(x), float64(y)))
	}
	return exp2(product)
}

// log2 calculates the logarithm to the base 2.
//
// Parameters:
//   - x: the number, which must be positive and must have the full precision.
func log2(x float32) float64 {
	const offset = 0x3f330000 // The bits of the smallest number of the first part.
	bits := math.Float32bits(x)
	from := bits - offset
	step := &log2Steps[from>>19&15]
	exponent := from & 0xff800000
	z := float64(math.Float32frombits(bits - exponent))

	// The polynomial gives log2(1+r).
	r := math.FMA(z, step.inverse, -1)
	base := step.log + float64(int32(exponent)>>23)
	r2 := r * r
	high := math.FMA(0x1.27616c9496e0bp-2, r, -0x1.71969a075c67ap-2)
	low := math.FMA(0x1.ec70a6ca7baddp-2, r, -0x1.7154748bef6c8p-1)
	sum := math.FMA(low, r2, math.FMA(0x1.71547652ab82bp0, r, base))
	return math.FMA(high, r2*r2, sum)
}

// exp2 calculates 2^x. The result must be in the usual range of a 32-bit number.
//
// Parameters:
//   - x: the exponent.
func exp2(x float64) float32 {
	const shift = 0x1.8p47 // The sum with this number keeps five bits after the binary point.
	moved := x + shift
	number := math.Float64bits(moved)
	r := x - (moved - shift)
	scale := math.Float64frombits(exp2Steps[number&31] + number<<47)
	high := math.FMA(0x1.c6af84b912394p-5, r, 0x1.ebfce50fac4f3p-3)
	low := math.FMA(0x1.62e42ff0c52d6p-1, r, 1)
	return float32(math.FMA(high, r*r, low) * scale)
}

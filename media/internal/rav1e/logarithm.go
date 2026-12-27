// Copyright (c) 2017-2023, The rav1e contributors. All rights reserved
// Copyright 2026 The PictureMagic authors
//
// This source code is subject to the terms of the BSD 2 Clause License. It is in the file LICENSE of this directory.

// Changed: ported to Go from util/logexp.rs in rav1e 0.8.0.

package rav1e

import "math/bits"

// fixed is a number with 57 bits after the point.
type fixed int64

// fixedOf returns a number.
//
// Parameters:
//   - v: the number.
func fixedOf(v int) fixed { return fixed(v) << 57 }

// turns has the inverse hyperbolic tangent of 1/2, 1/4, 1/8, … divided by the logarithm of 2. Each number is multiplied by a larger
// power of 2.
var turns = [32]int64{
	0x32B803473F7AD0F4, 0x2F2A71BD4E25E916, 0x2E68B244BB93BA06, 0x2E39FB9198CE62E4,
	0x2E2E683F68565C8F, 0x2E2B850BE2077FC1, 0x2E2ACC58FE7B78DB, 0x2E2A9E2DE52FD5F2,
	0x2E2A92A338D53EEC, 0x2E2A8FC08F5E19B6, 0x2E2A8F07E51A485E, 0x2E2A8ED9BA8AF388,
	0x2E2A8ECE2FE7384A, 0x2E2A8ECB4D3E4B1A, 0x2E2A8ECA94940FE8, 0x2E2A8ECA6669811D,
	0x2E2A8ECA5ADEDD6A, 0x2E2A8ECA57FC347E, 0x2E2A8ECA57438A43, 0x2E2A8ECA57155FB4,
	0x2E2A8ECA5709D510, 0x2E2A8ECA5706F267, 0x2E2A8ECA570639BD, 0x2E2A8ECA57060B92,
	0x2E2A8ECA57060008, 0x2E2A8ECA5705FD25, 0x2E2A8ECA5705FC6C, 0x2E2A8ECA5705FC3E,
	0x2E2A8ECA5705FC33, 0x2E2A8ECA5705FC30, 0x2E2A8ECA5705FC2F, 0x2E2A8ECA5705FC2F,
}

// signed changes the sign of a number, if the mask is -1. The mask 0 changes nothing.
//
// Parameters:
//   - v: the number.
//   - mask: the mask.
func signed(v, mask int64) int64 { return (v + mask) ^ mask }

// power2 returns 2 to the power of a number, rounded.
//
// Parameters:
//   - v: the exponent.
func power2(v fixed) int64 {
	whole := int(v >> 57)
	if whole < 0 {
		return 0
	}
	if whole >= 63 {
		return 1<<63 - 1
	}
	result := int64(1) << 62
	// The program uses the CORDIC algorithm. It does the steps 3 and 12 two times.
	if rest := int64(v - fixedOf(whole)); rest != 0 {
		rest <<= 5
		result = 0x26A3D0E401DD846D
		step := func(i int, double bool) {
			mask := rest >> 63
			result += signed(result>>(i+1), mask)
			rest -= signed(turns[i], mask)
			if double {
				rest *= 2
			}
		}
		for i := range 32 {
			if i == 3 || i == 12 {
				step(i, false)
			}
			step(i, true)
		}
		low := int64(0)
		if whole > 30 {
			for i := 32; i < 61; i++ {
				if i == 39 {
					mask := rest >> 63
					low += int64(int32(signed(result>>i, mask)))
					rest -= signed(turns[31], mask)
				}
				mask := rest >> 63
				low += int64(int32(signed(result>>i, mask)))
				rest = (rest - signed(turns[31], mask)) * 2
			}
		}
		result = result<<1 + low
	}
	if whole < 62 {
		result = (result>>(61-whole) + 1) >> 1
	}
	return result
}

// logarithm returns the logarithm of a number to the base 2.
//
// Parameters:
//   - v: the number. It is larger than 0.
func logarithm(v int64) fixed {
	whole := 63 - bits.LeadingZeros64(uint64(v))
	var w int64
	if whole > 61 {
		w = v >> (whole - 61)
	} else {
		w = v << (61 - whole)
	}
	if w&(w-1) == 0 {
		return fixedOf(whole)
	}
	// This is the CORDIC algorithm. It does the steps 3, 12 and 39 two times.
	sum := int64(0)
	x, y := w+1<<61, w-1<<61
	step := func(i int) {
		mask := y >> 63
		sum += signed(turns[min(i, 31)]>>i, mask)
		dx := signed(y>>(i+1), mask)
		dy := signed(x>>(i+1), mask)
		x -= dx
		y -= dy
	}
	for i := range 62 {
		step(i)
		if i == 3 || i == 12 || i == 39 {
			step(i)
		}
	}
	return fixedOf(whole) + fixed((sum+8)>>4)
}

// logarithm11 returns the logarithm of a number to the base 2 with 11 bits after the point. It is less exact than [logarithm].
//
// Parameters:
//   - v: the number. It is larger than 0.
func logarithm11(v uint32) int32 {
	whole := bits.Len32(v)
	var n int32
	if whole > 16 {
		n = int32(v >> (whole - 16))
	} else {
		n = int32(v << (16 - whole))
	}
	n -= 32768 + 16384
	part := (n*(((n*(((n*(((n*-1402)>>15)+2546))>>15)-5216))>>15)+15745))>>15 - 6797
	return int32(whole)<<11 + part>>3
}

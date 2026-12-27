// Copyright 2026 The PictureMagic authors
//
// Licensed under the ImageMagick License (the "License"); you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	https://imagemagick.org/license/
//
// Unless required by applicable law or agreed to in writing, software distributed under the License is distributed on an
// "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied. See the License for the specific
// language governing permissions and limitations under the License.

//go:build !purego

#include "textflag.h"

// Registers of all functions:
//   R0  next sums            R1  number of sums to do   R8  position of the block in bytes
//   R2  rows                 R3  rows of the shares     R4  number of rows
//   R5  weights              R9  number of rows to do   V31 weight
//   R10, R13, R12            next row, next row of the shares, next weight
//   R11 samples of a row     R14 shares of a row

// Go to the first row.
#define START \
	MOVD R2, R10; \
	MOVD R3, R13; \
	MOVD R5, R12; \
	MOVD R4, R9

// Add 8 products to the sums a, b, c and d. A multiplication and an addition must not become one fused operation, because the result
// is then different.
#define MIX8(a, b, c, d) \
	VLD1.P 64(R11), [V16.D2, V17.D2, V18.D2, V19.D2]; \
	VFMUL V31.D2, V16.D2, V16.D2; \
	VFMUL V31.D2, V17.D2, V17.D2; \
	VFMUL V31.D2, V18.D2, V18.D2; \
	VFMUL V31.D2, V19.D2, V19.D2; \
	VFADD V16.D2, a, a; \
	VFADD V17.D2, b, b; \
	VFADD V18.D2, c, c; \
	VFADD V19.D2, d, d

// The same, but the share is a part of the weight.
#define SHARE8(a, b, c, d) \
	VLD1.P 64(R14), [V20.D2, V21.D2, V22.D2, V23.D2]; \
	VLD1.P 64(R11), [V16.D2, V17.D2, V18.D2, V19.D2]; \
	VFMUL V31.D2, V20.D2, V20.D2; \
	VFMUL V31.D2, V21.D2, V21.D2; \
	VFMUL V31.D2, V22.D2, V22.D2; \
	VFMUL V31.D2, V23.D2, V23.D2; \
	VFMUL V20.D2, V16.D2, V16.D2; \
	VFMUL V21.D2, V17.D2, V17.D2; \
	VFMUL V22.D2, V18.D2, V18.D2; \
	VFMUL V23.D2, V19.D2, V19.D2; \
	VFADD V16.D2, a, a; \
	VFADD V17.D2, b, b; \
	VFADD V18.D2, c, c; \
	VFADD V19.D2, d, d

// func mixBlocks(sums *float64, n int, from *[]float64, rows int, weights *float64)
TEXT ·mixBlocks(SB), NOSPLIT, $0-40
	MOVD sums+0(FP), R0
	MOVD n+8(FP), R1
	MOVD from+16(FP), R2
	MOVD rows+24(FP), R4
	MOVD weights+32(FP), R5
	MOVD ZR, R8

wide:
	CMP  $16, R1
	BLT  narrow
	VLD1.P 64(R0), [V0.D2, V1.D2, V2.D2, V3.D2]
	VLD1 (R0), [V4.D2, V5.D2, V6.D2, V7.D2]
	SUB  $64, R0
	START

wideRow:
	MOVD.P 24(R10), R11
	FMOVD.P 8(R12), F31
	VDUP V31.D[0], V31.D2
	ADD  R8, R11
	MIX8(V0.D2, V1.D2, V2.D2, V3.D2)
	MIX8(V4.D2, V5.D2, V6.D2, V7.D2)
	SUBS $1, R9
	BNE  wideRow
	VST1.P [V0.D2, V1.D2, V2.D2, V3.D2], 64(R0)
	VST1.P [V4.D2, V5.D2, V6.D2, V7.D2], 64(R0)
	ADD  $128, R8
	SUB  $16, R1
	B    wide

narrow:
	CBZ  R1, done
	VLD1 (R0), [V0.D2, V1.D2]
	START

narrowRow:
	MOVD.P 24(R10), R11
	FMOVD.P 8(R12), F31
	VDUP V31.D[0], V31.D2
	ADD  R8, R11
	VLD1 (R11), [V16.D2, V17.D2]
	VFMUL V31.D2, V16.D2, V16.D2
	VFMUL V31.D2, V17.D2, V17.D2
	VFADD V16.D2, V0.D2, V0.D2
	VFADD V17.D2, V1.D2, V1.D2
	SUBS $1, R9
	BNE  narrowRow
	VST1.P [V0.D2, V1.D2], 32(R0)
	ADD  $32, R8
	SUB  $4, R1
	B    narrow

done:
	RET

// func mixSharesBlocks(sums *float64, n int, from, shares *[]float64, rows int, weights *float64)
TEXT ·mixSharesBlocks(SB), NOSPLIT, $0-48
	MOVD sums+0(FP), R0
	MOVD n+8(FP), R1
	MOVD from+16(FP), R2
	MOVD shares+24(FP), R3
	MOVD rows+32(FP), R4
	MOVD weights+40(FP), R5
	MOVD ZR, R8

wide:
	CMP  $16, R1
	BLT  narrow
	VLD1.P 64(R0), [V0.D2, V1.D2, V2.D2, V3.D2]
	VLD1 (R0), [V4.D2, V5.D2, V6.D2, V7.D2]
	SUB  $64, R0
	START

wideRow:
	MOVD.P 24(R10), R11
	FMOVD.P 8(R12), F31
	VDUP V31.D[0], V31.D2
	ADD  R8, R11
	MOVD.P 24(R13), R14
	ADD  R8, R14
	SHARE8(V0.D2, V1.D2, V2.D2, V3.D2)
	SHARE8(V4.D2, V5.D2, V6.D2, V7.D2)
	SUBS $1, R9
	BNE  wideRow
	VST1.P [V0.D2, V1.D2, V2.D2, V3.D2], 64(R0)
	VST1.P [V4.D2, V5.D2, V6.D2, V7.D2], 64(R0)
	ADD  $128, R8
	SUB  $16, R1
	B    wide

narrow:
	CBZ  R1, done
	VLD1 (R0), [V0.D2, V1.D2]
	START

narrowRow:
	MOVD.P 24(R10), R11
	FMOVD.P 8(R12), F31
	VDUP V31.D[0], V31.D2
	ADD  R8, R11
	MOVD.P 24(R13), R14
	ADD  R8, R14
	VLD1 (R11), [V16.D2, V17.D2]
	VLD1 (R14), [V20.D2, V21.D2]
	VFMUL V31.D2, V20.D2, V20.D2
	VFMUL V31.D2, V21.D2, V21.D2
	VFMUL V20.D2, V16.D2, V16.D2
	VFMUL V21.D2, V17.D2, V17.D2
	VFADD V16.D2, V0.D2, V0.D2
	VFADD V17.D2, V1.D2, V1.D2
	SUBS $1, R9
	BNE  narrowRow
	VST1.P [V0.D2, V1.D2], 32(R0)
	ADD  $32, R8
	SUB  $4, R1
	B    narrow

done:
	RET

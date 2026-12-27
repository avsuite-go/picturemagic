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

#include "go_asm.h"
#include "textflag.h"

// Add 8 products of samples to the sums a, b, c and d. V31 has the weight.
#define SAMPLES8(a, b, c, d) \
	VLD1.P 32(R11), [V20.S4, V21.S4]; \
	VFCVTL V20.S2, V16.D2; \
	VFCVTL2 V20.S4, V17.D2; \
	VFCVTL V21.S2, V18.D2; \
	VFCVTL2 V21.S4, V19.D2; \
	VFMUL V31.D2, V16.D2, V16.D2; \
	VFMUL V31.D2, V17.D2, V17.D2; \
	VFMUL V31.D2, V18.D2, V18.D2; \
	VFMUL V31.D2, V19.D2, V19.D2; \
	VFADD V16.D2, a, a; \
	VFADD V17.D2, b, b; \
	VFADD V18.D2, c, c; \
	VFADD V19.D2, d, d

// Add a pixel with alpha to the sums a and b, and its share to the shares.
//   F31  weight   F30  weight·Unit   V20 the samples
#define COLOR(a, b, shares) \
	VFCVTL V20.S2, V16.D2; \
	VFCVTL2 V20.S4, V17.D2; \
	VMOV V17.D[1], V18; \
	FMULD F30, F18, F18; \
	FADDD F18, shares, shares; \
	VDUP V18.D[0], V19.D2; \
	VMOV V31.D[0], V18.D[1]; \
	VFMUL V19.D2, V16.D2, V16.D2; \
	VFMUL V18.D2, V17.D2, V17.D2; \
	VFADD V16.D2, a, a; \
	VFADD V17.D2, b, b

// func mixSamplesBlocks(sums *float64, n int, from *[]float32, rows int, weights *float64)
//
// The registers are the same as in rows_asm_arm64.s.
TEXT ·mixSamplesBlocks(SB), NOSPLIT, $0-40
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
	MOVD R2, R10
	MOVD R5, R12
	MOVD R4, R9

wideRow:
	MOVD.P 24(R10), R11
	FMOVD.P 8(R12), F31
	VDUP V31.D[0], V31.D2
	ADD  R8, R11
	SAMPLES8(V0.D2, V1.D2, V2.D2, V3.D2)
	SAMPLES8(V4.D2, V5.D2, V6.D2, V7.D2)
	SUBS $1, R9
	BNE  wideRow
	VST1.P [V0.D2, V1.D2, V2.D2, V3.D2], 64(R0)
	VST1.P [V4.D2, V5.D2, V6.D2, V7.D2], 64(R0)
	ADD  $64, R8
	SUB  $16, R1
	B    wide

narrow:
	CBZ  R1, done
	VLD1 (R0), [V0.D2, V1.D2]
	MOVD R2, R10
	MOVD R5, R12
	MOVD R4, R9

narrowRow:
	MOVD.P 24(R10), R11
	FMOVD.P 8(R12), F31
	VDUP V31.D[0], V31.D2
	ADD  R8, R11
	VLD1 (R11), [V20.S4]
	VFCVTL V20.S2, V16.D2
	VFCVTL2 V20.S4, V17.D2
	VFMUL V31.D2, V16.D2, V16.D2
	VFMUL V31.D2, V17.D2, V17.D2
	VFADD V16.D2, V0.D2, V0.D2
	VFADD V17.D2, V1.D2, V1.D2
	SUBS $1, R9
	BNE  narrowRow
	VST1.P [V0.D2, V1.D2], 32(R0)
	ADD  $16, R8
	SUB  $4, R1
	B    narrow

done:
	RET

// func mixColorsBlocks(sums, shares *float64, n int, from *[]float32, rows int, weights *float64)
//
// The program calculates two pixels at the same time. V0 to V3 have the sums, and F4 and F5 have the shares.
TEXT ·mixColorsBlocks(SB), NOSPLIT, $0-48
	MOVD sums+0(FP), R0
	MOVD shares+8(FP), R3
	MOVD n+16(FP), R1
	MOVD from+24(FP), R2
	MOVD rows+32(FP), R4
	MOVD weights+40(FP), R5
	FMOVD $(1.5259021896696422e-05), F29
	MOVD ZR, R8

pixels:
	VLD1 (R0), [V0.D2, V1.D2, V2.D2, V3.D2]
	FMOVD (R3), F4
	FMOVD 8(R3), F5
	MOVD R2, R10
	MOVD R5, R12
	MOVD R4, R9

row:
	MOVD.P 24(R10), R11
	FMOVD.P 8(R12), F31
	FMULD F29, F31, F30
	ADD  R8, R11
	VLD1.P 16(R11), [V20.S4]
	COLOR(V0.D2, V1.D2, F4)
	VLD1 (R11), [V20.S4]
	COLOR(V2.D2, V3.D2, F5)
	SUBS $1, R9
	BNE  row
	VST1.P [V0.D2, V1.D2, V2.D2, V3.D2], 64(R0)
	FMOVD.P F4, 8(R3)
	FMOVD.P F5, 8(R3)
	ADD  $32, R8
	SUBS $2, R1
	BNE  pixels
	RET

// func acrossSpans(sums *float64, source *float32, spans *Span, n int)
//
//   R0  next sums       R2  source    R3  next span   R1  number of spans to do
//   R12 next weight     R9  number of weights to do   R11 next pixel
TEXT ·acrossSpans(SB), NOSPLIT, $0-32
	MOVD sums+0(FP), R0
	MOVD source+8(FP), R2
	MOVD spans+16(FP), R3
	MOVD n+24(FP), R1
	MOVD $12, R7

span:
	MOVD Span_First(R3), R11
	MOVD Span_Weights(R3), R12
	MOVD (Span_Weights+8)(R3), R9
	MADD R7, R2, R11, R11
	VEOR V0.B16, V0.B16, V0.B16
	VEOR V1.B16, V1.B16, V1.B16
	CBZ  R9, save

pixel:
	FMOVD.P 8(R12), F31
	VDUP V31.D[0], V31.D2
	VLD1 (R11), [V20.S4]
	ADD  $12, R11
	VFCVTL V20.S2, V16.D2
	VFCVTL2 V20.S4, V17.D2
	VFMUL V31.D2, V16.D2, V16.D2
	VFMUL V31.D2, V17.D2, V17.D2
	VFADD V16.D2, V0.D2, V0.D2
	VFADD V17.D2, V1.D2, V1.D2
	SUBS $1, R9
	BNE  pixel

save:
	VST1 [V0.D2, V1.D2], (R0)
	ADD  $24, R0
	ADD  $Span__size, R3
	SUBS $1, R1
	BNE  span
	RET

// func acrossColorsSpans(sums, shares *float64, source *float32, spans *Span, n int)
//
// The registers are the same as in acrossSpans. R6 has the address of the next share.
TEXT ·acrossColorsSpans(SB), NOSPLIT, $0-40
	MOVD sums+0(FP), R0
	MOVD shares+8(FP), R6
	MOVD source+16(FP), R2
	MOVD spans+24(FP), R3
	MOVD n+32(FP), R1
	FMOVD $(1.5259021896696422e-05), F29

span:
	MOVD Span_First(R3), R11
	MOVD Span_Weights(R3), R12
	MOVD (Span_Weights+8)(R3), R9
	ADD  R11<<4, R2, R11
	VEOR V0.B16, V0.B16, V0.B16
	VEOR V1.B16, V1.B16, V1.B16
	FMOVD ZR, F4
	CBZ  R9, save

pixel:
	FMOVD.P 8(R12), F31
	FMULD F29, F31, F30
	VLD1.P 16(R11), [V20.S4]
	COLOR(V0.D2, V1.D2, F4)
	SUBS $1, R9
	BNE  pixel

save:
	VST1.P [V0.D2, V1.D2], 32(R0)
	FMOVD.P F4, 8(R6)
	ADD  $Span__size, R3
	SUBS $1, R1
	BNE  span
	RET

// func storeBlocks(out *float32, sums *float64, n int, scale float64)
TEXT ·storeBlocks(SB), NOSPLIT, $0-32
	MOVD out+0(FP), R0
	MOVD sums+8(FP), R2
	MOVD n+16(FP), R1
	FMOVD scale+24(FP), F31
	VDUP V31.D[0], V31.D2

loop:
	VLD1.P 32(R2), [V0.D2, V1.D2]
	VFMUL V31.D2, V0.D2, V0.D2
	VFMUL V31.D2, V1.D2, V1.D2
	VFCMEQ V0.D2, V0.D2, V2.D2 // The mask is 0 for NaN.
	VFCMEQ V1.D2, V1.D2, V3.D2
	VAND V2.B16, V0.B16, V0.B16
	VAND V3.B16, V1.B16, V1.B16
	VFCVTN V0.D2, V0.S2
	VFCVTN2 V1.D2, V0.S4
	VST1.P [V0.S4], 16(R0)
	SUBS $4, R1
	BNE  loop
	RET

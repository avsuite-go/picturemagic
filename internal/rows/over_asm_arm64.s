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

// The registers of the constants in the two functions.
#define CONSTANTS \
	FMOVD $(1.5259021896696422e-05), F31; \
	FMOVD $1.0, F30; \
	FMOVD $65535.0, F29; \
	FMOVD $1e-12, F28; \
	FMOVD $1e12, F27; \
	FMOVD $-1e12, F26; \
	VDUP V29.D[0], V25.D2

// Calculate one pixel. V0 and V1 have the pixel on top, and V2 and V3 have the pixel of the canvas. V0 gets the result.
//   F4  alpha of the pixel on top    F5  alpha of the canvas    F6  alpha of the result    F7  1/F6, multiplied by 65535
//
// 1/F6 is a large number if F6 is almost 0.
#define PIXEL \
	FMULD F31, F4, F4; \
	FMULD F31, F5, F5; \
	FADDD F5, F4, F6; \
	FMULD F5, F4, F7; \
	FSUBD F7, F6, F6; \
	FDIVD F6, F30, F7; \
	FCMPD $(0.0), F6; \
	FCSELD MI, F26, F27, F16; \
	FABSD F6, F17; \
	FCMPD F28, F17; \
	FCSELD MI, F16, F7, F7; \
	FMULD F29, F7, F7; \
	FMULD F31, F4, F16; \
	FMULD F31, F5, F17; \
	FSUBD F4, F30, F18; \
	FMULD F29, F6, F6; \
	VDUP V16.D[0], V16.D2; \
	VDUP V17.D[0], V17.D2; \
	VDUP V18.D[0], V18.D2; \
	VDUP V7.D[0], V7.D2; \
	VFMUL V16.D2, V0.D2, V0.D2; \
	VFMUL V16.D2, V1.D2, V1.D2; \
	VFMUL V17.D2, V2.D2, V2.D2; \
	VFMUL V17.D2, V3.D2, V3.D2; \
	VFMUL V18.D2, V2.D2, V2.D2; \
	VFMUL V18.D2, V3.D2, V3.D2; \
	VFADD V2.D2, V0.D2, V0.D2; \
	VFADD V3.D2, V1.D2, V1.D2; \
	VFMUL V7.D2, V0.D2, V0.D2; \
	VFMUL V7.D2, V1.D2, V1.D2; \
	VMOV V6.D[0], V1.D[1]; \
	VFCMLT $(0.0), V0.D2, V2.D2; \
	VFCMLT $(0.0), V1.D2, V3.D2; \
	VBIC V2.B16, V0.B16, V0.B16; \
	VBIC V3.B16, V1.B16, V1.B16; \
	VFMIN V25.D2, V0.D2, V0.D2; \
	VFMIN V25.D2, V1.D2, V1.D2; \
	VFCVTN V0.D2, V0.S2; \
	VFCVTN2 V1.D2, V0.S4

// func overPixels(canvas, top *float32, n int)
TEXT ·overPixels(SB), NOSPLIT, $0-24
	MOVD canvas+0(FP), R0
	MOVD top+8(FP), R1
	MOVD n+16(FP), R2
	CONSTANTS

pixel:
	VLD1.P 16(R1), [V20.S4]
	VLD1 (R0), [V21.S4]
	VFCVTL V20.S2, V0.D2
	VFCVTL2 V20.S4, V1.D2
	VFCVTL V21.S2, V2.D2
	VFCVTL2 V21.S4, V3.D2
	VMOV V1.D[1], V4
	VMOV V3.D[1], V5
	PIXEL
	VST1.P [V0.S4], 16(R0)
	SUBS $1, R2
	BNE  pixel
	RET

// func overSolidPixels(canvas, top *float32, n int)
TEXT ·overSolidPixels(SB), NOSPLIT, $0-24
	MOVD canvas+0(FP), R0
	MOVD top+8(FP), R1
	MOVD n+16(FP), R2
	CONSTANTS

pixel:
	VLD1.P 16(R1), [V20.S4]
	VLD1 (R0), [V21.S4]
	VFCVTL V20.S2, V0.D2
	VFCVTL2 V20.S4, V1.D2
	VFCVTL V21.S2, V2.D2
	VFCVTL2 V21.S4, V3.D2
	VMOV V1.D[1], V4
	FMOVD F29, F5 // The alpha of the canvas is 65535.
	PIXEL
	FMOVD F0, (R0)
	VMOV V0.S[2], R3
	MOVW R3, 8(R0)
	ADD  $12, R0
	SUBS $1, R2
	BNE  pixel
	RET

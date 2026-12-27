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

// Each number is in all four elements of a vector.
DATA unit<>+0(SB)/8, $1.5259021896696422e-05
DATA unit<>+8(SB)/8, $1.5259021896696422e-05
DATA unit<>+16(SB)/8, $1.5259021896696422e-05
DATA unit<>+24(SB)/8, $1.5259021896696422e-05
GLOBL unit<>(SB), RODATA|NOPTR, $32

DATA one<>+0(SB)/8, $1.0
DATA one<>+8(SB)/8, $1.0
DATA one<>+16(SB)/8, $1.0
DATA one<>+24(SB)/8, $1.0
GLOBL one<>(SB), RODATA|NOPTR, $32

DATA maximum<>+0(SB)/8, $65535.0
DATA maximum<>+8(SB)/8, $65535.0
DATA maximum<>+16(SB)/8, $65535.0
DATA maximum<>+24(SB)/8, $65535.0
GLOBL maximum<>(SB), RODATA|NOPTR, $32

DATA epsilon<>+0(SB)/8, $1e-12
DATA epsilon<>+8(SB)/8, $1e-12
DATA epsilon<>+16(SB)/8, $1e-12
DATA epsilon<>+24(SB)/8, $1e-12
GLOBL epsilon<>(SB), RODATA|NOPTR, $32

DATA large<>+0(SB)/8, $1e12
DATA large<>+8(SB)/8, $1e12
DATA large<>+16(SB)/8, $1e12
DATA large<>+24(SB)/8, $1e12
GLOBL large<>(SB), RODATA|NOPTR, $32

DATA negativeLarge<>+0(SB)/8, $-1e12
DATA negativeLarge<>+8(SB)/8, $-1e12
DATA negativeLarge<>+16(SB)/8, $-1e12
DATA negativeLarge<>+24(SB)/8, $-1e12
GLOBL negativeLarge<>(SB), RODATA|NOPTR, $32

// The registers of the constants in the two functions.
#define CONSTANTS \
	VMOVUPD unit<>(SB), Y15; \
	VMOVUPD one<>(SB), Y14; \
	VMOVUPD maximum<>(SB), Y13; \
	VMOVUPD epsilon<>(SB), Y12; \
	VMOVUPD large<>(SB), Y11; \
	VMOVUPD negativeLarge<>(SB), Y10; \
	VXORPD Y9, Y9, Y9

// Calculate one pixel. Y0 has the pixel on top, and Y1 has the pixel of the canvas. X0 gets the result.
//   Y2  alpha of the pixel on top    Y3  alpha of the canvas    Y4  alpha of the result    Y5  1/Y4, multiplied by 65535
//
// 1/Y4 is a large number if Y4 is almost 0. The order of the operands of VMAXPD and VMINPD is important: the result for NaN is NaN.
#define PIXEL \
	VPERMPD $0xFF, Y0, Y2; \
	VPERMPD $0xFF, Y1, Y3; \
	VMULPD Y15, Y2, Y2; \
	VMULPD Y15, Y3, Y3; \
	VADDPD Y3, Y2, Y4; \
	VMULPD Y3, Y2, Y5; \
	VSUBPD Y5, Y4, Y4; \
	VDIVPD Y4, Y14, Y5; \
	VCMPPD $1, Y9, Y4, Y6; \
	VBLENDVPD Y6, Y10, Y11, Y6; \
	VSUBPD Y4, Y9, Y7; \
	VMAXPD Y4, Y7, Y7; \
	VCMPPD $1, Y12, Y7, Y7; \
	VBLENDVPD Y7, Y6, Y5, Y5; \
	VMULPD Y13, Y5, Y5; \
	VMULPD Y15, Y2, Y6; \
	VMULPD Y0, Y6, Y6; \
	VMULPD Y15, Y3, Y7; \
	VMULPD Y1, Y7, Y7; \
	VSUBPD Y2, Y14, Y8; \
	VMULPD Y8, Y7, Y7; \
	VADDPD Y7, Y6, Y6; \
	VMULPD Y5, Y6, Y6; \
	VMULPD Y13, Y4, Y4; \
	VBLENDPD $8, Y4, Y6, Y6; \
	VMAXPD Y6, Y9, Y6; \
	VMINPD Y6, Y13, Y6; \
	VCVTPD2PSY Y6, X0

// func overPixels(canvas, top *float32, n int)
TEXT ·overPixels(SB), NOSPLIT, $0-24
	MOVQ canvas+0(FP), DI
	MOVQ top+8(FP), SI
	MOVQ n+16(FP), CX
	CONSTANTS

pixel:
	VCVTPS2PD (SI), Y0
	VCVTPS2PD (DI), Y1
	PIXEL
	VMOVUPS X0, (DI)
	ADDQ $16, SI
	ADDQ $16, DI
	DECQ CX
	JNZ  pixel
	VZEROUPPER
	RET

// func overSolidPixels(canvas, top *float32, n int)
TEXT ·overSolidPixels(SB), NOSPLIT, $0-24
	MOVQ canvas+0(FP), DI
	MOVQ top+8(FP), SI
	MOVQ n+16(FP), CX
	CONSTANTS

pixel:
	VCVTPS2PD (SI), Y0
	VCVTPS2PD (DI), Y1
	VBLENDPD $8, Y13, Y1, Y1 // The alpha of the canvas is 65535.
	PIXEL
	VMOVLPS X0, (DI)
	VEXTRACTPS $2, X0, 8(DI)
	ADDQ $16, SI
	ADDQ $12, DI
	DECQ CX
	JNZ  pixel
	VZEROUPPER
	RET

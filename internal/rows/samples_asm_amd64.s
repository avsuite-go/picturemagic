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

// The first list changes a weight to the weights of the four samples of a pixel: weight·Unit for the colors, and weight for alpha.
DATA factors<>+0(SB)/8, $1.5259021896696422e-05
DATA factors<>+8(SB)/8, $1.5259021896696422e-05
DATA factors<>+16(SB)/8, $1.5259021896696422e-05
DATA factors<>+24(SB)/8, $1.0
GLOBL factors<>(SB), RODATA|NOPTR, $32

DATA ones<>+0(SB)/8, $1.0
DATA ones<>+8(SB)/8, $1.0
DATA ones<>+16(SB)/8, $1.0
DATA ones<>+24(SB)/8, $1.0
GLOBL ones<>(SB), RODATA|NOPTR, $32

// Add 16 products of samples to the sums a, b, c and d.
#define SAMPLES16(at, a, b, c, d) \
	VCVTPS2PD (at+0)(R11), Y8; \
	VCVTPS2PD (at+16)(R11), Y9; \
	VCVTPS2PD (at+32)(R11), Y10; \
	VCVTPS2PD (at+48)(R11), Y11; \
	VMULPD Y15, Y8, Y8; \
	VMULPD Y15, Y9, Y9; \
	VMULPD Y15, Y10, Y10; \
	VMULPD Y15, Y11, Y11; \
	VADDPD Y8, a, a; \
	VADDPD Y9, b, b; \
	VADDPD Y10, c, c; \
	VADDPD Y11, d, d

// Add a pixel with alpha to its sums, and its share to the shares. Y15 has the weights, and Y14 has ones.
#define COLOR(pixel, sum, share) \
	VCVTPS2PD pixel, Y12; \
	VPERMPD $0xFF, Y12, Y13; \
	VBLENDPD $8, Y14, Y13, Y13; \
	VMULPD Y15, Y13, Y13; \
	VMULPD Y13, Y12, Y12; \
	VADDPD Y13, share, share; \
	VADDPD Y12, sum, sum

// func mixSamplesBlocks(sums *float64, n int, from *[]float32, rows int, weights *float64)
//
// The registers are the same as in rows_asm_amd64.s.
TEXT ·mixSamplesBlocks(SB), NOSPLIT, $0-40
	MOVQ sums+0(FP), DI
	MOVQ n+8(FP), CX
	MOVQ from+16(FP), SI
	MOVQ rows+24(FP), R8
	MOVQ weights+32(FP), R9
	XORQ AX, AX

wide:
	LEAQ 32(AX), R13
	CMPQ R13, CX
	JGT  narrow
	VMOVUPD (DI)(AX*8), Y0
	VMOVUPD 32(DI)(AX*8), Y1
	VMOVUPD 64(DI)(AX*8), Y2
	VMOVUPD 96(DI)(AX*8), Y3
	VMOVUPD 128(DI)(AX*8), Y4
	VMOVUPD 160(DI)(AX*8), Y5
	VMOVUPD 192(DI)(AX*8), Y6
	VMOVUPD 224(DI)(AX*8), Y7
	MOVQ SI, R10
	XORQ BX, BX

wideRow:
	MOVQ (R10), R11
	VBROADCASTSD (R9)(BX*8), Y15
	LEAQ (R11)(AX*4), R11
	SAMPLES16(0, Y0, Y1, Y2, Y3)
	SAMPLES16(64, Y4, Y5, Y6, Y7)
	ADDQ $24, R10
	INCQ BX
	CMPQ BX, R8
	JLT  wideRow
	VMOVUPD Y0, (DI)(AX*8)
	VMOVUPD Y1, 32(DI)(AX*8)
	VMOVUPD Y2, 64(DI)(AX*8)
	VMOVUPD Y3, 96(DI)(AX*8)
	VMOVUPD Y4, 128(DI)(AX*8)
	VMOVUPD Y5, 160(DI)(AX*8)
	VMOVUPD Y6, 192(DI)(AX*8)
	VMOVUPD Y7, 224(DI)(AX*8)
	MOVQ R13, AX
	JMP  wide

narrow:
	CMPQ AX, CX
	JGE  done
	VMOVUPD (DI)(AX*8), Y0
	MOVQ SI, R10
	XORQ BX, BX

narrowRow:
	MOVQ (R10), R11
	VBROADCASTSD (R9)(BX*8), Y15
	VCVTPS2PD (R11)(AX*4), Y8
	VMULPD Y15, Y8, Y8
	VADDPD Y8, Y0, Y0
	ADDQ $24, R10
	INCQ BX
	CMPQ BX, R8
	JLT  narrowRow
	VMOVUPD Y0, (DI)(AX*8)
	ADDQ $4, AX
	JMP  narrow

done:
	VZEROUPPER
	RET

// func mixColorsBlocks(sums, shares *float64, n int, from *[]float32, rows int, weights *float64)
//
// The program calculates two pixels at the same time.
//   DI  next sums   DX  next shares   CX  number of pixels to do   AX  position of the pixels in bytes of a row
//   Y0, Y1  sums    Y2, Y3  shares
TEXT ·mixColorsBlocks(SB), NOSPLIT, $0-48
	MOVQ sums+0(FP), DI
	MOVQ shares+8(FP), DX
	MOVQ n+16(FP), CX
	MOVQ from+24(FP), SI
	MOVQ rows+32(FP), R8
	MOVQ weights+40(FP), R9
	VMOVUPD ones<>(SB), Y14
	XORQ AX, AX

pixels:
	VMOVUPD (DI), Y0
	VMOVUPD 32(DI), Y1
	VMOVSD (DX), X2
	VMOVSD 8(DX), X3
	MOVQ SI, R10
	XORQ BX, BX

row:
	MOVQ (R10), R11
	VBROADCASTSD (R9)(BX*8), Y15
	VMULPD factors<>(SB), Y15, Y15
	COLOR((R11)(AX*1), Y0, Y2)
	COLOR(16(R11)(AX*1), Y1, Y3)
	ADDQ $24, R10
	INCQ BX
	CMPQ BX, R8
	JLT  row
	VMOVUPD Y0, (DI)
	VMOVUPD Y1, 32(DI)
	VMOVSD X2, (DX)
	VMOVSD X3, 8(DX)
	ADDQ $64, DI
	ADDQ $16, DX
	ADDQ $32, AX
	SUBQ $2, CX
	JG   pixels
	VZEROUPPER
	RET

// func acrossSpans(sums *float64, source *float32, spans *Span, n int)
//
//   DI  next sums   SI  source   DX  next span   CX  number of spans to do
//   R9  weights     R8  number of weights        BX  number of the weight    R11 next pixel
TEXT ·acrossSpans(SB), NOSPLIT, $0-32
	MOVQ sums+0(FP), DI
	MOVQ source+8(FP), SI
	MOVQ spans+16(FP), DX
	MOVQ n+24(FP), CX

span:
	MOVQ Span_First(DX), R11
	MOVQ Span_Weights(DX), R9
	MOVQ (Span_Weights+8)(DX), R8
	LEAQ (R11)(R11*2), R11
	LEAQ (SI)(R11*4), R11
	VXORPD Y0, Y0, Y0
	XORQ BX, BX
	TESTQ R8, R8
	JZ   save

pixel:
	VBROADCASTSD (R9)(BX*8), Y15
	VCVTPS2PD (R11), Y8
	VMULPD Y15, Y8, Y8
	VADDPD Y8, Y0, Y0
	ADDQ $12, R11
	INCQ BX
	CMPQ BX, R8
	JLT  pixel

save:
	VMOVUPD Y0, (DI)
	ADDQ $24, DI
	ADDQ $Span__size, DX
	DECQ CX
	JNZ  span
	VZEROUPPER
	RET

// func acrossColorsSpans(sums, shares *float64, source *float32, spans *Span, n int)
//
// The registers are the same as in acrossSpans. R10 has the address of the next share.
TEXT ·acrossColorsSpans(SB), NOSPLIT, $0-40
	MOVQ sums+0(FP), DI
	MOVQ shares+8(FP), R10
	MOVQ source+16(FP), SI
	MOVQ spans+24(FP), DX
	MOVQ n+32(FP), CX
	VMOVUPD ones<>(SB), Y14
	VMOVUPD factors<>(SB), Y7

span:
	MOVQ Span_First(DX), R11
	MOVQ Span_Weights(DX), R9
	MOVQ (Span_Weights+8)(DX), R8
	SHLQ $4, R11
	ADDQ SI, R11
	VXORPD Y0, Y0, Y0
	VXORPD Y1, Y1, Y1
	XORQ BX, BX
	TESTQ R8, R8
	JZ   save

pixel:
	VBROADCASTSD (R9)(BX*8), Y15
	VMULPD Y7, Y15, Y15
	COLOR((R11), Y0, Y1)
	ADDQ $16, R11
	INCQ BX
	CMPQ BX, R8
	JLT  pixel

save:
	VMOVUPD Y0, (DI)
	VMOVSD X1, (R10)
	ADDQ $32, DI
	ADDQ $8, R10
	ADDQ $Span__size, DX
	DECQ CX
	JNZ  span
	VZEROUPPER
	RET

// func storeBlocks(out *float32, sums *float64, n int, scale float64)
TEXT ·storeBlocks(SB), NOSPLIT, $0-32
	MOVQ out+0(FP), DI
	MOVQ sums+8(FP), SI
	MOVQ n+16(FP), CX
	VBROADCASTSD scale+24(FP), Y15
	XORQ AX, AX

loop:
	VMULPD (SI)(AX*8), Y15, Y0
	VCMPPD $7, Y0, Y0, Y1 // The mask is 0 for NaN.
	VANDPD Y1, Y0, Y0
	VCVTPD2PSY Y0, X0
	VMOVUPS X0, (DI)(AX*4)
	ADDQ $4, AX
	CMPQ AX, CX
	JLT  loop
	VZEROUPPER
	RET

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
//   DI  sums              CX  number of sums        AX  position of the first sum of the block
//   SI  rows              DX  rows of the shares    R8  number of rows
//   R9  weights           BX  number of the row     R10 position in the list of rows
//   R11 samples of a row  R12 shares of a row       Y15 weight

// Load or store the 32 sums of a wide block.
#define LOAD32 \
	VMOVUPD (DI)(AX*8), Y0; \
	VMOVUPD 32(DI)(AX*8), Y1; \
	VMOVUPD 64(DI)(AX*8), Y2; \
	VMOVUPD 96(DI)(AX*8), Y3; \
	VMOVUPD 128(DI)(AX*8), Y4; \
	VMOVUPD 160(DI)(AX*8), Y5; \
	VMOVUPD 192(DI)(AX*8), Y6; \
	VMOVUPD 224(DI)(AX*8), Y7

#define STORE32 \
	VMOVUPD Y0, (DI)(AX*8); \
	VMOVUPD Y1, 32(DI)(AX*8); \
	VMOVUPD Y2, 64(DI)(AX*8); \
	VMOVUPD Y3, 96(DI)(AX*8); \
	VMOVUPD Y4, 128(DI)(AX*8); \
	VMOVUPD Y5, 160(DI)(AX*8); \
	VMOVUPD Y6, 192(DI)(AX*8); \
	VMOVUPD Y7, 224(DI)(AX*8)

// Get the address of the current block in the next row, and the weight of the row.
#define ROW \
	MOVQ (SI)(R10*1), R11; \
	VBROADCASTSD (R9)(BX*8), Y15; \
	LEAQ (R11)(AX*8), R11

#define SHARE \
	MOVQ (DX)(R10*1), R12; \
	LEAQ (R12)(AX*8), R12

// Add 16 products to the sums a, b, c and d.
#define MIX16(at, a, b, c, d) \
	VMULPD (at+0)(R11), Y15, Y8; \
	VMULPD (at+32)(R11), Y15, Y9; \
	VMULPD (at+64)(R11), Y15, Y10; \
	VMULPD (at+96)(R11), Y15, Y11; \
	VADDPD Y8, a, a; \
	VADDPD Y9, b, b; \
	VADDPD Y10, c, c; \
	VADDPD Y11, d, d

// The same, but the share is a part of the weight.
#define SHARE16(at, a, b, c, d) \
	VMULPD (at+0)(R12), Y15, Y8; \
	VMULPD (at+32)(R12), Y15, Y9; \
	VMULPD (at+64)(R12), Y15, Y10; \
	VMULPD (at+96)(R12), Y15, Y11; \
	VMULPD (at+0)(R11), Y8, Y8; \
	VMULPD (at+32)(R11), Y9, Y9; \
	VMULPD (at+64)(R11), Y10, Y10; \
	VMULPD (at+96)(R11), Y11, Y11; \
	VADDPD Y8, a, a; \
	VADDPD Y9, b, b; \
	VADDPD Y10, c, c; \
	VADDPD Y11, d, d

// Go to the next row. The size of a slice is 24 bytes.
#define NEXT(loop) \
	ADDQ $24, R10; \
	INCQ BX; \
	CMPQ BX, R8; \
	JLT loop

// func mixBlocks(sums *float64, n int, from *[]float64, rows int, weights *float64)
TEXT ·mixBlocks(SB), NOSPLIT, $0-40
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
	LOAD32
	XORQ R10, R10
	XORQ BX, BX

wideRow:
	ROW
	MIX16(0, Y0, Y1, Y2, Y3)
	MIX16(128, Y4, Y5, Y6, Y7)
	NEXT(wideRow)
	STORE32
	MOVQ R13, AX
	JMP  wide

narrow:
	CMPQ AX, CX
	JGE  done
	VMOVUPD (DI)(AX*8), Y0
	XORQ R10, R10
	XORQ BX, BX

narrowRow:
	ROW
	VMULPD (R11), Y15, Y8
	VADDPD Y8, Y0, Y0
	NEXT(narrowRow)
	VMOVUPD Y0, (DI)(AX*8)
	ADDQ $4, AX
	JMP  narrow

done:
	VZEROUPPER
	RET

// func mixSharesBlocks(sums *float64, n int, from, shares *[]float64, rows int, weights *float64)
TEXT ·mixSharesBlocks(SB), NOSPLIT, $0-48
	MOVQ sums+0(FP), DI
	MOVQ n+8(FP), CX
	MOVQ from+16(FP), SI
	MOVQ shares+24(FP), DX
	MOVQ rows+32(FP), R8
	MOVQ weights+40(FP), R9
	XORQ AX, AX

wide:
	LEAQ 32(AX), R13
	CMPQ R13, CX
	JGT  narrow
	LOAD32
	XORQ R10, R10
	XORQ BX, BX

wideRow:
	ROW
	SHARE
	SHARE16(0, Y0, Y1, Y2, Y3)
	SHARE16(128, Y4, Y5, Y6, Y7)
	NEXT(wideRow)
	STORE32
	MOVQ R13, AX
	JMP  wide

narrow:
	CMPQ AX, CX
	JGE  done
	VMOVUPD (DI)(AX*8), Y0
	XORQ R10, R10
	XORQ BX, BX

narrowRow:
	ROW
	SHARE
	VMULPD (R12), Y15, Y8
	VMULPD (R11), Y8, Y8
	VADDPD Y8, Y0, Y0
	NEXT(narrowRow)
	VMOVUPD Y0, (DI)(AX*8)
	ADDQ $4, AX
	JMP  narrow

done:
	VZEROUPPER
	RET

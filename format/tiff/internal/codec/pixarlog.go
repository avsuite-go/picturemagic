// Copyright (c) 1996-1997 Sam Leffler
// Copyright (c) 1996 Pixar
// The libtiff notice is in the file NOTICE.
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

// Changed: ported to Go from tif_pixarlog.c in libtiff 4.5.1.

package codec

import (
	"encoding/binary"
	"math"
	"sync"
)

// pixarCodes is the number of codes of PixarLog. A code has 11 bits.
const pixarCodes = 1 << 11

// pixarTable returns the light for each code. The low codes have equal steps, and the other codes have equal factors.
var pixarTable = sync.OnceValue(func() *[pixarCodes]float32 {
	const one = 1250 // The code for full intensity.
	linear := int(1 / math.Log(1.004))
	factor := 1 / float64(linear)
	base := math.Exp(-factor * one)
	step := base * factor * math.E
	table := &[pixarCodes]float32{}
	for i := range table {
		if i < linear {
			table[i] = float32(float64(i) * step)
		} else {
			table[i] = float32(base * math.Exp(factor*float64(i)))
		}
	}
	return table
})

// decodePixarLog reads the method of Pixar for images with a large range of intensity. It gives samples with 8 or 16 bits, or
// floating-point numbers with 32 bits.
func decodePixarLog(b *Block, dst, src []byte) error {
	size := b.Bits / 8
	if b.Bits != 8 && b.Bits != 16 && b.Bits != 32 || b.Float != (b.Bits == 32) {
		return corrupt("the number of bits for PixarLog")
	}
	codes := make([]byte, len(dst)/size*2)
	if err := decodeDeflate(b, codes, src); err != nil {
		return err
	}
	order, table := b.order(), pixarTable()
	rowCodes := b.Width * b.Samples
	previous := make([]uint16, b.Samples)
	for i := 0; i < len(codes)/2; i++ {
		if i%rowCodes == 0 {
			clear(previous)
		}
		// The file has the differences between adjacent pixels.
		code := &previous[i%rowCodes%b.Samples]
		*code += order.Uint16(codes[2*i:])
		v := table[*code%pixarCodes]
		switch b.Bits {
		case 8:
			dst[i] = byte(min(v*255+.5, 255))
		case 16:
			binary.LittleEndian.PutUint16(dst[2*i:], uint16(min(v*65535+.5, 65535)))
		default:
			binary.LittleEndian.PutUint32(dst[4*i:], math.Float32bits(v))
		}
	}
	return nil
}

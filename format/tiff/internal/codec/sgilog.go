// Copyright (c) 1997 Greg Ward Larson
// Copyright (c) 1997 Silicon Graphics, Inc.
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

// Changed: ported to Go from tif_luv.c and uvcode.h in libtiff 4.5.1.

package codec

import (
	"encoding/binary"
	"math"
	"sort"
)

// decodeSGILog reads the methods of SGI for images with a large range of intensity.
//
// The number and the type of the samples select the result. An image with colors gives the components X, Y and Z as floating-point
// numbers, L, u and v as integers with 16 bits, or red, green and blue as integers with 8 bits. An image without colors gives only
// Y, L or gray. An integer with 32 bits gets the codes of the file.
func decodeSGILog(b *Block, dst, src []byte) error {
	raw := !b.Luminance && b.Samples == 1 && b.Bits == 32 && !b.Float
	samples := 3
	if b.Luminance {
		samples = 1
	}
	if !raw && (b.Samples != samples || b.Float != (b.Bits == 32) || b.Bits != 8 && b.Bits != 16 && b.Bits != 32) {
		return corrupt("the type of the samples for SGILog")
	}
	size := b.Samples * b.Bits / 8
	codes := make([]uint32, b.RowBytes/size)
	for ; len(dst) >= b.RowBytes; dst = dst[b.RowBytes:] {
		var err error
		switch {
		case b.Method == SGILog24 && !b.Luminance:
			src, err = triples(codes, src)
		case b.Luminance:
			src, err = planes(codes, src, 8)
		default:
			src, err = planes(codes, src, 24)
		}
		if err != nil {
			return err
		}
		for i, code := range codes {
			out := dst[i*size:][:size]
			switch {
			case raw:
				binary.LittleEndian.PutUint32(out, code)
			case b.Luminance:
				putLuminance(out, code)
			default:
				putColor(out, code, b.Method == SGILog24)
			}
		}
	}
	return nil
}

// triples reads codes that use three bytes. It returns the remaining data.
func triples(codes []uint32, src []byte) ([]byte, error) {
	if len(src) < 3*len(codes) {
		return nil, errShort
	}
	for i := range codes {
		codes[i] = uint32(src[3*i])<<16 | uint32(src[3*i+1])<<8 | uint32(src[3*i+2])
	}
	return src[3*len(codes):], nil
}

// planes reads the codes of a row. The file has the high bytes of all codes first, in runs. The function returns the remaining data.
//
// Parameters:
//   - codes: the destination.
//   - src: the data.
//   - shift: the position of the high byte in a code.
func planes(codes []uint32, src []byte, shift int) ([]byte, error) {
	clear(codes)
	for ; shift >= 0; shift -= 8 {
		for i := 0; i < len(codes); {
			if len(src) < 2 {
				return nil, errShort
			}
			n := int(src[0])
			src = src[1:]
			if n >= 128 {
				for range min(n-126, len(codes)-i) {
					codes[i] |= uint32(src[0]) << shift
					i++
				}
				src = src[1:]
				continue
			}
			n = min(n, len(codes)-i)
			if len(src) < n {
				return nil, errShort
			}
			for _, v := range src[:n] {
				codes[i] |= uint32(v) << shift
				i++
			}
			src = src[n:]
		}
	}
	return src, nil
}

// putLuminance writes the luminance of a pixel. The length of out selects the type.
func putLuminance(out []byte, code uint32) {
	switch len(out) {
	case 1:
		out[0] = gamma2(luminance16(code))
	case 2:
		binary.LittleEndian.PutUint16(out, uint16(code))
	default:
		putFloat(out, luminance16(code))
	}
}

// putColor writes the color of a pixel. The length of out selects the type.
//
// Parameters:
//   - out: the destination.
//   - code: the code of the file.
//   - short: tells that the code has 24 bits, and not 32.
func putColor(out []byte, code uint32, short bool) {
	var l, u, v float64
	if short {
		l = luminance10(code >> 14 & 0x3ff)
		u, v = chromaticity(int(code & 0x3fff))
	} else {
		const scale = 1. / 410
		l = luminance16(code >> 16)
		u, v = scale*(float64(code>>8&0xff)+.5), scale*(float64(code&0xff)+.5)
	}
	if len(out) == 6 {
		light := uint16(code >> 16)
		if short {
			light = uint16(code>>12&0xffd + 13314)
		}
		binary.LittleEndian.PutUint16(out, light)
		binary.LittleEndian.PutUint16(out[2:], uint16(u*(1<<15)))
		binary.LittleEndian.PutUint16(out[4:], uint16(v*(1<<15)))
		return
	}
	var x, z float64
	if l > 0 {
		s := 1 / (float64(6*u) - float64(16*v) + 12)
		cx, cy := 9*u*s, 4*v*s
		x, z = float64(float32(cx/cy*l)), float64(float32((1-cx-cy)/cy*l))
		l = float64(float32(l))
	} else {
		l = 0
	}
	if len(out) == 12 {
		putFloat(out, x)
		putFloat(out[4:], l)
		putFloat(out[8:], z)
		return
	}
	out[0] = gamma2(float64(2.690*x) + float64(-1.276*l) + float64(-0.414*z))
	out[1] = gamma2(float64(-1.022*x) + float64(1.978*l) + float64(0.044*z))
	out[2] = gamma2(float64(0.061*x) + float64(-0.224*l) + float64(1.163*z))
}

// putFloat writes a floating-point number with 32 bits.
func putFloat(out []byte, v float64) {
	binary.LittleEndian.PutUint32(out, math.Float32bits(float32(v)))
}

// gamma2 returns the integer with 8 bits for linear light, with the exponent 2.
func gamma2(v float64) byte {
	switch {
	case v <= 0:
		return 0
	case v >= 1:
		return 255
	default:
		return byte(256 * math.Sqrt(v))
	}
}

// luminance16 returns the light for a code with 15 bits and a sign.
func luminance16(code uint32) float64 {
	e := code & 0x7fff
	if e == 0 {
		return 0
	}
	y := math.Exp(float64(math.Ln2/256*(float64(e)+.5)) - math.Ln2*64)
	if code&0x8000 != 0 {
		return -y
	}
	return y
}

// luminance10 returns the light for a code with 10 bits.
func luminance10(code uint32) float64 {
	if code == 0 {
		return 0
	}
	return math.Exp(float64(math.Ln2/64*(float64(code)+.5)) - math.Ln2*12)
}

// uvCount is the number of colors in the table.
const uvCount = 16289

// chromaticity returns the components u and v for a code with 14 bits. A code that is not in the table gives white.
func chromaticity(code int) (u, v float64) {
	if code >= uvCount {
		return 0.210526316, 0.473684211
	}
	const step, first = float64(float32(0.003500)), float64(float32(0.016940))
	row := sort.Search(len(uvRows), func(i int) bool { return uvRows[i].first > code }) - 1
	r := uvRows[row]
	return float64(r.start) + (float64(code-r.first)+.5)*step, first + (float64(row)+.5)*step
}

// uvRows has the rows of colors with the same component v. Each row has the lowest component u, and the code of this color.
var uvRows = [163]struct {
	start float32
	first int
}{
	{0.247663, 0}, {0.243779, 4}, {0.241684, 10}, {0.237874, 17}, {0.235906, 26}, {0.232153, 36}, {0.228352, 48}, {0.226259, 62},
	{0.222371, 77}, {0.220410, 94}, {0.214710, 112}, {0.212714, 133}, {0.210721, 155}, {0.204976, 178}, {0.202986, 204}, {0.199245, 231},
	{0.195525, 260}, {0.193560, 291}, {0.189878, 323}, {0.186216, 357}, {0.186216, 393}, {0.182592, 429}, {0.179003, 467}, {0.175466, 507},
	{0.172001, 549}, {0.172001, 593}, {0.168612, 637}, {0.168612, 683}, {0.163575, 729}, {0.158642, 778}, {0.158642, 830}, {0.158642, 882},
	{0.153815, 934}, {0.153815, 989}, {0.149097, 1044}, {0.149097, 1102}, {0.142746, 1160}, {0.142746, 1222}, {0.142746, 1284}, {0.138270, 1346},
	{0.138270, 1411}, {0.138270, 1476}, {0.132166, 1541}, {0.132166, 1610}, {0.126204, 1679}, {0.126204, 1752}, {0.126204, 1825}, {0.120381, 1898},
	{0.120381, 1975}, {0.120381, 2052}, {0.120381, 2129}, {0.112962, 2206}, {0.112962, 2288}, {0.112962, 2370}, {0.107450, 2452}, {0.107450, 2538},
	{0.107450, 2624}, {0.107450, 2710}, {0.100343, 2796}, {0.100343, 2887}, {0.100343, 2978}, {0.095126, 3069}, {0.095126, 3164}, {0.095126, 3259},
	{0.095126, 3354}, {0.088276, 3449}, {0.088276, 3549}, {0.088276, 3649}, {0.088276, 3749}, {0.081523, 3849}, {0.081523, 3954}, {0.081523, 4059},
	{0.081523, 4164}, {0.074861, 4269}, {0.074861, 4379}, {0.074861, 4489}, {0.074861, 4599}, {0.068290, 4709}, {0.068290, 4824}, {0.068290, 4939},
	{0.068290, 5054}, {0.063573, 5169}, {0.063573, 5288}, {0.063573, 5407}, {0.063573, 5526}, {0.057219, 5645}, {0.057219, 5769}, {0.057219, 5893},
	{0.057219, 6017}, {0.050985, 6141}, {0.050985, 6270}, {0.050985, 6399}, {0.050985, 6528}, {0.050985, 6657}, {0.044859, 6786}, {0.044859, 6920},
	{0.044859, 7054}, {0.044859, 7188}, {0.040571, 7322}, {0.040571, 7460}, {0.040571, 7598}, {0.040571, 7736}, {0.036339, 7874}, {0.036339, 8016},
	{0.036339, 8158}, {0.036339, 8300}, {0.032139, 8442}, {0.032139, 8588}, {0.032139, 8734}, {0.032139, 8880}, {0.027947, 9026}, {0.027947, 9176},
	{0.027947, 9326}, {0.023739, 9476}, {0.023739, 9630}, {0.023739, 9784}, {0.023739, 9938}, {0.019504, 10092}, {0.019504, 10250}, {0.019504, 10408},
	{0.016976, 10566}, {0.016976, 10727}, {0.016976, 10888}, {0.016976, 11049}, {0.012639, 11210}, {0.012639, 11375}, {0.012639, 11540}, {0.009991, 11705},
	{0.009991, 11873}, {0.009991, 12041}, {0.009016, 12209}, {0.009016, 12379}, {0.009016, 12549}, {0.006217, 12719}, {0.006217, 12892}, {0.005097, 13065},
	{0.005097, 13240}, {0.005097, 13415}, {0.003909, 13590}, {0.003909, 13767}, {0.002340, 13944}, {0.002389, 14121}, {0.001068, 14291}, {0.001653, 14455},
	{0.000717, 14612}, {0.001614, 14762}, {0.000270, 14905}, {0.000484, 15041}, {0.001103, 15170}, {0.001242, 15293}, {0.001188, 15408}, {0.001011, 15517},
	{0.000709, 15620}, {0.000301, 15717}, {0.002416, 15806}, {0.003251, 15888}, {0.003246, 15964}, {0.004141, 16033}, {0.005963, 16095}, {0.008839, 16150},
	{0.010490, 16197}, {0.016994, 16237}, {0.023659, 16268},
}

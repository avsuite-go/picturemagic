// Copyright 1999 ImageMagick Studio LLC, a non-profit organization dedicated to making software imaging solutions freely
// available.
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

// Changed: ported to Go from coders/tiff.c in ImageMagick 7.1.2-39.

package tiff

import (
	"encoding/binary"
	"math"

	"github.com/avsuite-go/picturemagic/raster"
)

// pixels returns a block without compression. The part of a tile that is not in the image has zeros.
//
// Parameters:
//   - x, y: the position of the block in the image.
//   - plane: the number of the first sample in the block.
//   - pack: the function from [encoder.packer].
func (e *encoder) pixels(x, y, plane int, pack func(dst []byte, src []float32)) []byte {
	m, samples, rowBytes := e.image, e.samples(), e.rowBytes()
	width, height := min(e.blockWidth, m.Width()-x), min(e.blockHeight, m.Height()-y)
	rows := height
	if e.tiled {
		rows = e.blockHeight
	}
	data := make([]byte, rows*rowBytes)
	row := make([]float32, width*samples)
	for i := range height {
		e.collect(row, x, y+i)
		part := row
		if e.separate {
			for j := range width {
				part[j] = row[j*samples+plane]
			}
			part = row[:width]
		}
		pack(data[i*rowBytes:], part)
	}
	return data
}

// collect puts the samples of a row in the order of the file.
//
// Parameters:
//   - dst: the destination, which gives the number of pixels.
//   - x, y: the position of the first pixel.
func (e *encoder) collect(dst []float32, x, y int) {
	m, samples := e.image, e.samples()
	n, alpha := len(m.Channels()), m.Offset(raster.Alpha)
	src := m.Row(y)[x*n:]
	red, green, blue := m.ColorOffsets()
	full := samples // The number of samples without alpha.
	if alpha >= 0 {
		full--
	}
	if n == samples && e.photometric == photoRGB && (alpha < 0 || alpha == 3 && e.extra != extraAssociated && e.bits > 1) {
		copy(dst, src) // This is the most frequent case. It needs no change of the samples.
		return
	}
	for ; len(dst) > 0; dst, src = dst[samples:], src[n:] {
		p := dst[:samples]
		factor := 1.0
		if alpha >= 0 {
			p[full] = src[alpha]
			if e.extra == extraAssociated {
				factor = 1.0 / raster.Max * float64(src[alpha])
			}
			if e.bits == 1 && src[alpha] != raster.Max {
				p[full] = 0 // Only an opaque pixel is visible.
			}
		}
		switch e.photometric {
		case photoIndex:
			p[0] = src[m.Offset(raster.Index)]
			continue
		case blackIsZero, whiteIsZero:
			p[0] = e.gray(float32(raster.Luma(src[red], src[green], src[blue]) * factor))
			continue
		case photoInks:
			p[3] = float32(factor * float64(src[m.Offset(raster.Black)]))
		}
		p[0], p[1], p[2] = src[red], src[green], src[blue]
		if e.photometric == photoLab {
			p[1], p[2] = toSigned(p[1]), toSigned(p[2])
		}
		if factor != 1 {
			for i := range p[:3] {
				p[i] = float32(factor * float64(p[i]))
			}
		}
	}
}

// gray returns the sample for a gray pixel.
//
// Parameters:
//   - v: the brightness.
func (e *encoder) gray(v float32) float32 {
	if e.bits == 1 {
		if v < raster.Max/2.0 {
			v = 0
		} else {
			v = raster.Max
		}
	}
	if e.photometric == whiteIsZero {
		return raster.Max - v
	}
	return v
}

// toSigned changes a color component of Lab to the value in the file. It is the opposite of [fromSigned].
func toSigned(v float32) float32 {
	r := 1.0/raster.Max*float64(v) - 0.5
	if r < 0 {
		r++
	}
	return float32(raster.Max * r)
}

// packer returns the function that changes the samples of a row to bytes.
func (e *encoder) packer() func(dst []byte, src []float32) {
	float := e.format == formatFloat
	switch {
	case e.photometric == photoIndex:
		return func(dst []byte, src []float32) {
			putIntegers(e.bits, dst, len(src), func(i int) uint32 { return uint32(src[i]) })
		}
	case float && e.bits == 24:
		return func(dst []byte, src []float32) {
			for i, v := range src {
				bits := to24(float32(1.0 / raster.Max * float64(v)))
				dst[3*i], dst[3*i+1], dst[3*i+2] = byte(bits), byte(bits>>8), byte(bits>>16)
			}
		}
	case float && e.bits == 64:
		return func(dst []byte, src []float32) {
			for i, v := range src {
				binary.LittleEndian.PutUint64(dst[8*i:], math.Float64bits(1.0/raster.Max*float64(v)))
			}
		}
	case e.bits == 8 || e.bits == 16 || e.bits == 32:
		return raster.Layout{Depth: e.bits, Float: float, LittleEndian: true}.Packer()
	}
	limit := raster.DepthMax(e.bits)
	return func(dst []byte, src []float32) {
		putIntegers(e.bits, dst, len(src), func(i int) uint32 { return uint32(raster.ToRange(src[i], limit)) })
	}
}

// putIntegers writes the integers of a row. The order of the bits is the same as in [eachInteger].
//
// Parameters:
//   - bits: the number of bits of an integer, from 1 to 32.
//   - dst: the destination.
//   - n: the number of integers.
//   - value: the function that returns an integer. It gets the number of the integer.
func putIntegers(bits int, dst []byte, n int, value func(i int) uint32) {
	switch bits {
	case 8:
		for i := range dst[:n] {
			dst[i] = byte(value(i))
		}
	case 16:
		for i := range n {
			binary.LittleEndian.PutUint16(dst[2*i:], uint16(value(i)))
		}
	case 32:
		for i := range n {
			binary.LittleEndian.PutUint32(dst[4*i:], value(i))
		}
	default:
		var window uint64
		filled := 0
		for i := range n {
			window = window<<bits | uint64(value(i))
			for filled += bits; filled >= 8; dst = dst[1:] {
				filled -= 8
				dst[0] = byte(window >> filled)
			}
		}
		if filled > 0 {
			dst[0] = byte(window << (8 - filled))
		}
	}
}

// to24 returns a floating-point number with 24 bits. It is the opposite of [from24].
func to24(v float32) uint32 {
	bits := math.Float32bits(v)
	sign, exponent, fraction := bits>>8&0x800000, bits>>23&0xff, bits&0x7fffff
	switch {
	case exponent == 0xff: // Infinity or NaN.
		if fraction == 0 {
			return sign | 0x7f0000
		}
		return sign | 0x7f0000 | max(fraction>>7, 1)
	case exponent < 48: // The number is too small.
		return sign
	case exponent <= 64:
		fraction |= 0x800000
		shift := 72 - exponent
		return sign | (fraction+(1<<(shift-1)-1)+fraction>>shift&1)>>shift
	}
	exponent -= 64
	fraction = (fraction + 0x3f + fraction>>7&1) >> 7
	if fraction == 0x10000 {
		fraction = 0
		exponent++
	}
	if exponent >= 0x7f {
		return sign | 0x7f0000
	}
	return sign | exponent<<16 | fraction
}

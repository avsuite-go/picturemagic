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

// Changed: ported to Go from MagickCore/quantum-import.c, quantum-export.c and quantum-private.h in ImageMagick 7.1.2-39.

package raster

import (
	"encoding/binary"
	"math"
)

// Layout tells how a file stores samples. Each sample uses one or more full bytes.
type Layout struct {
	// Depth is the number of bits of a sample, from 1 to 32. A sample uses 1, 2 or 4 bytes.
	Depth int
	// Limit is the integer for full intensity. The value zero selects the highest integer with Depth bits.
	Limit uint64
	// Float selects floating-point samples, where 1 is full intensity. Depth must be 16 or 32.
	Float bool
	// Scale is a factor for floating-point samples with 32 bits when the program reads them. The value zero selects 1.
	Scale float64
	// LittleEndian tells that the first byte of a sample has the low bits.
	LittleEndian bool
}

// Size returns the number of bytes of a sample.
func (l Layout) Size() int {
	switch {
	case l.Depth <= 8:
		return 1
	case l.Depth <= 16:
		return 2
	default:
		return 4
	}
}

// order returns the order of the bytes.
func (l Layout) order() binary.ByteOrder {
	if l.LittleEndian {
		return binary.LittleEndian
	}
	return binary.BigEndian
}

// fromInteger returns the function that changes an integer of the file to a sample.
func (l Layout) fromInteger() func(uint32) float32 {
	if full := DepthMax(l.Depth); l.Limit == 0 || l.Limit == full {
		switch l.Depth {
		case 8:
			return func(v uint32) float32 { return From8(uint8(v)) }
		case 16:
			return func(v uint32) float32 { return From16(uint16(v)) }
		case 32:
			return From32
		}
		l.Limit = full
	}
	return func(v uint32) float32 { return FromRange(uint64(v), l.Limit) }
}

// toInteger returns the function that changes a sample to an integer of the file.
func (l Layout) toInteger() func(float32) uint32 {
	if full := DepthMax(l.Depth); l.Limit == 0 || l.Limit == full {
		switch l.Depth {
		case 8:
			return func(v float32) uint32 { return uint32(To8(v)) }
		case 16:
			return func(v float32) uint32 { return uint32(To16(v)) }
		case 32:
			return To32
		}
		l.Limit = full
	}
	return func(v float32) uint32 { return uint32(ToRange(v, l.Limit)) }
}

// Unpacker returns a function that changes the bytes of a file to samples. The function reads one sample for each element of dst.
// Use the same function for all rows of an image, because it can contain a table.
func (l Layout) Unpacker() func(dst []float32, src []byte) {
	order := l.order()
	if l.Float {
		if l.Depth == 16 {
			return func(dst []float32, src []byte) {
				for i := range dst {
					dst[i] = float32(Max * float64(fromHalf(order.Uint16(src[2*i:]))))
				}
			}
		}
		scale := float64(Max)
		if l.Scale != 0 {
			scale *= l.Scale
		}
		return func(dst []float32, src []byte) {
			for i := range dst {
				v := scale * float64(math.Float32frombits(order.Uint32(src[4*i:])))
				dst[i] = float32(max(-math.MaxFloat32, min(v, math.MaxFloat32)))
			}
		}
	}
	convert := l.fromInteger()
	switch l.Size() {
	case 1:
		var table [256]float32
		for i := range table {
			table[i] = convert(uint32(i))
		}
		return func(dst []float32, src []byte) {
			src = src[:len(dst)]
			for i, b := range src {
				dst[i] = table[b]
			}
		}
	case 2:
		return func(dst []float32, src []byte) {
			for i := range dst {
				dst[i] = convert(uint32(order.Uint16(src[2*i:])))
			}
		}
	default:
		return func(dst []float32, src []byte) {
			for i := range dst {
				dst[i] = convert(order.Uint32(src[4*i:]))
			}
		}
	}
}

// Packer returns a function that changes samples to the bytes of a file. The slice dst must have [Layout.Size] bytes for each
// sample.
func (l Layout) Packer() func(dst []byte, src []float32) {
	order := l.order()
	if l.Float {
		const scale = 1.0 / Max
		if l.Depth == 16 {
			return func(dst []byte, src []float32) {
				for i, v := range src {
					order.PutUint16(dst[2*i:], toHalf(float32(scale*float64(v))))
				}
			}
		}
		return func(dst []byte, src []float32) {
			for i, v := range src {
				order.PutUint32(dst[4*i:], math.Float32bits(float32(scale*float64(v))))
			}
		}
	}
	convert := l.toInteger()
	switch l.Size() {
	case 1:
		return func(dst []byte, src []float32) {
			for i, v := range src {
				dst[i] = byte(convert(v))
			}
		}
	case 2:
		return func(dst []byte, src []float32) {
			for i, v := range src {
				order.PutUint16(dst[2*i:], uint16(convert(v)))
			}
		}
	default:
		return func(dst []byte, src []float32) {
			for i, v := range src {
				order.PutUint32(dst[4*i:], convert(v))
			}
		}
	}
}

// fromHalf changes a floating-point number with 16 bits to one with 32 bits.
func fromHalf(half uint16) float32 {
	sign, exponent, fraction := uint32(half>>15)<<31, uint32(half>>10&0x1f), uint32(half&0x3ff)
	switch {
	case exponent == 0x1f: // Infinity or NaN.
		return math.Float32frombits(sign | 0x7f800000 | fraction<<13)
	case exponent != 0:
		return math.Float32frombits(sign | (exponent+112)<<23 | fraction<<13)
	default: // Zero, or a number too small for the usual exponents.
		v := float32(fraction) * (1.0 / (1 << 24))
		return math.Float32frombits(sign | math.Float32bits(v))
	}
}

// toHalf changes a floating-point number with 32 bits to one with 16 bits. A number that is too large gives infinity. The
// function rounds in the same way as ImageMagick, which is not always to the nearest number.
func toHalf(v float32) uint16 {
	bits := math.Float32bits(v)
	sign := uint16(bits >> 16 & 0x8000)
	exponent := int(bits>>23&0xff) - 112
	fraction := bits & 0x7fffff
	switch {
	case exponent < -10:
		return sign
	case exponent <= 0:
		fraction |= 0x800000
		shift := 14 - exponent
		fraction = (fraction + (1<<(shift-1) - 1) + fraction>>shift&1) >> shift
		return sign | uint16(fraction)
	case exponent == 0xff-112:
		if fraction == 0 {
			return sign | 0x7c00
		}
		return sign | 0x7c00 | max(uint16(fraction>>13), 1)
	}
	fraction += fraction>>13&1 + 0xfff
	if fraction&0x800000 != 0 {
		fraction = 0
		exponent++
	}
	if exponent > 30 {
		return sign | 0x7c00
	}
	return sign | uint16(exponent)<<10 | uint16(fraction>>13)
}

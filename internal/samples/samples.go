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

// Changed: ported to Go from MagickCore/quantum.c, quantum-import.c, quantum-export.c and quantum-private.h in ImageMagick 7.1.2-39.

// Package samples changes rows of samples to bytes and back, for all depths from 1 to 64 bits.
//
// The type [raster.Layout] is for samples that use full bytes. In this package, the samples of a row can also be adjacent bits.
package samples

import (
	"encoding/binary"
	"math"

	"github.com/avsuite-go/picturemagic/raster"
)

// Layout tells how a file stores the samples of a row. A new row always starts at a new byte.
type Layout struct {
	// Depth is the number of bits of a sample, from 1 to 64. For floating-point samples it is 16, 24, 32 or 64.
	Depth int
	// Float selects floating-point samples.
	Float bool
	// LittleEndian tells that the first byte of a sample has the low bits. It has no effect on integers that do not have 16, 32 or
	// 64 bits. These integers always start with the high bits.
	LittleEndian bool
	// Minimum is the number in the file for no intensity. It is only for floating-point samples with 24, 32 or 64 bits.
	Minimum float64
	// Scale is the factor from a number in the file to a sample. It is only for floating-point samples with 24, 32 or 64 bits.
	Scale float64
}

// FloatDepth returns the smallest depth for floating-point samples that is sufficient.
//
// Parameters:
//   - depth: the wanted number of bits.
func FloatDepth(depth int) int {
	for _, possible := range []int{16, 24, 32} {
		if depth <= possible {
			return possible
		}
	}
	return 64
}

// RowSize returns the number of bytes of a row.
//
// Parameters:
//   - count: the number of samples in the row.
func (l Layout) RowSize(count int) int { return (count*l.Depth + 7) / 8 }

// hasBytes tells if [raster.Layout] has this layout.
func (l Layout) hasBytes() bool {
	return l.Depth == 16 || !l.Float && (l.Depth == 8 || l.Depth == 32)
}

// bytes returns the same layout for full bytes.
func (l Layout) bytes() raster.Layout {
	return raster.Layout{Depth: l.Depth, Float: l.Float, LittleEndian: l.LittleEndian}
}

// order returns the order of the bytes.
func (l Layout) order() binary.ByteOrder {
	if l.LittleEndian {
		return binary.LittleEndian
	}
	return binary.BigEndian
}

// Unpacker returns a function that changes the bytes of a row to samples. The function reads one sample for each element of dst.
// The result for a number in the file that is not a number is 0. Use the same function for all rows of an image.
func (l Layout) Unpacker() func(dst []float32, src []byte) {
	switch {
	case l.hasBytes() && !l.Float:
		return l.bytes().Unpacker()
	case l.Float:
		return l.unpackFloats()
	case l.Depth == 64:
		order := l.order()
		return func(dst []float32, src []byte) {
			for i := range dst {
				dst[i] = raster.FromRange(order.Uint64(src[8*i:]), math.MaxUint64)
			}
		}
	}
	depth, inverse := l.Depth, 1/float64(raster.DepthMax(l.Depth))
	return func(dst []float32, src []byte) {
		left := 0 // The number of bits in src[0] that the function did not use.
		if len(dst) > 0 {
			left = 8
		}
		for i := range dst {
			value := uint64(0)
			for missing := depth; missing > 0; {
				n := min(missing, left)
				left -= n
				value = value<<n | uint64(src[0]>>left)&(1<<n-1)
				if missing -= n; left == 0 {
					src, left = src[1:], 8
				}
			}
			dst[i] = float32(raster.Max * (float64(value) * inverse))
		}
	}
}

// Packer returns a function that changes the samples of a row to bytes. The slice dst must have [Layout.RowSize] bytes.
func (l Layout) Packer() func(dst []byte, src []float32) {
	switch {
	case l.hasBytes():
		return l.bytes().Packer()
	case l.Float:
		return l.packFloats()
	case l.Depth == 64:
		order := l.order()
		return func(dst []byte, src []float32) {
			for i, v := range src {
				order.PutUint64(dst[8*i:], raster.ToRange(v, math.MaxUint64))
			}
		}
	}
	depth, limit := l.Depth, raster.DepthMax(l.Depth)
	return func(dst []byte, src []float32) {
		bits, count := byte(0), 0 // The last byte, which is not full, and the number of its bits.
		for _, v := range src {
			value := raster.ToRange(v, limit)
			for missing := depth; missing > 0; {
				n := min(missing, 8-count)
				missing -= n
				bits = bits<<n | byte(value>>missing)&(1<<n-1)
				if count += n; count == 8 {
					dst[0] = bits
					dst, bits, count = dst[1:], 0, 0
				}
			}
		}
		if count > 0 {
			dst[0] = bits << (8 - count)
		}
	}
}

// unpackFloats is [Layout.Unpacker] for floating-point samples.
func (l Layout) unpackFloats() func(dst []float32, src []byte) {
	if l.Depth == 16 {
		unpack := l.bytes().Unpacker()
		return func(dst []float32, src []byte) {
			unpack(dst, src)
			for i, v := range dst {
				dst[i] = usable(float64(v))
			}
		}
	}
	size, order := l.Depth/8, l.order()
	read := func(b []byte) float64 { return float64(math.Float32frombits(order.Uint32(b))) }
	switch l.Depth {
	case 24:
		read = func(b []byte) float64 {
			if l.LittleEndian {
				return from24(uint32(b[0]) | uint32(b[1])<<8 | uint32(b[2])<<16)
			}
			return from24(uint32(b[2]) | uint32(b[1])<<8 | uint32(b[0])<<16)
		}
	case 64:
		read = func(b []byte) float64 { return math.Float64frombits(order.Uint64(b)) }
	}
	limit := math.Inf(1)
	if l.Depth < 64 {
		limit = math.MaxFloat32
	}
	return func(dst []float32, src []byte) {
		for i := range dst {
			v := (read(src[i*size:]) - l.Minimum) * l.Scale
			dst[i] = usable(max(-limit, min(v, limit)))
		}
	}
}

// packFloats is [Layout.Packer] for floating-point samples with 24, 32 or 64 bits.
func (l Layout) packFloats() func(dst []byte, src []float32) {
	size, order, inverse := l.Depth/8, l.order(), 0.0
	if l.Scale != 0 {
		inverse = 1 / l.Scale
	}
	write := func(b []byte, v float64) { order.PutUint32(b, math.Float32bits(float32(v))) }
	switch l.Depth {
	case 24:
		write = func(b []byte, v float64) {
			bits := to24(float32(v))
			b[0], b[1], b[2] = byte(bits>>16), byte(bits>>8), byte(bits)
			if l.LittleEndian {
				b[0], b[2] = b[2], b[0]
			}
		}
	case 64:
		write = func(b []byte, v float64) { order.PutUint64(b, math.Float64bits(v)) }
	}
	low := l.Minimum
	if low == 0 && l.Depth == 24 {
		low = math.Copysign(0, -1) // Only at this depth, ImageMagick keeps the sign of a negative zero.
	}
	return func(dst []byte, src []float32) {
		for i, v := range src {
			write(dst[i*size:], float64(float64(v)*inverse)+low)
		}
	}
}

// usable returns a sample, or 0 if the value is not a number.
func usable(v float64) float32 {
	if v != v {
		return 0
	}
	return float32(v)
}

// from24 changes a floating-point number with 24 bits. The number has 1 bit for the sign, 7 bits for the exponent and 16 bits for
// the fraction.
func from24(bits uint32) float64 {
	sign, exponent, fraction := bits>>23&1<<31, bits>>16&0x7f, bits&0xffff
	switch exponent {
	case 0: // Zero, or a number too small for the usual exponents.
		v := math.Ldexp(float64(fraction), -78)
		if sign != 0 {
			return -v
		}
		return v
	case 0x7f: // Infinity or NaN.
		exponent = 0xff
	default:
		exponent += 64
	}
	return float64(math.Float32frombits(sign | exponent<<23 | fraction<<7))
}

// to24 changes a number to a floating-point number with 24 bits. A number that is too large gives infinity.
func to24(v float32) uint32 {
	bits := math.Float32bits(v)
	sign, exponent, fraction := bits>>31<<23, bits>>23&0xff, bits&0x7fffff
	// half returns the fraction without its lowest bits, rounded to the nearest even number.
	half := func(shift uint32) uint32 { return (fraction + 1<<(shift-1) - 1 + fraction>>shift&1) >> shift }
	const infinity = 0x7f0000
	switch {
	case exponent == 0xff && fraction != 0: // NaN.
		return sign | infinity | max(fraction>>7, 1)
	case exponent < 48:
		return sign
	case exponent <= 64:
		fraction |= 0x800000
		return sign | half(72-exponent)
	}
	// If the rounding makes the fraction too large, the addition increases the exponent.
	return sign | min((exponent-64)<<16+half(7), infinity)
}

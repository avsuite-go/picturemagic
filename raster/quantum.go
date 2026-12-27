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

// Changed: ported to Go from MagickCore/quantum-private.h in ImageMagick 7.1.2-39.

package raster

import "math"

// Max is the value of a sample with full intensity. A sample can be higher or lower than the range from 0 to Max.
//
// The samples are the same as in the standard build of ImageMagick: 16-bit values that are stored as floating-point numbers.
const Max = 65535

// DepthMax returns the highest integer with a number of bits.
//
// Parameters:
//   - depth: the number of bits, from 1 to 64.
func DepthMax(depth int) uint64 { return 1<<depth - 1 }

// From8 returns the sample for an integer with 8 bits.
func From8(v uint8) float32 { return 257 * float32(v) }

// From16 returns the sample for an integer with 16 bits.
func From16(v uint16) float32 { return float32(v) }

// From32 returns the sample for an integer with 32 bits.
func From32(v uint32) float32 { return float32(float64(v) / 65537) }

// FromRange returns the sample for an integer in a range.
//
// Parameters:
//   - v: the integer. If it is higher than limit, the result is [Max].
//   - limit: the integer for full intensity.
func FromRange(v, limit uint64) float32 {
	if v > limit {
		return Max
	}
	return float32(Max * (float64(v) * (1 / float64(limit))))
}

// To8 returns the integer with 8 bits that is nearest to a sample.
func To8(v float32) uint8 {
	switch scaled := v / 257; {
	case !(scaled > 0): // This includes NaN.
		return 0
	case scaled >= 255:
		return 255
	default:
		return uint8(scaled + 0.5)
	}
}

// To16 returns the integer with 16 bits that is nearest to a sample.
func To16(v float32) uint16 {
	switch {
	case !(v > 0): // This includes NaN.
		return 0
	case v >= Max:
		return Max
	default:
		return uint16(v + 0.5)
	}
}

// To32 returns the integer with 32 bits that is nearest to a sample.
func To32(v float32) uint32 {
	switch scaled := float64(65537 * float64(v)); {
	case !(scaled > 0): // This includes NaN.
		return 0
	case scaled >= math.MaxUint32:
		return math.MaxUint32
	default:
		return uint32(scaled + 0.5)
	}
}

// ToRange returns the integer in a range that is nearest to a sample.
//
// Parameters:
//   - v: the sample.
//   - limit: the integer for full intensity.
func ToRange(v float32, limit uint64) uint64 {
	switch {
	case !(v > 0): // This includes NaN.
		return 0
	case v >= Max:
		return limit
	}
	// The division prevents a fused operation, thus all processors give the same result.
	scaled := float64(limit)*float64(v)/Max + 0.5
	if scaled >= float64(limit) {
		return limit
	}
	return uint64(scaled)
}

// Sample changes the result of a calculation to a sample. The function does not limit the range. A number without a value becomes 0.
func Sample(v float64) float32 {
	if v != v {
		return 0
	}
	return float32(v)
}

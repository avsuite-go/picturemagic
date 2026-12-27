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

//go:build goexperiment.simd && (arm64 || wasm)

package vec

import "simd/archsimd"

// Float32x4 is a vector with four samples.
type Float32x4 = archsimd.Float32x4

// Float64x4 is a vector with four numbers, in two registers.
type Float64x4 struct{ low, high archsimd.Float64x2 }

// Supported tells if the processor has all instructions that the package needs.
func Supported() bool { return true }

// Broadcast returns a vector with four equal numbers.
func Broadcast(v float64) Float64x4 {
	half := archsimd.BroadcastFloat64x2(v)
	return Float64x4{half, half}
}

// Load reads four numbers.
func Load(from *[4]float64) Float64x4 {
	return Float64x4{archsimd.LoadFloat64x2Array((*[2]float64)(from[:2])), archsimd.LoadFloat64x2Array((*[2]float64)(from[2:]))}
}

// StoreArray writes the four numbers.
func (x Float64x4) StoreArray(to *[4]float64) {
	x.low.StoreArray((*[2]float64)(to[:2]))
	x.high.StoreArray((*[2]float64)(to[2:]))
}

// Add returns x + y.
func (x Float64x4) Add(y Float64x4) Float64x4 { return Float64x4{x.low.Add(y.low), x.high.Add(y.high)} }

// Mul returns x · y.
func (x Float64x4) Mul(y Float64x4) Float64x4 { return Float64x4{x.low.Mul(y.low), x.high.Mul(y.high)} }

// Finish has no effect on this processor.
func Finish() {}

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

//go:build goexperiment.simd

package vec

import "simd/archsimd"

// These types are the vectors of the processor.
type (
	Float32x4 = archsimd.Float32x4
	Float64x4 = archsimd.Float64x4
)

// Supported tells if the processor has all instructions that the package needs.
func Supported() bool { return archsimd.X86.AVX2() }

// Broadcast returns a vector with four equal numbers.
func Broadcast(v float64) Float64x4 { return archsimd.BroadcastFloat64x4(v) }

// Load reads four numbers.
func Load(from *[4]float64) Float64x4 { return archsimd.LoadFloat64x4Array(from) }

// LoadSamples reads four samples and changes them to float64.
func LoadSamples(from *[4]float32) Float64x4 {
	return archsimd.LoadFloat32x4Array(from).ConvertToFloat64()
}

// Finish prepares the processor for the usual operations. Call it at the end of each function that uses vectors. Without it, the
// operations after the function can be very slow.
func Finish() { archsimd.ClearAVXUpperBits() }

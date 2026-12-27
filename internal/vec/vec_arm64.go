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

// LoadSamples reads four samples and changes them to float64.
func LoadSamples(from *[4]float32) Float64x4 {
	v := archsimd.LoadFloat32x4Array(from)
	return Float64x4{v.ConvertLo2ToFloat64(), v.HiToLo().ConvertLo2ToFloat64()}
}

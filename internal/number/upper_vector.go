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

package number

import "github.com/avsuite-go/kernels/base/vec"

// ClearUpperHalves makes the scalar calculations after it fast again. Call it immediately before a calculation in a loop that uses
// fused operations. These are [math.FMA], [math.Exp], and the functions that use them, such as [math.Pow].
//
// Go interrupts a goroutine that calculates for more than 10 ms. In a build with vector code, Go 1.27 then writes all bits of the
// vector registers, also if the upper halves were empty. On processors from Intel, each change between a fused operation and
// a usual operation is then very slow, until the program clears the upper halves. One call needs approximately 1.5 ns.
func ClearUpperHalves() {
	if vec.HasAVX() {
		vec.ClearUpperHalves()
	}
}

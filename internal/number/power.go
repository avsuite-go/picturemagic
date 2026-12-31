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

package number

import "math"

// Pow returns x to the power y. The result is the same as that of [math.Pow], but refer to [ClearUpperHalves].
func Pow(x, y float64) float64 {
	ClearUpperHalves()
	return math.Pow(x, y)
}

// QuickExp returns the power of e. The result is the same as that of [math.Exp], but refer to [ClearUpperHalves]. [Exp] is more
// accurate and slower.
func QuickExp(x float64) float64 {
	ClearUpperHalves()
	return math.Exp(x)
}

// Tanh returns the hyperbolic tangent. The result is the same as that of [math.Tanh], but refer to [ClearUpperHalves].
func Tanh(x float64) float64 {
	ClearUpperHalves()
	return math.Tanh(x)
}

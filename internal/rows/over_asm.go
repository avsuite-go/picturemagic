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

//go:build !purego && (amd64 || arm64)

package rows

import "github.com/avsuite-go/picturemagic/internal/kernel"

// init adds the versions in assembly.
func init() {
	Over.Add(kernel.Assembly, overAssembly, hasAssembly)
	OverSolid.Add(kernel.Assembly, overSolidAssembly, hasAssembly)
}

// overPixels is [Over] for one or more pixels.
//
// Parameters:
//   - n: the number of pixels.
//
//go:noescape
func overPixels(canvas, top *float32, n int)

// overSolidPixels is [OverSolid] for one or more pixels. It reads one sample after the last pixel of the canvas.
//
// Parameters: refer to overPixels.
//
//go:noescape
func overSolidPixels(canvas, top *float32, n int)

// overAssembly is the version of [Over] in assembly.
func overAssembly(canvas, top []float32) {
	if n := min(len(canvas), len(top)) / 4; n > 0 {
		overPixels(&canvas[0], &top[0], n)
	}
}

// overSolidAssembly is the version of [OverSolid] in assembly.
func overSolidAssembly(canvas, top []float32) {
	n := min(max(len(canvas)-1, 0)/3, len(top)/4)
	if n > 0 {
		overSolidPixels(&canvas[0], &top[0], n)
	}
	overSolid(canvas[n*3:], top[n*4:])
}

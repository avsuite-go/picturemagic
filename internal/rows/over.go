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

package rows

import (
	"github.com/avsuite-go/picturemagic/internal/kernel"
	"github.com/avsuite-go/picturemagic/internal/number"
)

// maximum is the sample for full intensity.
const maximum = 65535

// These functions put pixels on top of other pixels. The pixels on top have the samples red, green, blue and alpha. The results are
// in the range from 0 to 65535.
var (
	// Over is for a canvas with the samples red, green, blue and alpha.
	Over = kernel.New(over)
	// OverSolid is for a canvas with the samples red, green and blue.
	OverSolid = kernel.New(overSolid)
)

// over is the plain version of [Over].
func over(canvas, top []float32) {
	for ; len(canvas) >= 4 && len(top) >= 4; canvas, top = canvas[4:], top[4:] {
		cover := overColor((*[3]float32)(canvas), (*[4]float32)(top), float64(Unit*float64(canvas[3])))
		canvas[3] = limit(maximum * cover)
	}
}

// overSolid is the plain version of [OverSolid].
func overSolid(canvas, top []float32) {
	for ; len(canvas) >= 3 && len(top) >= 4; canvas, top = canvas[3:], top[4:] {
		overColor((*[3]float32)(canvas), (*[4]float32)(top), 1)
	}
}

// overColor puts a pixel on top of a color.
//
// Parameters:
//   - color: the color. The function changes it.
//   - top: the pixel.
//   - alpha: the alpha value of the color, in the range from 0 to 1.
//
// It returns the alpha value of the result.
func overColor(color *[3]float32, top *[4]float32, alpha float64) float64 {
	topAlpha := float64(Unit * float64(top[3])) // The conversions prevent fused operations.
	cover := topAlpha + alpha - float64(topAlpha*alpha)
	gain := maximum * number.Reciprocal(cover)
	front, back, visible := Unit*topAlpha, Unit*alpha, 1-topAlpha
	for i, v := range color {
		color[i] = limit(gain * (float64(front*float64(top[i])) + float64(back*float64(v)*visible)))
	}
	return cover
}

// limit returns the nearest sample in the range from 0 to 65535.
func limit(v float64) float32 {
	switch {
	case v < 0:
		return 0
	case v >= maximum:
		return maximum
	}
	return float32(v)
}

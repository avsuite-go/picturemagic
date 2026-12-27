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

// Changed: ported to Go from GrayscaleImage in MagickCore/enhance.c in ImageMagick 7.1.2-39.

package colors

import (
	"math"

	"github.com/avsuite-go/picturemagic/raster"
)

// transfer returns the function that changes a sample to the light that a method needs. For most color spaces, it does nothing.
//
// Parameters:
//   - method: the calculation of the brightness.
//   - screen, linear: the samples are those of SRGB, or they have linear light.
func transfer(method raster.Intensity, screen, linear bool) func(float64) float64 {
	switch weighted := method.Weighted(); {
	case weighted && screen && method.Linear():
		return Decode
	case weighted && linear && !method.Linear():
		return Encode
	}
	return func(v float64) float64 { return v }
}

// brightness calculates the brightness of a color. A gray color can give a result that is a little different from its samples.
//
// Parameters:
//   - method: the calculation.
//   - p: the color after [transfer].
func brightness(method raster.Intensity, p pixel) float64 {
	squares := func() float64 { return float64(p.x*p.x) + float64(p.y*p.y) + float64(p.z*p.z) }
	switch method {
	case raster.Average:
		return (p.x + p.y + p.z) / 3
	case raster.Brightness:
		return max(p.x, p.y, p.z)
	case raster.Lightness:
		return (min(p.x, p.y, p.z) + max(p.x, p.y, p.z)) / 2
	case raster.MeanSquare:
		return squares() / (3 * raster.Max)
	case raster.RootMeanSquare:
		return math.Sqrt(squares()) / math.Sqrt(3)
	case raster.Rec601Luma, raster.Rec601Luminance:
		return luma601(p)
	}
	return lumaSum(p).x
}

// Meter returns a function that calculates the brightness of a pixel from its samples.
//
// Parameters:
//   - m: an image with the channels and the color space of the pixels.
func (i Intensity) Meter(m *raster.Image) func(samples []float32) float64 {
	if i == IntensityUnknown || i == Rec709Luma || len(m.Channels()) == 1 {
		return intensity(m)
	}
	r, g, b := m.ColorOffsets()
	return func(samples []float32) float64 {
		return i.of(pixel{x: float64(samples[r]), y: float64(samples[g]), z: float64(samples[b])}, m.Space)
	}
}

// Grayscale changes a color image to a gray image. The result has the color space GRAY, or LinearGRAY for the methods with the name
// Luminance. The function does not convert the other color spaces to SRGB.
//
// Parameters:
//   - m: the image. It does not change.
//   - method: the calculation of the gray samples.
func Grayscale(m *raster.Image, method raster.Intensity) (*raster.Image, error) {
	result, err := copyDirect(m)
	if err != nil {
		return nil, err
	}
	r, g, b := result.ColorOffsets()
	light := transfer(method, m.Space == raster.SRGB, m.Space == raster.RGB)
	eachPixel(result, func(p []float32) {
		color := pixel{x: float64(p[r]), y: float64(p[g]), z: float64(p[b])}.each(light)
		switch v := brightness(method, color); {
		case method == raster.MeanSquare: // Only here, the C program does not divide by the maximum.
			p[r] = float32(store(raster.Max * v))
		case !method.Weighted() || color.x != color.y || color.y != color.z:
			p[r] = float32(store(v))
		default:
			p[r] = float32(store(color.x))
		}
	})
	space := raster.GRAY
	if method.Linear() {
		space = raster.LinearGRAY
	}
	if result.Has(raster.Alpha) {
		result, err = result.Arrange(space, raster.Alpha)
	} else {
		result, err = result.Arrange(space)
	}
	if err == nil {
		result.Type, result.Intensity = raster.Grayscale, method
	}
	return result, err
}

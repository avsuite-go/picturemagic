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
	"strings"

	"github.com/avsuite-go/picturemagic/raster"
)

// Intensity is a method to calculate the brightness of a color.
type Intensity uint8

// These are the values of [Intensity]. The methods with the name Luma use the samples of SRGB, and those with the name Luminance use
// linear light.
const (
	IntensityUnknown Intensity = iota // The same as Rec709Luma.
	Average                           // The mean of the three components.
	Brightness                        // The largest component.
	Lightness                         // The mean of the largest and the smallest component.
	MeanSquare                        // The mean of the squares. Most results are more than [raster.Max].
	Rec601Luma                        // The factors of ITU-R BT.601.
	Rec601Luminance                   // The factors of ITU-R BT.601.
	Rec709Luma                        // The factors of ITU-R BT.709.
	Rec709Luminance                   // The factors of ITU-R BT.709.
	RootMeanSquare                    // The square root of the mean of the squares.
)

// intensities has the names that ImageMagick uses.
var intensities = []string{
	"Undefined", "Average", "Brightness", "Lightness", "MS", "Rec601Luma", "Rec601Luminance", "Rec709Luma", "Rec709Luminance", "RMS",
}

// String returns the name that ImageMagick uses.
func (i Intensity) String() string { return intensities[min(int(i), len(intensities)-1)] }

// ParseIntensity returns the method with a name. The second result tells if the name is known. The function ignores the case of the
// letters.
func ParseIntensity(text string) (Intensity, bool) {
	if strings.EqualFold(text, "mean") {
		return Average, true
	}
	return find[Intensity](intensities, text)
}

// luminance tells if the method uses linear light.
func (i Intensity) luminance() bool { return i == Rec601Luminance || i == Rec709Luminance }

// of calculates the brightness of a color.
//
// Parameters:
//   - p: the color.
//   - space: the color space of the color.
func (i Intensity) of(p pixel, space raster.Colorspace) float64 {
	squares := func() float64 { return float64(p.x*p.x) + float64(p.y*p.y) + float64(p.z*p.z) }
	switch i {
	case Average:
		return (p.x + p.y + p.z) / 3
	case Brightness:
		return max(p.x, p.y, p.z)
	case Lightness:
		return (min(p.x, p.y, p.z) + max(p.x, p.y, p.z)) / 2
	case MeanSquare:
		return squares() / 3
	case RootMeanSquare:
		return math.Sqrt(squares()) / math.Sqrt(3)
	}
	switch {
	case i.luminance() && space == raster.SRGB:
		p = p.each(Decode)
	case !i.luminance() && space == raster.RGB:
		p = p.each(Encode)
	}
	switch i {
	case Rec601Luma, Rec601Luminance:
		if p.x == p.y && p.y == p.z {
			return p.x
		}
		return luma601(p)
	}
	return luma(p).x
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
func Grayscale(m *raster.Image, method Intensity) (*raster.Image, error) {
	result, err := copyDirect(m)
	if err != nil {
		return nil, err
	}
	r, g, b := result.ColorOffsets()
	eachPixel(result, func(p []float32) {
		p[r] = float32(store(method.of(pixel{x: float64(p[r]), y: float64(p[g]), z: float64(p[b])}, m.Space)))
	})
	space := raster.GRAY
	if method.luminance() {
		space = raster.LinearGRAY
	}
	if result.Has(raster.Alpha) {
		result, err = result.Arrange(space, raster.Alpha)
	} else {
		result, err = result.Arrange(space)
	}
	if err == nil {
		result.Type = raster.Grayscale
	}
	return result, err
}

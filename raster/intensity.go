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

// Changed: ported to Go from MagickCore/pixel.c and option.c in ImageMagick 7.1.2-39.

package raster

import (
	"slices"
	"strings"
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
	MeanSquare                        // The mean of the squares. Most results are more than [Max].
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
	i := slices.IndexFunc(intensities, func(name string) bool { return strings.EqualFold(name, text) })
	return Intensity(max(i, 0)), i >= 0
}

// Linear tells if the method uses linear light.
func (i Intensity) Linear() bool { return i == Rec601Luminance || i == Rec709Luminance }

// Weighted tells if the method uses a factor for each component.
func (i Intensity) Weighted() bool {
	return i == IntensityUnknown || i >= Rec601Luma && i <= Rec709Luminance
}

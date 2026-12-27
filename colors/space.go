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

// Changed: ported to Go from ConvertRGBToGeneric and ConvertGenericToRGB in MagickCore/colorspace.c in ImageMagick 7.1.2-39.

package colors

import (
	"strconv"

	"github.com/avsuite-go/picturemagic/raster"
)

// Space changes single colors between SRGB and a different color space. Use it for calculations with a hue or a luma. For a full
// image, use [Convert].
type Space struct{ model }

// NewSpace returns a [Space]. The color spaces without a calculation for single colors, such as CMYK and Log, operate as SRGB. This is
// the same as in ImageMagick.
//
// Parameters:
//   - space: the color space.
//   - luminance: the brightness of white for Jzazbz. The value 0 is the same as 10000.
//   - o: the settings.
func NewSpace(space raster.Colorspace, luminance float64, o Options) Space {
	switch space {
	case raster.SRGB, raster.Transparent, raster.GRAY, raster.LinearGRAY, raster.RGB, raster.SCRGB, raster.CMYK, raster.Log,
		raster.OHTA, raster.YCC, raster.Rec601YCbCr, raster.Rec709YCbCr:
		same := func(p pixel) pixel { return p }
		return Space{model{same, same}}
	}
	var data raster.Metadata
	if luminance != 0 {
		data.Properties.Set("white-luminance", strconv.FormatFloat(luminance, 'g', -1, 64))
	}
	return Space{newModel(space, &data, o)}
}

// Encode returns the components of a color. Most of them are from 0 to 1.
//
// Parameters:
//   - red, green, blue: the samples of the color in SRGB.
func (s Space) Encode(red, green, blue float64) [3]float64 {
	p := s.encode(pixel{x: red, y: green, z: blue}).times(scale)
	return [3]float64{p.x, p.y, p.z}
}

// Decode returns the samples of red, green and blue in SRGB.
//
// Parameters:
//   - c: the components from [Space.Encode].
func (s Space) Decode(c [3]float64) [3]float64 {
	p := s.decode(pixel{x: c[0], y: c[1], z: c[2]}.times(raster.Max))
	return [3]float64{p.x, p.y, p.z}
}

// Intensity returns the function that calculates the brightness of a color from its samples of red, green and blue.
//
// Parameters:
//   - method: the calculation.
//   - space: the color space of the samples.
func Intensity(method raster.Intensity, space raster.Colorspace) func(red, green, blue float64) float64 {
	screen := space == raster.SRGB || space == raster.GRAY
	linear := space == raster.RGB || space == raster.LinearGRAY
	light := transfer(method, screen, linear)
	return func(red, green, blue float64) float64 {
		return brightness(method, pixel{x: red, y: green, z: blue}.each(light))
	}
}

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

// Changed: ported to Go from MagickCore/colorspace.h and MagickCore/option.c in ImageMagick 7.1.2-39.

package raster

import "strings"

// Colorspace tells which colors the components of a pixel give.
type Colorspace uint8

// These are the values of [Colorspace].
const (
	SRGB        Colorspace = iota // The usual colors of a screen.
	GRAY                          // One component with the same curve as SRGB.
	RGB                           // The primary colors of SRGB, with linear light.
	LinearGRAY                    // One component with linear light.
	CMYK                          // The inks of a printer.
	SCRGB                         // The same samples as RGB.
	Transparent                   // The same samples as SRGB.
	Adobe98
	DisplayP3
	ProPhoto
	CMY
	HCL  // Hue, chroma and luma.
	HCLp // HCL that keeps the luma of colors outside of SRGB.
	HSB  // Hue, saturation and brightness.
	HSI  // Hue, saturation and intensity.
	HSL  // Hue, saturation and lightness.
	HSV  // The same colors as HSB, with a different calculation.
	HWB  // Hue, whiteness and blackness.
	XYZ
	XyY
	Lab
	LCH   // The same samples as LCHab.
	LCHab // Lab with chroma and hue.
	Luv
	LCHuv // Luv with chroma and hue.
	LMS
	CAT02LMS // The same samples as LMS.
	Jzazbz
	Oklab
	Oklch // Oklab with chroma and hue.
	Log   // The densities of a film.
	OHTA
	YCC   // The colors of Photo CD.
	YCbCr // The same samples as YPbPr.
	Rec601YCbCr
	Rec709YCbCr
	YPbPr
	YDbDr
	YIQ
	YUV
	colorspaceCount
)

// colorspaces has the names that ImageMagick uses.
var colorspaces = [colorspaceCount]string{
	SRGB:        "sRGB",
	GRAY:        "Gray",
	RGB:         "RGB",
	LinearGRAY:  "LinearGray",
	CMYK:        "CMYK",
	SCRGB:       "scRGB",
	Transparent: "Transparent",
	Adobe98:     "Adobe98",
	DisplayP3:   "DisplayP3",
	ProPhoto:    "ProPhoto",
	CMY:         "CMY",
	HCL:         "HCL",
	HCLp:        "HCLp",
	HSB:         "HSB",
	HSI:         "HSI",
	HSL:         "HSL",
	HSV:         "HSV",
	HWB:         "HWB",
	XYZ:         "XYZ",
	XyY:         "xyY",
	Lab:         "CIELab",
	LCH:         "LCH",
	LCHab:       "LCHab",
	Luv:         "Luv",
	LCHuv:       "LCHuv",
	LMS:         "LMS",
	CAT02LMS:    "CAT02LMS",
	Jzazbz:      "Jzazbz",
	Oklab:       "Oklab",
	Oklch:       "Oklch",
	Log:         "Log",
	OHTA:        "OHTA",
	YCC:         "YCC",
	YCbCr:       "YCbCr",
	Rec601YCbCr: "Rec601YCbCr",
	Rec709YCbCr: "Rec709YCbCr",
	YPbPr:       "YPbPr",
	YDbDr:       "YDbDr",
	YIQ:         "YIQ",
	YUV:         "YUV",
}

// These are the channels of the colors.
var (
	grayChannels  = []Channel{Gray}
	colorChannels = []Channel{Red, Green, Blue}
	inkChannels   = []Channel{Red, Green, Blue, Black}
)

// String returns the name that ImageMagick uses.
func (c Colorspace) String() string { return name(c, colorspaces[:]...) }

// ParseColorspace returns the color space with a name. The second result tells if the name is known. The function ignores the case
// of the letters.
func ParseColorspace(text string) (Colorspace, bool) {
	if strings.EqualFold(text, "Lab") {
		return Lab, true
	}
	return parse[Colorspace](text, colorspaces[:])
}

// Channels returns the channels of the colors, in the order that they have in a pixel. Do not change the result.
func (c Colorspace) Channels() []Channel {
	switch {
	case c.IsGray():
		return grayChannels
	case c == CMYK:
		return inkChannels
	default:
		return colorChannels
	}
}

// IsGray tells if the color space has only one component.
func (c Colorspace) IsGray() bool { return c == GRAY || c == LinearGRAY }

// IsHue tells if the first channel is an angle, in the opinion of ImageMagick. The spaces HWB and LCH also have an angle.
func (c Colorspace) IsHue() bool {
	return c == HCL || c == HCLp || c == HSB || c == HSI || c == HSL || c == HSV
}

// IsSRGBCompatible tells if the components are red, green and blue, or gray. Equal components are then a gray color.
func (c Colorspace) IsSRGBCompatible() bool {
	switch c {
	case SRGB, GRAY, RGB, LinearGRAY, SCRGB, Transparent, Adobe98, DisplayP3, ProPhoto:
		return true
	default:
		return false
	}
}

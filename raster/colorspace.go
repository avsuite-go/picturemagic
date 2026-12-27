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

// Colorspace tells which colors the components of a pixel give.
type Colorspace uint8

// These are the color spaces that the port supports.
const (
	SRGB       Colorspace = iota // The usual colors of a screen.
	GRAY                         // One component with the same curve as SRGB.
	RGB                          // The primary colors of SRGB, with linear light.
	LinearGRAY                   // One component with linear light.
	CMYK
	colorspaceCount
)

// colorspaces has the properties of each color space.
var colorspaces = [colorspaceCount]struct {
	name     string
	channels []Channel
}{
	SRGB:       {"sRGB", []Channel{Red, Green, Blue}},
	GRAY:       {"Gray", []Channel{Gray}},
	RGB:        {"RGB", []Channel{Red, Green, Blue}},
	LinearGRAY: {"LinearGray", []Channel{Gray}},
	CMYK:       {"CMYK", []Channel{Red, Green, Blue, Black}},
}

// String returns the name that ImageMagick uses.
func (c Colorspace) String() string { return colorspaces[c].name }

// Channels returns the color channels. The caller must not change the result.
func (c Colorspace) Channels() []Channel { return colorspaces[c].channels }

// IsSRGBCompatible tells if the values of the pixels are correct for a screen without a conversion.
func (c Colorspace) IsSRGBCompatible() bool { return c == SRGB || c == GRAY }

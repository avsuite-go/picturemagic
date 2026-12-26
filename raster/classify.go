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

// Changed: ported to Go from MagickCore/pixel-accessor.h and MagickCore/attribute.c in ImageMagick 7.1.2-39.

package raster

import "math"

const epsilon = 1e-12 // Values with a smaller difference are equal.

// Luma returns the brightness of a color, with the weights of Rec. 709.
func Luma(red, green, blue float32) float64 {
	if red == green && green == blue {
		return float64(red)
	}
	// The conversions prevent fused operations, which give a different result on some processors.
	return float64(float64(0.212656*float64(red))+float64(0.715158*float64(green))) + float64(0.072186*float64(blue))
}

// IsGrayColor tells if the components of a color are equal.
func IsGrayColor(red, green, blue float32) bool {
	return math.Abs(float64(red)-float64(green)) < epsilon && math.Abs(float64(green)-float64(blue)) < epsilon
}

// GrayType returns the type of an image if all its pixels are gray, or [TypeUnknown] if a pixel has a color.
//
// If [Image.Type] is a gray type, the function returns it and does not examine the pixels.
func (m *Image) GrayType() Type {
	if m.Type.IsGray() {
		return m.Type
	}
	if !m.Space.IsSRGBCompatible() {
		return TypeUnknown
	}
	result, n := Bilevel, len(m.channels)
	r, g, b := m.ColorOffsets()
	for p := m.Pix; len(p) >= n; p = p[n:] {
		if !IsGrayColor(p[r], p[g], p[b]) {
			return TypeUnknown
		}
		if math.Abs(float64(p[r])) >= epsilon && math.Abs(float64(p[r])-Max) >= epsilon {
			result = Grayscale
		}
	}
	if result == Grayscale && m.Has(Alpha) {
		result = GrayscaleAlpha
	}
	return result
}

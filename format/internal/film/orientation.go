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

// Changed: ported to Go from coders/dpx.c in ImageMagick 7.1.2-39.

package film

import (
	"slices"

	"github.com/avsuite-go/picturemagic/raster"
)

// orientations has the orientation for each number in a file.
var orientations = []raster.Orientation{
	raster.TopLeft, raster.TopRight, raster.BottomLeft, raster.BottomRight,
	raster.LeftTop, raster.RightTop, raster.LeftBottom, raster.RightBottom,
}

// Orientation returns the orientation for a number in a file. The result for numbers without a meaning is TopLeft.
//
// Parameters:
//   - v: the number.
func Orientation(v int) raster.Orientation {
	if v < 0 || v >= len(orientations) {
		return raster.TopLeft
	}
	return orientations[v]
}

// OrientationNumber returns the number for an orientation. The result for an unknown orientation is 0, which is TopLeft.
func OrientationNumber(o raster.Orientation) int { return max(slices.Index(orientations, o), 0) }

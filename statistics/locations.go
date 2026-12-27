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

// Changed: ported to Go from GetLocationStatistics and PrintChannelLocations in MagickCore/identify.c in ImageMagick 7.1.2-39.

package statistics

import (
	"image"
	"math"

	"github.com/avsuite-go/picturemagic/raster"
)

// Locations returns the highest or the lowest sample of a channel, and the pixels that have it.
//
// Parameters:
//   - m: the image.
//   - channel: the position of the channel in a pixel.
//   - lowest: selects the lowest sample.
//   - tolerance: the pixels with a smaller difference than this are also in the result.
//   - limit: the maximum number of the pixels. The value 0 selects all.
func Locations(m *raster.Image, channel int, lowest bool, tolerance float64, limit int) (float64, []image.Point) {
	step := len(m.Channels())
	target := float64(m.Pix[channel])
	for i := channel; i < len(m.Pix); i += step {
		if v := float64(m.Pix[i]); lowest && v < target || !lowest && v > target {
			target = v
		}
	}
	var points []image.Point
	for i := channel; i < len(m.Pix); i += step {
		if math.Abs(float64(m.Pix[i])-target) < tolerance {
			if limit > 0 && len(points) >= limit {
				break
			}
			points = append(points, image.Pt(i/step%m.Width(), i/step/m.Width()))
		}
	}
	return target, points
}

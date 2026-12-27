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

// Changed: ported to Go from MagickCore/composite-private.h in ImageMagick 7.1.2-39.

package gradient

import (
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/raster"
)

// Color is a color with more precision than [raster.Color]. The channels from [raster.Red] to [raster.Alpha] are the indexes.
type Color [raster.Alpha + 1]float64

// NewColor returns the same color with more precision.
func NewColor(c raster.Color) Color {
	return Color{float64(c.Red), float64(c.Green), float64(c.Blue), float64(c.Black), float64(c.Alpha)}
}

// unit changes a sample to the range from 0 to 1.
const unit = 1.0 / raster.Max

// limit returns the nearest number in the range from 0 to 1. The result for NaN is 0.
func limit(v float64) float64 {
	if v > 0 {
		return min(v, 1)
	}
	return 0
}

// mixture has the factors to put a color over another color.
type mixture struct{ top, below, cover, factor float64 }

// newMixture calculates the factors.
//
// Parameters:
//   - top, below: the alpha values of the two colors.
func newMixture(top, below float64) mixture {
	top, below = unit*top, unit*below
	cover := top + below - float64(top*below)
	return mixture{top, below, cover, number.Reciprocal(cover)}
}

// apply returns one component of the result.
//
// Parameters:
//   - top, below: the component of the two colors.
func (m *mixture) apply(top, below float64) float64 {
	return m.factor * (float64(m.top*top) + float64(m.below*below*(1-m.top)))
}

// alpha returns the alpha value of the result.
func (m *mixture) alpha() float64 { return raster.Max * limit(m.cover) }

// Over puts a color over a pixel.
//
// Parameters:
//   - pixel: the samples of the pixel. They change.
//   - channels: the channels of the pixel. Refer to [raster.Image.Channels].
//   - color: the color. The function does not use its alpha value.
//   - alpha: the alpha value of the color.
//   - below: the alpha value of the pixel. It is [raster.Max] for an image without an alpha channel.
func Over(pixel []float32, channels []raster.Channel, color *Color, alpha, below float64) {
	mix := newMixture(alpha, below)
	for i, c := range channels {
		switch {
		case c < raster.Alpha:
			pixel[i] = float32(mix.apply(color[c], float64(pixel[i])))
		case c == raster.Alpha:
			pixel[i] = float32(mix.alpha())
		}
	}
}

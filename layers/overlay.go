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

// Changed: ported to Go from MagickCore/layer.c and MagickCore/composite.c in ImageMagick 7.1.2-39.

package layers

import (
	"math"

	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
)

// scale changes a sample to the range from 0 to 1.
const scale = 1.0 / raster.Max

// overlay puts one image on another image. The pixels of the canvas outside of the image do not change.
//
// A canvas without alpha stays opaque.
//
// Parameters:
//   - canvas: the image that changes. It must not have a palette.
//   - m: the image on top. It does not change. As in ImageMagick, its samples do not get the color space of the canvas,
//     and a gray canvas gets the samples of red.
//   - blend: mix the colors where the image is not opaque. Without it, the pixels replace those of the canvas.
func overlay(canvas, m *raster.Image, blend bool) {
	x, y := m.Page.X, m.Page.Y
	b := visible(canvas, m)
	if b.empty() {
		return
	}
	mix := replacePixel
	if blend && m.Has(raster.Alpha) {
		mix = blendPixel
	} else if b.width() < m.Width() || b.height() < m.Height() {
		mix = premultiplyPixel // ImageMagick has a different rule if the image is not fully on the canvas.
	}
	red, green, blue := m.ColorOffsets()
	from := make([]int, len(canvas.Channels())) // The position of each channel of the canvas in a pixel of the image.
	for i, c := range canvas.Channels() {
		switch c {
		case raster.Red:
			from[i] = red
		case raster.Green:
			from[i] = green
		case raster.Blue:
			from[i] = blue
		default:
			from[i] = m.Offset(c)
		}
	}
	alpha, step, size := canvas.Offset(raster.Alpha), len(canvas.Channels()), len(m.Channels())
	parallel.Rows(b.height(), func(row, end int) {
		pixel := make([]float32, step)
		for ; row < end; row++ {
			dst := canvas.Row(b.top + row)[b.left*step : b.right*step]
			src := m.Row(b.top + row - y)[(b.left-x)*size:]
			for ; len(dst) > 0; dst, src = dst[step:], src[size:] {
				opacity := float32(raster.Max)
				for i, offset := range from {
					if offset >= 0 {
						pixel[i] = src[offset]
					}
				}
				if offset := m.Offset(raster.Alpha); offset >= 0 {
					opacity = src[offset]
				}
				mix(dst[:step], pixel, alpha, opacity)
			}
		}
	})
}

// replacePixel copies a pixel.
//
// Parameters:
//   - dst: the pixel of the canvas.
//   - src: the pixel of the image, with the channels of the canvas. The value of alpha is not important.
//   - alpha: the position of alpha in the pixels, or a negative number.
//   - opacity: the alpha value of the image.
func replacePixel(dst, src []float32, alpha int, opacity float32) {
	copy(dst, src)
	if alpha >= 0 {
		dst[alpha] = opacity
	}
}

// premultiplyPixel replaces a pixel, and multiplies the colors by the alpha value. For the parameters, refer to [replacePixel].
func premultiplyPixel(dst, src []float32, alpha int, opacity float32) {
	a := float64(opacity) * scale
	for i, v := range src {
		dst[i] = clamp(raster.Max * (scale * a * float64(v)))
	}
	if alpha >= 0 {
		dst[alpha] = clamp(raster.Max * a)
	}
}

// blendPixel puts a pixel that is possibly not opaque on the canvas. For the parameters, refer to [replacePixel].
func blendPixel(dst, src []float32, alpha int, opacity float32) {
	above, below := float64(opacity)*scale, 1.0
	if alpha >= 0 {
		below = float64(dst[alpha]) * scale
	}
	result := above + below - float64(above*below)
	factor := raster.Max * reciprocal(result)
	for i, v := range src {
		dst[i] = clamp(factor * (float64(scale*above*float64(v)) +
			float64(float64(scale*below*float64(dst[i]))*(1-above))))
	}
	if alpha >= 0 {
		dst[alpha] = clamp(raster.Max * result)
	}
}

// reciprocal returns 1/v. The result is not larger than 1e12.
//
// Parameters:
//   - v: the number.
func reciprocal(v float64) float64 {
	return math.Copysign(1/max(math.Abs(v), 1e-12), v)
}

// clamp returns the nearest sample in the usual range.
func clamp(v float64) float32 { return float32(max(0, min(v, raster.Max))) }

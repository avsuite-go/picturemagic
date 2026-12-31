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

// Changed: ported to Go from MagickCore/pixel.c in ImageMagick 7.1.2-39.

package raster

import "math"

// Matcher tells if the pixels of an image are almost equal to a color.
type Matcher struct {
	target                         [4]float64 // Red, green, blue and black.
	targetAlpha                    float64
	limit                          float64 // The largest permitted square of the distance.
	hue                            bool    // The first component is an angle.
	red, green, blue, black, alpha int     // The positions of the channels in a pixel.
}

// NewMatcher makes a [Matcher] for the pixels of an image.
//
// Parameters:
//   - m: the image. The result is also correct for other images with the same channels.
//   - target: the color, in the color space of the image. Set its alpha to [Max] for an opaque color.
//   - fuzz, targetFuzz: the permitted distances of the image and of the color, from 0 to [Max]. The function adds their squares.
func NewMatcher(m *Image, target Color, fuzz, targetFuzz float64) Matcher {
	k := Matcher{black: m.Offset(Black), alpha: m.Offset(Alpha), targetAlpha: float64(target.Alpha), hue: m.Space.IsHue()}
	k.limit = float64(fuzz*fuzz) + float64(targetFuzz*targetFuzz)
	k.red, k.green, k.blue = m.ColorOffsets()
	k.target = [4]float64{float64(target.Red), float64(target.Green), float64(target.Blue), float64(target.Black)}
	return k
}

// isFar tells if the square of a distance is larger than the limit. NaN is always too far.
func isFar(distance, limit float64) bool {
	if limit <= 0 {
		limit = epsilon
	}
	return !(distance <= limit*(1+epsilon))
}

// Match tells if a pixel is almost equal to the color. All colors that are fully transparent are equal.
//
// Parameters:
//   - p: the samples of the pixel. The slice can have more samples after them.
func (k *Matcher) Match(p []float32) bool {
	const unit = 1.0 / Max
	scale, distance, limit := 1.0, 0.0, k.limit
	if k.alpha >= 0 || k.targetAlpha != Max {
		alpha := float64(Max)
		if k.alpha >= 0 {
			alpha = float64(p[k.alpha])
		}
		d := alpha - k.targetAlpha
		if distance = d * d; isFar(distance, limit) {
			return false
		}
		// A color has less effect if its pixel is almost transparent.
		if scale = unit * alpha * (unit * k.targetAlpha); scale <= epsilon {
			return true
		}
	}
	if k.black >= 0 {
		black := float64(p[k.black])
		d := black - k.target[3]
		if distance += float64(d * d * scale); isFar(distance, limit) {
			return false
		}
		scale *= unit * (Max - black)
		scale *= unit * (Max - k.target[3])
	}
	distance *= 3
	limit *= 3
	for i, offset := range [...]int{k.red, k.green, k.blue} {
		d := float64(p[offset]) - k.target[i]
		if i == 0 && k.hue { // The C program subtracts the full circle also from a negative distance.
			if math.Abs(d) > Max/2.0 {
				d -= Max
			}
			d *= 2
		}
		if distance += float64(d * d * scale); isFar(distance, limit) {
			return false
		}
	}
	return true
}

// ColorAt returns the color of a pixel. A channel that the image does not have is 0, but alpha is then [Max].
//
// Parameters:
//   - x, y: the position of the pixel.
func (m *Image) ColorAt(x, y int) Color {
	p := m.Row(y)[x*len(m.channels):]
	r, g, b := m.ColorOffsets()
	c := Color{Red: p[r], Green: p[g], Blue: p[b], Alpha: Max}
	if m.Has(Black) {
		c.Black = p[m.Offset(Black)]
	}
	if m.Has(Alpha) {
		c.Alpha = p[m.Offset(Alpha)]
	}
	return c
}

// IsGray tells if the red, green and blue components are equal.
func (c Color) IsGray() bool { return IsGrayColor(c.Red, c.Green, c.Blue) }

// Channel returns one component. The gray component is the red component.
func (c Color) Channel(channel Channel) float32 {
	return [channelCount]float32{Red: c.Red, Green: c.Green, Blue: c.Blue, Black: c.Black, Alpha: c.Alpha}[channel]
}

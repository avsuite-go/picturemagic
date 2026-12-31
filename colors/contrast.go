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

// Changed: ported to Go from MagickCore/enhance.c, histogram.c and threshold.c in ImageMagick 7.1.2-39.

package colors

import (
	"fmt"
	"math"

	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/raster"
)

// Range has the two ends of a change of the brightness.
type Range struct {
	Black, White float64 // The samples that become black and white.
	Gamma        float64 // A value of more than 1 makes the colors between them brighter. The value 0 is the same as 1.
}

// gamma returns the value of Gamma, or 1 if it is not set.
func (r Range) gamma() float64 {
	if r.Gamma == 0 {
		return 1
	}
	return r.Gamma
}

// power calculates a power, but does not change negative numbers.
func power(v, exponent float64) float64 {
	if v < 0 {
		return v
	}
	return number.Pow(v, exponent)
}

// Level increases the contrast. The samples from black to white get the full range, and the function limits all others.
//
// Parameters:
//   - m: the image. It does not change.
//   - r: the samples that become black and white.
//   - channels: the channels that change.
func Level(m *raster.Image, r Range, channels raster.Selection) *raster.Image {
	m = working(m)
	level(m, r, channels)
	return m
}

// level does the work of [Level], but changes the image itself.
func level(m *raster.Image, r Range, channels raster.Selection) {
	factor, exponent := number.Reciprocal(r.White-r.Black), number.Reciprocal(r.gamma())
	changeLimited(m, channels, func(v float64) float64 { return raster.Max * power(factor*(v-r.Black), exponent) })
}

// changeLimited is the same as [change], but it also limits the samples. ImageMagick does this in a second pass, thus a write mask has
// an effect after each of them.
//
// Parameters:
//   - m: the image. The function changes it, and uses its write mask.
//   - channels: the channels that change.
//   - f: the function.
func changeLimited(m *raster.Image, channels raster.Selection, f func(float64) float64) {
	if m.WriteMask == nil {
		change(m, channels, func(v float64) float64 { return clamp(store(f(v))) })
		return
	}
	for _, pass := range []func(float64) float64{f, clamp} {
		before := m.Clone()
		change(m, channels, pass)
		m.Restore(before, m.WriteMask, channels)
	}
}

// working returns a copy of an image for [changeLimited]. The copy has the same masks.
func working(m *raster.Image) *raster.Image { return m.Clone().SetMasks(m.ReadMask, m.WriteMask) }

// Compress is the opposite of [Level]. It decreases the contrast. Black becomes r.Black, and white becomes r.White.
//
// Parameters:
//   - m: the image. It does not change.
//   - r: the new samples for black and white.
//   - channels: the channels that change.
func Compress(m *raster.Image, r Range, channels raster.Selection) *raster.Image {
	m = m.Clone()
	compress(m, r, channels)
	return m
}

// compress does the work of [Compress], but changes the image itself.
func compress(m *raster.Image, r Range, channels raster.Selection) {
	change(m, channels, func(v float64) float64 {
		return float64(power(scale*v, r.gamma())*(r.White-r.Black)) + r.Black
	})
}

// LevelColors applies [Level] or [Compress] to each channel, with the components of two colors.
//
// Parameters:
//   - m: the image. It does not change.
//   - black, white: the colors, in the color space of the image. If the image is gray, the result is SRGB.
//   - opposite: use [Compress].
//   - channels: the channels that change.
func LevelColors(m *raster.Image, black, white raster.Color, opposite bool, channels raster.Selection) (*raster.Image, error) {
	read, write := m.ReadMask, m.WriteMask
	m, err := screenLike(m, m.Space.IsGray())
	if err != nil {
		return nil, err
	}
	m = m.SetMasks(read, write)
	low, high := parts(black), parts(white)
	for _, c := range m.Channels() {
		if !m.Changes(channels, c) {
			continue
		}
		r := Range{Black: low[c], White: high[c]}
		if opposite {
			compress(m, r, raster.Select(c))
		} else {
			level(m, r, raster.Select(c))
		}
	}
	return m, nil
}

// parts returns the components of a color in the order of the constants of [raster.Channel].
func parts(c raster.Color) [5]float64 {
	return [...]float64{float64(c.Red), float64(c.Green), float64(c.Blue), float64(c.Black), float64(c.Alpha)}
}

// screenLike returns a copy of an image. The copy can have the color space SRGB, but the function does not convert the samples. This is
// what ImageMagick does in several operations.
//
// Parameters:
//   - m: the image. It does not change.
//   - replace: the copy is SRGB, without a palette.
func screenLike(m *raster.Image, replace bool) (*raster.Image, error) {
	switch {
	case !replace:
		return m.Clone(), nil
	case m.Has(raster.Alpha):
		return m.Arrange(raster.SRGB, raster.Alpha)
	default:
		return m.Arrange(raster.SRGB)
	}
}

// separately calls a function for all channels together, or for each selected channel.
//
// The C program finds a channel with its position in a pixel. For this reason, it does not change the alpha channel of an image that
// has no black channel.
//
// Parameters:
//   - m: the image.
//   - channels: the channels that change.
//   - work: the function.
func separately(m *raster.Image, channels raster.Selection, work func(raster.Selection)) {
	if channels.All() {
		work(channels)
		return
	}
	for i, c := range m.Channels() {
		if m.Changes(channels, c) && c == raster.Channel(i) {
			work(raster.Select(c))
		}
	}
}

// AutoLevel increases the contrast until the darkest sample is black and the brightest is white.
//
// Parameters:
//   - m: the image. It does not change.
//   - channels: the channels that change. If the selection is not the usual one, each channel has its own limits.
func AutoLevel(m *raster.Image, channels raster.Selection) *raster.Image {
	m = working(m)
	separately(m, channels, func(s raster.Selection) {
		low, high, n := math.Inf(1), math.Inf(-1), len(m.Channels())
		for _, offset := range m.Offsets(s) {
			for i := offset; i < len(m.Pix); i += n {
				v := float64(m.Pix[i])
				if v < low {
					low = v
				}
				if v > high {
					high = v
				}
			}
		}
		if math.Abs(low-high) >= epsilon {
			level(m, Range{Black: low, White: high}, s)
		}
	})
	return m
}

// AutoGamma changes the brightness until the mean of the samples is in the middle of the range.
//
// Parameters:
//   - m: the image. It does not change.
//   - channels: the channels that change. If the selection is not the usual one, each channel gets its own change.
func AutoGamma(m *raster.Image, channels raster.Selection) *raster.Image {
	m = working(m)
	separately(m, channels, func(s raster.Selection) {
		exponent := math.Log(mean(m, s)*scale) / math.Log(0.5)
		factor := number.Reciprocal(exponent)
		changeLimited(m, s, func(v float64) float64 { return raster.Max * power(number.Reciprocal(raster.Max)*v, factor) })
	})
	return m
}

// mean returns the mean of the samples. It uses only the pixels that the read mask accepts.
//
// Parameters:
//   - m: the image.
//   - channels: the channels that the function uses.
func mean(m *raster.Image, channels raster.Selection) float64 {
	m = m.Visible()
	n, offsets, total := len(m.Channels()), m.Offsets(channels), 0.0
	for _, offset := range offsets {
		// The C program adds numbers with 80 bits. The second number has the part that a sum with 64 bits loses.
		sum, lost := 0.0, 0.0
		for i := offset; i < len(m.Pix); i += n {
			v := float64(m.Pix[i])
			next := sum + v
			rest := next - sum
			lost += (sum - (next - rest)) + (v - rest)
			sum = next
		}
		total += (sum + lost) / (float64(max(m.Width(), 1)) * float64(m.Height()))
	}
	return total / float64(max(len(offsets), 1))
}

// LinearStretch increases the contrast until some pixels are black and some are white. [Stretch] does this with another method.
//
// Parameters:
//   - m: the image. It does not change.
//   - black, white: the number of pixels that become black and white.
//   - channels: the channels that change.
func LinearStretch(m *raster.Image, black, white float64, channels raster.Selection) *raster.Image {
	m = working(m)
	counts := histogram(m, Meter(m))
	low := min(edge(counts, func(sum float64) bool { return sum >= black }, false), raster.Max)
	high := edge(counts, func(sum float64) bool { return sum >= white }, true)
	level(m, Range{Black: float64(low), White: float64(high)}, channels)
	m.Properties.Set("histogram:linear-stretch",
		fmt.Sprintf("%.6gx%.6g%%", 100*float64(low)/raster.Max, 100*float64(high)/raster.Max))
	return m
}

// Equalize changes the brightness until all values occur equally often.
//
// Parameters:
//   - m: the image. It does not change.
//   - channels: the channels that change. If the selection is not synchronized, each channel gets its own change.
func Equalize(m *raster.Image, channels raster.Selection) *raster.Image {
	m = m.Clone()
	remap(m, channels, channels.Synced(), func(_ []int, counts *[raster.Max + 1]float64) []float64 {
		sum := 0.0
		for i, count := range counts {
			sum += count
			counts[i] = sum
		}
		black, white := counts[0], counts[raster.Max]
		if black == white {
			return nil
		}
		return levels(func(i float64) float64 { return clamp(raster.Max * (counts[int(i)] - black) / (white - black)) })()
	})
	return m
}

// BrightnessContrast changes the brightness and the contrast.
//
// Parameters:
//   - m: the image. It does not change.
//   - brightness, contrast: the changes, from -100 to 100. The value 0 is no change.
//   - channels: the channels that change.
func BrightnessContrast(m *raster.Image, brightness, contrast float64, channels raster.Selection) (*raster.Image, error) {
	slope := 100 * number.Reciprocal(100-contrast)
	if contrast < 0 {
		slope = float64(0.01*contrast) + 1
	}
	return Apply(m, Polynomial, []float64{slope, float64((float64(0.01*brightness)-0.5)*slope) + 0.5}, channels)
}

// SigmoidalContrast changes the contrast with an S-shaped curve. Very dark and very bright colors keep their details.
//
// Parameters:
//   - m: the image. It does not change.
//   - contrast: the amount of the change. Usual values are from 3 to 20.
//   - middle: the sample with the largest change.
//   - opposite: decrease the contrast.
//   - channels: the channels that change.
func SigmoidalContrast(m *raster.Image, contrast, middle float64, opposite bool, channels raster.Selection) *raster.Image {
	m = m.Clone()
	if !(contrast >= epsilon) {
		return m
	}
	half := 0.5 * contrast
	middle *= scale
	curve := func(v float64) float64 { return number.Tanh(half * (v - middle)) }
	low := curve(0)
	size := curve(1) - low
	if opposite {
		change(m, channels, func(v float64) float64 {
			v = min(max(float64(size*(scale*v))+low, -1+epsilon), 1-epsilon)
			return raster.Max * (middle + float64(2/contrast*math.Atanh(v)))
		})
	} else {
		factor := number.Reciprocal(size)
		change(m, channels, func(v float64) float64 { return raster.Max * ((curve(scale*v) - low) * factor) })
	}
	return m
}

// Clamp limits all samples to the range from 0 to [raster.Max].
//
// Parameters:
//   - m: the image. It does not change.
//   - channels: the channels that change.
func Clamp(m *raster.Image, channels raster.Selection) *raster.Image {
	m = m.Clone()
	change(m, channels, clamp)
	return m
}

// Perceptible replaces the samples that are almost 0. A positive sample becomes the limit, and a negative one becomes the negative limit.
//
// Parameters:
//   - m: the image. It does not change.
//   - limit: the smallest distance from 0.
//   - channels: the channels that change.
func Perceptible(m *raster.Image, limit float64, channels raster.Selection) *raster.Image {
	m = m.Clone()
	change(m, channels, func(v float64) float64 {
		if math.Abs(v) >= limit {
			return v
		}
		return math.Copysign(limit, v)
	})
	return m
}

// BlackThreshold makes the samples of dark pixels black. The function compares the brightness of the pixel with a limit for each
// channel. If the selection is not the usual one, it compares the sample itself.
//
// Parameters:
//   - m: the image. It does not change. The result is SRGB if the image is gray.
//   - limits: the limit for each channel.
//   - channels: the channels that change.
func BlackThreshold(m *raster.Image, limits raster.Color, channels raster.Selection) (*raster.Image, error) {
	return threshold(m, colorSpace(m), channels, func(c raster.Channel, light, v float64) float64 {
		if light < parts(limits)[c] {
			return 0
		}
		return v
	})
}

// WhiteThreshold makes the samples of bright pixels white. It uses the parameters in the same way as [BlackThreshold].
func WhiteThreshold(m *raster.Image, limits raster.Color, channels raster.Selection) (*raster.Image, error) {
	return threshold(m, colorSpace(m), channels, func(c raster.Channel, light, v float64) float64 {
		if light > parts(limits)[c] {
			return raster.Max
		}
		return v
	})
}

// RangeThreshold makes the pixels with a brightness in a range white, and all others black. Between the limits, the change is linear.
//
// Parameters:
//   - m: the image. It does not change. The result is SRGB if the image is gray.
//   - lowBlack, lowWhite, highWhite, highBlack: the limits, in increasing order.
//   - channels: the channels that change.
func RangeThreshold(m *raster.Image, lowBlack, lowWhite, highWhite, highBlack float64, channels raster.Selection) (*raster.Image, error) {
	return threshold(m, colorSpace(m), channels, func(_ raster.Channel, light, _ float64) float64 {
		switch {
		case light < lowBlack:
			return 0
		case light < lowWhite:
			return raster.Max * number.Reciprocal(lowWhite-lowBlack) * (light - lowBlack)
		case light <= highWhite:
			return raster.Max
		case light <= highBlack:
			return raster.Max * number.Reciprocal(highBlack-highWhite) * (highBlack - light)
		default:
			return 0
		}
	})
}

// colorSpace returns the color space of an image, or SRGB if the image is gray.
func colorSpace(m *raster.Image) raster.Colorspace {
	if m.Space.IsGray() {
		return raster.SRGB
	}
	return m.Space
}

// threshold calculates the samples from the brightness of their pixel.
//
// Parameters:
//   - m: the image. It does not change.
//   - space: the color space of the result.
//   - channels: the channels that change. If the selection is not the usual one, the brightness is the sample itself.
//   - f: the function that gets the channel, the brightness and the sample.
func threshold(m *raster.Image, space raster.Colorspace, channels raster.Selection,
	f func(c raster.Channel, light, v float64) float64) (*raster.Image, error) {
	converted, err := Convert(m, space, Options{})
	if err != nil {
		return nil, err
	}
	m = unmasked(converted)
	m.Type = raster.TypeUnknown
	brightness, offsets := Meter(m), m.Offsets(channels)
	eachPixel(m, func(p []float32) {
		light := brightness(p)
		for _, i := range offsets {
			v := float64(p[i])
			if !channels.All() {
				light = v
			}
			p[i] = float32(store(f(m.Channels()[i], light, v)))
		}
	})
	return m.Protect(converted, channels)
}

// unmasked returns an image for the next step of an operation. If the image has a write mask, the result is a copy without it. The
// function [raster.Image.Protect] can then use the image after the step.
func unmasked(m *raster.Image) *raster.Image {
	if m.WriteMask == nil {
		return m.SetMasks(nil, nil)
	}
	return m.Clone()
}

// eachPixel is the same as [raster.Image.EachPixel].
func eachPixel(m *raster.Image, f func(p []float32)) { m.EachPixel(f) }

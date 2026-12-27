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

// Changed: ported to Go from MagickCore/enhance.c, visual-effects.c and quantize.c in ImageMagick 7.1.2-39.

package colors

import (
	"math"

	"github.com/avsuite-go/picturemagic/raster"
)

// recolor changes the three color components of each pixel, and of the palette. The function ignores the other channels.
//
// Parameters:
//   - m: the image. The function changes it.
//   - f: the function for a color.
func recolor(m *raster.Image, f func(pixel) pixel) {
	m.Type = raster.TypeUnknown
	r, g, b := m.ColorOffsets()
	eachPixel(m, func(p []float32) {
		c := f(pixel{x: float64(p[r]), y: float64(p[g]), z: float64(p[b])}).stored()
		// In a gray image, the three positions are the same, and blue is the result, as in the C program.
		p[r], p[g], p[b] = float32(c.x), float32(c.y), float32(c.z)
	})
	for i := range m.Palette {
		c := &m.Palette[i]
		v := f(pixel{x: float64(c.Red), y: float64(c.Green), z: float64(c.Blue)}).stored()
		c.Red, c.Green, c.Blue = float32(v.x), float32(v.y), float32(v.z)
	}
}

// Modulate changes the brightness, the saturation and the hue.
//
// Parameters:
//   - m: the image. It does not change. The function uses its samples as SRGB, without a conversion.
//   - brightness, saturation: the new values in percent of the old ones.
//   - hue: the turn of the color circle. The value 100 is no turn, and the values 0 and 200 are a half turn.
//   - space: a color space with a hue. All others are the same as [raster.HSL], which is the usual one.
//   - o: the settings for the color space.
func Modulate(m *raster.Image, brightness, saturation, hue float64, space raster.Colorspace, o Options) (*raster.Image, error) {
	switch space {
	case raster.HCL, raster.HCLp, raster.HSB, raster.HSI, raster.HSV, raster.HWB, raster.LCH, raster.LCHab, raster.LCHuv:
	default:
		space = raster.HSL
	}
	m, err := screenLike(m, !m.Space.IsSRGBCompatible())
	if err != nil {
		return nil, err
	}
	turn := math.Mod(hue-100, 200) / 200
	calculation := newModel(space, &m.Metadata, o)
	hueLast := space == raster.LCH || space == raster.LCHab || space == raster.LCHuv
	recolor(m, func(p pixel) pixel {
		p = calculation.encode(p).times(scale)
		if hueLast {
			p = pixel{x: p.x * (0.01 * brightness), y: p.y * (0.01 * saturation), z: p.z + turn}
		} else {
			p = pixel{x: p.x + turn, y: p.y * (0.01 * saturation), z: p.z * (0.01 * brightness)}
		}
		return calculation.decode(p.times(raster.Max))
	})
	return m, nil
}

// Contrast increases or decreases the contrast by a small amount.
//
// Parameters:
//   - m: the image. It does not change.
//   - more: increase the contrast.
func Contrast(m *raster.Image, more bool) *raster.Image {
	m = m.Clone()
	contrast(m, more)
	return m
}

// contrast does the work of [Contrast], but changes the image itself.
func contrast(m *raster.Image, more bool) {
	amount := -0.5
	if more {
		amount = 0.5
	}
	recolor(m, func(p pixel) pixel {
		p = encodeHSB(p)
		p.z = min(max(p.z+float64(amount*(float64(0.5*(math.Sin(math.Pi*(p.z-0.5))+1))-p.z)), 0), 1)
		return decodeHSB(p)
	})
}

// Negate replaces each sample with its opposite. White becomes black, and red becomes cyan.
//
// Parameters:
//   - m: the image. It does not change.
//   - gray: change only the pixels that are gray.
//   - channels: the channels that change.
func Negate(m *raster.Image, gray bool, channels raster.Selection) *raster.Image {
	m = m.Clone()
	if !gray {
		change(m, channels, func(v float64) float64 { return raster.Max - v })
		return m
	}
	m.Type = raster.TypeUnknown
	r, g, b := m.ColorOffsets()
	offsets := m.Offsets(channels)
	eachPixel(m, func(p []float32) {
		if isZero(float64(p[r])-float64(p[g])) && isZero(float64(p[g])-float64(p[b])) {
			for _, i := range offsets {
				p[i] = raster.Max - p[i]
			}
		}
	})
	for i, c := range m.Palette {
		if c.IsGray() {
			values := []*float32{&m.Palette[i].Red, &m.Palette[i].Green, &m.Palette[i].Blue}
			for channel, v := range values {
				if channels.Has(raster.Channel(channel)) {
					*v = raster.Max - *v
				}
			}
		}
	}
	return m
}

// Solarize replaces the bright samples with their opposite. The result is similar to a film that got too much light.
//
// Parameters:
//   - m: the image. It does not change. The result is SRGB if the image is gray.
//   - limit: the function changes the samples with a larger value.
//   - channels: the channels that change. The function ignores this for an image with a palette, and changes the colors.
func Solarize(m *raster.Image, limit float64, channels raster.Selection) (*raster.Image, error) {
	m, err := screenLike(m, m.Space.IsGray())
	if err != nil {
		return nil, err
	}
	if m.Has(raster.Index) {
		channels = raster.Select(raster.Red, raster.Green, raster.Blue)
	}
	change(m, channels, func(v float64) float64 {
		if v > limit {
			return raster.Max - v
		}
		return v
	})
	return m, nil
}

// Posterize decreases the number of values for each channel.
//
// Parameters:
//   - m: the image. It does not change.
//   - count: the number of values for each channel.
//   - dither: the method for the differences. The function uses it for 2 to 16 values.
//   - channels: the channels that change. If the image has other channels, there is no dither.
func Posterize(m *raster.Image, count int, dither Dither, channels raster.Selection) (*raster.Image, error) {
	masked, offsets := false, m.Offsets(channels)
	for _, c := range m.Channels() {
		masked = masked || c != raster.Index && !m.Changes(channels, c)
	}
	if dither != NoDither && count > 1 && count < 17 && !masked {
		colors, err := valueMap(m, count)
		if err != nil {
			return nil, err
		}
		result, err := Remap([]*raster.Image{m}, colors, ReduceOptions{Dither: dither})
		if err != nil {
			return nil, err
		}
		result[0].Type = raster.TypeUnknown // The colors are not from the file.
		return result[0], nil
	}
	m = m.Clone()
	last := float64(count) - 1
	if len(offsets) > 0 {
		change(m, channels, func(v float64) float64 {
			v = scale * v * last
			if v-math.Floor(v) < math.Ceil(v)-v {
				v = math.Floor(v)
			} else {
				v = math.Ceil(v)
			}
			return raster.Max * v / max(last, 1)
		})
	}
	if masked {
		return m, nil
	}
	limit := MaxColors
	if count <= 40 {
		limit = min(count*count*count, MaxColors)
	}
	return Reduce(m, ReduceOptions{Colors: limit, Dither: dither})
}

// valueMap makes an image with all colors that have a number of values for each channel.
//
// Parameters:
//   - m: the image with the channels.
//   - count: the number of values.
func valueMap(m *raster.Image, count int) (*raster.Image, error) {
	more := []raster.Channel{}
	if m.Has(raster.Alpha) {
		more = append(more, raster.Alpha)
	}
	n := len(m.Space.Channels()) + len(more)
	if math.Pow(float64(count), float64(n)) > 1<<24 {
		return nil, raster.ErrSize
	}
	width := 1
	for range n {
		width *= count
	}
	result, err := raster.New(width, 1, m.Space, more...)
	if err != nil {
		return nil, err
	}
	factor := raster.Max / (float64(count) - 1)
	for x := range width {
		for i, rest := 0, x; i < n; i, rest = i+1, rest/count {
			result.Pix[x*n+i] = float32(factor * float64(rest%count))
		}
	}
	return result, nil
}

// Colorize mixes each pixel with a color.
//
// Parameters:
//   - m: the image. It does not change. The result is SRGB if the image is gray and the color is not.
//   - color: the color, in the color space of the image. If it is not opaque, the result has an alpha channel.
//   - amount: the part of the color in percent, for each component.
//   - channels: the channels that change.
func Colorize(m *raster.Image, color, amount raster.Color, channels raster.Selection) (*raster.Image, error) {
	before, err := m, error(nil)
	if color.Alpha != raster.Max && !m.Has(raster.Alpha) {
		if before, err = m.Blended(); err != nil {
			return nil, err
		}
	}
	if m, err = forColor(before, color); err != nil {
		return nil, err
	}
	m.Type = raster.TypeUnknown
	part, add := parts(amount), parts(color)
	eachPixel(m, func(p []float32) {
		for i, c := range m.Channels() {
			// The C program finds the channel with its position. See separately.
			if c == raster.Channel(i) && m.Changes(channels, c) {
				p[i] = float32(store((float64(float64(p[i])*(100-part[c])) + float64(add[c]*part[c])) / 100))
			}
		}
	})
	return m.Protect(before, channels)
}

// forColor returns a copy of an image without a palette. The copy is SRGB if the image is gray and a color is not.
func forColor(m *raster.Image, color raster.Color) (*raster.Image, error) {
	if m.Space.IsGray() && !color.IsGray() {
		return screenLike(m, true)
	}
	return copyDirect(m)
}

// Tint adds a color to the pixels. The change is large for a pixel with a middle brightness, and small for black and white.
//
// Parameters:
//   - m: the image. It does not change. The result is SRGB if the image is gray and the color is not.
//   - color: the color, in the color space of the image.
//   - amount: the part of the color in percent, for each component.
func Tint(m *raster.Image, color, amount raster.Color) (*raster.Image, error) {
	m, err := forColor(m, color)
	if err != nil {
		return nil, err
	}
	m.Type = raster.TypeUnknown
	part, tone := parts(amount), parts(color)
	light := lumaSum(pixel{x: tone[0], y: tone[1], z: tone[2]}).x
	for i := range part {
		part[i] = part[i]*tone[i]/100 - light
	}
	mix := func(v, change float64) float64 {
		weight := float64(scale*v) - 0.5
		return v + float64(change*(1-float64(4*(weight*weight))))
	}
	black := m.Offset(raster.Black)
	recolor(m, func(p pixel) pixel { return pixel{x: mix(p.x, part[0]), y: mix(p.y, part[1]), z: mix(p.z, part[2])} })
	if black >= 0 {
		eachPixel(m, func(p []float32) { p[black] = float32(store(mix(float64(p[black]), part[3]))) })
	}
	return m, nil
}

// Sepia gives an image the brown color of an old photo.
//
// Parameters:
//   - m: the image. It does not change.
//   - limit: the brightness from which the image is white. The usual value is 80% of [raster.Max].
//   - channels: the channels that get more contrast at the end.
func Sepia(m *raster.Image, limit float64, channels raster.Selection) (*raster.Image, error) {
	return m.Steps(channels, func(m *raster.Image) (*raster.Image, error) { return brown(m, limit) },
		func(m *raster.Image) (*raster.Image, error) { return Normalize(m, channels) },
		func(m *raster.Image) (*raster.Image, error) { return Contrast(m, true), nil })
}

// brown is the first step of [Sepia].
func brown(m *raster.Image, limit float64) (*raster.Image, error) {
	m, err := copyDirect(m)
	if err != nil {
		return nil, err
	}
	m.Type = raster.TypeUnknown
	r, g, b := m.ColorOffsets()
	brightness := Meter(m)
	tone := func(light, from float64) float32 {
		if light > from {
			return raster.Max
		}
		return float32(light + raster.Max - from)
	}
	least := limit / 7
	eachPixel(m, func(p []float32) {
		light := brightness(p)
		p[r] = tone(light, limit)
		p[g] = tone(light, 7*limit/6)
		p[b] = 0
		if light >= limit/6 {
			p[b] = float32(light - limit/6)
		}
		if float64(p[g]) < least {
			p[g] = float32(least)
		}
		if float64(p[b]) < least {
			p[b] = float32(least)
		}
	})
	return m, nil
}

// ColorMatrix calculates each channel as a sum of all channels.
//
// Parameters:
//   - m: the image. It does not change.
//   - matrix: a row for each of red, green, blue, black, alpha, and a constant. Each row has a factor for each of them, in the same
//     order. The factors of the unit matrix replace those that are missing, and the function ignores more than 6 rows or columns.
func ColorMatrix(m *raster.Image, matrix [][]float64) (*raster.Image, error) {
	m, err := copyDirect(m)
	if err != nil {
		return nil, err
	}
	m.Type = raster.TypeUnknown
	var factors [6][6]float64
	for v := range factors {
		factors[v][v] = 1
		if v < len(matrix) {
			copy(factors[v][:], matrix[v])
		}
	}
	r, g, b := m.ColorOffsets()
	black, alpha := m.Offset(raster.Black), m.Offset(raster.Alpha)
	to := [...]int{r, g, b, black, alpha}
	rows := min(len(matrix), len(to))
	eachPixel(m, func(p []float32) {
		in := [...]float64{float64(p[r]), float64(p[g]), float64(p[b])}
		var out [len(to)]float32
		for v := range out {
			if to[v] >= 0 {
				out[v] = p[to[v]]
			}
		}
		for v := range rows {
			f := &factors[v]
			sum := float64(f[0]*in[0]) + float64(f[1]*in[1]) + float64(f[2]*in[2])
			if black >= 0 {
				sum += float64(f[3] * float64(p[black]))
			}
			if alpha >= 0 {
				sum += float64(f[4] * float64(p[alpha]))
			}
			out[v] = float32(store(sum + float64(raster.Max*f[5])))
		}
		for v, i := range to {
			if i >= 0 {
				p[i] = out[v]
			}
		}
	})
	return m, nil
}

// WhiteBalance removes a color from the light of a scene. The mean color of the result is gray.
//
// Parameters:
//   - m: the image. It does not change. The result is SRGB.
//   - vibrance: the function increases the contrast of the colors by this amount, in the range of the samples. The value 0 is no
//     change.
func WhiteBalance(m *raster.Image, vibrance float64) (*raster.Image, error) {
	steps := []func(*raster.Image) (*raster.Image, error){
		func(m *raster.Image) (*raster.Image, error) { return Convert(m, raster.Lab, Options{}) }, balance,
	}
	if vibrance != 0 {
		steps = append(steps, func(m *raster.Image) (*raster.Image, error) {
			return Level(m, Range{Black: vibrance, White: raster.Max - vibrance}, raster.Select(raster.Green, raster.Blue)), nil
		})
	}
	m, err := m.Steps(0, steps...)
	if err != nil {
		return nil, err
	}
	return Convert(m, raster.SRGB, Options{})
}

// balance moves the mean of the two color components of an image in the color space Lab to the middle.
func balance(m *raster.Image) (*raster.Image, error) {
	m = m.Clone()
	n, count := len(m.Channels()), float64(m.Width())*float64(m.Height())
	meanA, meanB := 0.0, 0.0
	for p := m.Pix; len(p) > 0; p = p[n:] {
		meanA += float64(scale*float64(p[1])) - 0.5
		meanB += float64(scale*float64(p[2])) - 0.5
	}
	meanA, meanB = meanA/count, meanB/count
	eachPixel(m, func(p []float32) {
		light := 1.1 * float64(p[0])
		p[1] = float32(float64(p[1]) - float64(light*meanA))
		p[2] = float32(float64(p[2]) - float64(light*meanB))
	})
	return m, nil
}

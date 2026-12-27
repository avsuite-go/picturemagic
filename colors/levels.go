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

// Changed: ported to Go from MagickCore/enhance.c, threshold.c and attribute.c in ImageMagick 7.1.2-39.

package colors

import (
	"fmt"

	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
)

// Normalize increases the contrast. The darkest 2% of the pixels become black, and the brightest 1% become white.
//
// Parameters:
//   - m: the image. It does not change.
//   - channels: the channels that change. If the selection is not the usual one, each channel has its own limits.
func Normalize(m *raster.Image, channels raster.Selection) (*raster.Image, error) {
	pixels := func(part float64) float64 { return part * float64(m.Width()) * float64(m.Height()) }
	return Stretch(m, pixels(0.02), pixels(0.99), channels)
}

// Stretch increases the contrast until some pixels are black and some are white. The function rounds the samples to integers with
// 16 bits, and also changes the alpha channel.
//
// Parameters:
//   - m: the image. It does not change.
//   - black: the number of pixels that become black.
//   - white: the number of pixels that do not become white.
//   - channels: the channels that change. If the selection is not the usual one, each channel has its own limits.
func Stretch(m *raster.Image, black, white float64, channels raster.Selection) (*raster.Image, error) {
	space := m.Space
	kind := m.GrayType()
	if kind.IsGray() {
		space = raster.GRAY
	}
	var more []raster.Channel
	for _, c := range []raster.Channel{raster.Alpha, raster.Index} {
		if m.Has(c) {
			more = append(more, c)
		}
	}
	result, err := m.Arrange(space, more...)
	if err != nil {
		return nil, err
	}

	above := float64(result.Width())*float64(result.Height()) - white
	lows, highs := make([]float32, len(result.Channels())), make([]float32, len(result.Channels()))
	remap(result, channels, channels.All(), func(offsets []int, counts *[raster.Max + 1]float64) []float64 {
		low := float64(edge(counts, func(sum float64) bool { return sum > black }, false))
		high := float64(edge(counts, func(sum float64) bool { return sum > above }, true))
		for _, i := range offsets {
			lows[i], highs[i] = float32(low), float32(high)
		}
		if low == high {
			return nil
		}
		factor := raster.Max * number.Reciprocal(high-low)
		return levels(func(v float64) float64 {
			switch {
			case v < low:
				return 0
			case v > high:
				return raster.Max
			default:
				return clamp(factor * (v - low))
			}
		})()
	})
	if result.Type = m.Type; kind.IsGray() {
		result.Type = raster.Grayscale
	}
	light := Brightness(result)
	result.Properties.Set("histogram:contrast-stretch", fmt.Sprintf("%.6gx%.6g%%", 100*scale*light(lows), 100*scale*light(highs)))
	return result, nil
}

// edge returns the first brightness for which a sum of the counts is sufficient.
//
// Parameters:
//   - counts: the number of pixels for each brightness.
//   - enough: tells if a sum is sufficient.
//   - down: start with the brightest pixels. The result is then not less than 0. If not, the result can be more than [raster.Max].
func edge(counts *[raster.Max + 1]float64, enough func(sum float64) bool, down bool) int {
	sum := 0.0
	if down {
		for i := raster.Max; i > 0; i-- {
			if sum += counts[i]; enough(sum) {
				return i
			}
		}
		return 0
	}
	for i, count := range counts {
		if sum += count; enough(sum) {
			return i
		}
	}
	return raster.Max + 1
}

// remap changes the samples with tables that it calculates from the number of pixels for each brightness.
//
// Parameters:
//   - m: the image. The function changes it.
//   - channels: the channels that change.
//   - together: use one table for all channels, from the brightness of the pixels. If not, each channel gets its own table.
//   - table: the function that makes a table. Its parameters are the positions of the channels in a pixel, and the numbers of pixels.
//     It can return nil for no change.
func remap(m *raster.Image, channels raster.Selection, together bool, table func(offsets []int, counts *[raster.Max + 1]float64) []float64) {
	apply := func(s raster.Selection, light func(p []float32) float64) {
		if t := table(m.Offsets(s), histogram(m, light)); t != nil {
			change(m, s, func(v float64) float64 { return t[int(step(v))] })
		}
	}
	if together {
		apply(channels, Brightness(m))
		return
	}
	for i, c := range m.Channels() {
		if channels.Has(c) {
			apply(raster.Select(c), func(p []float32) float64 { return float64(p[i]) })
		}
	}
}

// histogram counts the pixels for each brightness from 0 to [raster.Max].
//
// Parameters:
//   - m: the image.
//   - light: the function that returns the brightness of a pixel.
func histogram(m *raster.Image, light func(p []float32) float64) *[raster.Max + 1]float64 {
	var counts [raster.Max + 1]float64
	n := len(m.Channels())
	for p := m.Pix; len(p) > 0; p = p[n:] {
		counts[int(step(store(light(p))))]++
	}
	return &counts
}

// Brightness returns a function that calculates the brightness of the first pixel in a row. The image selects the method. The image and
// the row must have the same channels.
func Brightness(m *raster.Image) func(row []float32) float64 {
	if len(m.Channels()) == 1 {
		return func(row []float32) float64 { return float64(row[0]) }
	}
	r, g, b := m.ColorOffsets()
	light := transfer(m.Intensity, m.Space == raster.SRGB || m.Space == raster.GRAY, m.Space == raster.RGB || m.Space == raster.LinearGRAY)
	return func(row []float32) float64 {
		return brightness(m.Intensity, pixel{x: float64(row[r]), y: float64(row[g]), z: float64(row[b])}.each(light))
	}
}

// Threshold makes each pixel black or white. The alpha channel gets the same values. The result is gray or SRGB.
//
// Parameters:
//   - m: the image. It does not change.
//   - limit: a pixel with a larger brightness becomes white.
//   - channels: the channels that change. If the selection is not the usual one, the function compares each sample with the limit.
func Threshold(m *raster.Image, limit float64, channels raster.Selection) (*raster.Image, error) {
	space := m.Space
	if !space.IsGray() {
		space = raster.SRGB
	}
	return threshold(m, space, channels, func(_ raster.Channel, light, _ float64) float64 {
		if light <= limit {
			return 0
		}
		return raster.Max
	})
}

// SetDepth rounds the samples to the values that integers with a number of bits can have.
//
// Parameters:
//   - m: the image. It does not change.
//   - depth: the number of bits. With 16 or more bits, the samples do not change.
//   - dither: the method for the differences. The function uses only [FloydSteinberg], and the other methods do the same as
//     [NoDither].
func SetDepth(m *raster.Image, depth int, dither Dither) (*raster.Image, error) {
	more := m.Channels()[len(m.Space.Channels()):]
	if dither == FloydSteinberg && depth < 16 {
		more = nil // The palette would not have the new colors.
		if m.Has(raster.Alpha) {
			more = []raster.Channel{raster.Alpha}
		}
	}
	result, err := m.Arrange(m.Space, more...)
	if err != nil {
		return nil, err
	}
	result.Type, result.Depth = m.Type, depth
	if depth >= 16 {
		return result, nil
	}
	limit := raster.DepthMax(max(depth, 1))
	round := func(v float32) float32 { return raster.FromRange(raster.ToRange(v, limit), limit) }
	if dither == FloydSteinberg {
		spreadDepth(result, round)
	} else {
		result.Map(0, round)
	}
	return result, nil
}

// spreadDepth rounds the samples and gives 7/16 of the difference to the next pixel in the row. ImageMagick also calculates the parts
// for the next row, but deletes them before it uses them.
//
// Parameters:
//   - m: the image. The function changes it.
//   - round: the function that rounds a sample.
func spreadDepth(m *raster.Image, round func(float32) float32) {
	n := len(m.Channels())
	parallel.Rows(m.Height(), func(y, end int) {
		losses := make([]float64, n)
		for ; y < end; y++ {
			clear(losses)
			row := m.Row(y)
			for i, v := range row {
				sum := float64(v) + losses[i%n]
				row[i] = round(float32(limited(sum)))
				losses[i%n] = 7 * (sum - float64(row[i])) / 16
			}
		}
	})
}

// SetType changes the colors of an image to those of a type. For example, the type [raster.Bilevel] makes the image black and white.
//
// Parameters:
//   - m: the image. It does not change.
//   - to: the type.
//   - dither: the method for the types with a palette.
func SetType(m *raster.Image, to raster.Type, dither Dither) (*raster.Image, error) {
	result, err := m, error(nil)
	switch to {
	case raster.Bilevel, raster.Grayscale, raster.GrayscaleAlpha:
		if !m.Type.IsGray() {
			result, err = Convert(m, raster.GRAY, Options{})
		}
		if err == nil && to == raster.Bilevel {
			result, err = blackWhite(result, dither)
		}
	case raster.Paletted, raster.PalettedAlpha, raster.PalettedBilevelAlpha, raster.TrueColor, raster.TrueColorAlpha:
		if !m.Space.IsSRGBCompatible() {
			result, err = Convert(m, raster.SRGB, Options{})
		}
	case raster.ColorSeparation, raster.ColorSeparationAlpha:
		if m.Space != raster.CMYK {
			result, err = Convert(m, raster.CMYK, Options{})
		}
	default:
		return m, nil
	}
	if err != nil {
		return nil, err
	}
	switch to {
	case raster.PalettedBilevelAlpha:
		result, err = opaqueOrClear(result)
		if err != nil {
			return nil, err
		}
		fallthrough
	case raster.PalettedAlpha:
		if result, err = result.Direct(true, false); err == nil {
			result, err = Reduce(result, ReduceOptions{Colors: 256, Dither: dither})
		}
	case raster.Paletted:
		if !result.Has(raster.Index) || len(result.Palette) > 256 {
			result, err = Reduce(result, ReduceOptions{Colors: 256, Dither: dither})
		}
	}
	if err != nil {
		return nil, err
	}
	var more []raster.Channel
	switch to {
	case raster.GrayscaleAlpha, raster.PalettedAlpha, raster.PalettedBilevelAlpha, raster.TrueColorAlpha, raster.ColorSeparationAlpha:
		more = append(more, raster.Alpha)
	}
	if result.Has(raster.Index) && to != raster.TrueColor && to != raster.TrueColorAlpha {
		more = append(more, raster.Index)
	}
	if result, err = result.Arrange(result.Space, more...); err != nil {
		return nil, err
	}
	result.Type = to
	return result, nil
}

// blackWhite makes a gray image black and white.
//
// Parameters:
//   - m: the image. It does not change.
//   - dither: the method for the palette.
func blackWhite(m *raster.Image, dither Dither) (*raster.Image, error) {
	m, err := Normalize(m, 0)
	if err != nil {
		return nil, err
	}
	if m, err = Threshold(m, raster.Max/2.0, 0); err != nil {
		return nil, err
	}
	gray := raster.GRAY
	return Reduce(m, ReduceOptions{Colors: 2, Dither: dither, Space: &gray})
}

// opaqueOrClear makes each pixel fully opaque or not visible.
func opaqueOrClear(m *raster.Image) (*raster.Image, error) {
	space := m.Space
	if !space.IsGray() {
		space = raster.SRGB
	}
	m, err := Convert(m, space, Options{})
	if err != nil {
		return nil, err
	}
	if m, err = m.Arrange(space, raster.Alpha); err != nil {
		return nil, err
	}
	alpha, n := m.Offset(raster.Alpha), len(m.Channels())
	for i := alpha; i < len(m.Pix); i += n {
		if m.Pix[i] <= raster.Max/2.0 {
			m.Pix[i] = 0
		} else {
			m.Pix[i] = raster.Max
		}
	}
	return m, nil
}

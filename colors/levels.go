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

	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
)

// Normalize increases the contrast. The darkest 2% of the pixels become black, and the brightest 1% become white.
func Normalize(m *raster.Image) (*raster.Image, error) {
	pixels := func(part float64) float64 { return part * float64(m.Width()) * float64(m.Height()) }
	return Stretch(m, pixels(0.02), pixels(0.99))
}

// Stretch increases the contrast until some pixels are black and some are white. The function rounds the samples to integers with
// 16 bits, and also changes the alpha channel.
//
// Parameters:
//   - m: the image. It does not change.
//   - black: the number of pixels that become black.
//   - white: the number of pixels that do not become white.
func Stretch(m *raster.Image, black, white float64) (*raster.Image, error) {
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
	if result.Type = m.Type; kind.IsGray() {
		result.Type = raster.Grayscale
	}

	var histogram [raster.Max + 1]float64
	light := intensity(result)
	n := len(result.Channels())
	for p := result.Pix; len(p) > 0; p = p[n:] {
		histogram[int(step(store(light(p))))]++
	}
	first, last := 0, raster.Max
	for sum := 0.0; first <= raster.Max; first++ {
		if sum += histogram[first]; sum > black {
			break
		}
	}
	for sum := 0.0; last > 0; last-- {
		if sum += histogram[last]; sum > float64(result.Width())*float64(result.Height())-white {
			break
		}
	}
	if first != last {
		low, high := float64(first), float64(last)
		factor := raster.Max * reciprocal(high-low)
		stretch := levels(func(v float64) float64 {
			switch {
			case v < low:
				return 0
			case v > high:
				return raster.Max
			default:
				return clamp(factor * (v - low))
			}
		})()
		result.Map(func(v float32) float32 { return float32(stretch[int(step(float64(v)))]) })
	}
	percent := func(v int) float64 {
		if n > 1 {
			v := float64(v)
			return 100 * scale * (float64(0.212656*v) + float64(0.715158*v) + float64(0.072186*v))
		}
		return 100 * scale * float64(v)
	}
	result.Properties.Set("histogram:contrast-stretch", fmt.Sprintf("%.6gx%.6g%%", percent(first), percent(last)))
	return result, nil
}

// intensity returns a function that calculates the brightness of the first pixel in a row.
func intensity(m *raster.Image) func(row []float32) float64 {
	if len(m.Channels()) == 1 {
		return func(row []float32) float64 { return float64(row[0]) }
	}
	r, g, b := m.ColorOffsets()
	linear := m.Space == raster.RGB || m.Space == raster.LinearGRAY
	return func(row []float32) float64 {
		p := pixel{x: float64(row[r]), y: float64(row[g]), z: float64(row[b])}
		if linear {
			p = p.each(Encode)
		}
		return lumaSum(p).x
	}
}

// Threshold makes each pixel black or white. The alpha channel gets the same values. The result is gray or SRGB.
//
// Parameters:
//   - m: the image. It does not change.
//   - limit: a pixel with a larger brightness becomes white.
func Threshold(m *raster.Image, limit float64) (*raster.Image, error) {
	space := m.Space
	if !space.IsGray() {
		space = raster.SRGB
	}
	m, err := Convert(m, space, Options{})
	if err != nil {
		return nil, err
	}
	light, n := intensity(m), len(m.Channels())
	parallel.Rows(m.Height(), func(y, end int) {
		for ; y < end; y++ {
			for row := m.Row(y); len(row) > 0; row = row[n:] {
				v := float32(raster.Max)
				if light(row) <= limit {
					v = 0
				}
				for i := range row[:n] {
					row[i] = v
				}
			}
		}
	})
	return m, nil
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
		result.Map(round)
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
	m, err := Normalize(m)
	if err != nil {
		return nil, err
	}
	if m, err = Threshold(m, raster.Max/2.0); err != nil {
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

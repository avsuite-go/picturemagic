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

// Changed: ported to Go from MagickCore/resize.c in ImageMagick 7.1.2-39.

package transform

import (
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/internal/rows"
	"github.com/avsuite-go/picturemagic/raster"
)

// Resize changes the number of pixels of an image with a filter.
//
// If the filter is [FilterUnknown], the function uses [FilterMitchell] to make an image larger, and also for an image with alpha or
// with a palette. It uses [FilterLanczos] for all other images.
//
// Parameters:
//   - width, height: the new size in pixels.
//   - options: the filter and its settings.
func Resize(m *raster.Image, width, height int, options FilterOptions) (*raster.Image, error) {
	return m.Together(func(m *raster.Image) (*raster.Image, error) { return resize(m, width, height, options) })
}

// resize does the work of [Resize] for an image without separate masks.
func resize(m *raster.Image, width, height int, options FilterOptions) (*raster.Image, error) {
	if width == m.Width() && height == m.Height() && options.Filter == FilterUnknown {
		return Quarter(m, 0)
	}
	if width <= 0 || height <= 0 {
		return nil, raster.ErrSize
	}
	factorX, factorY := float64(width)*number.Reciprocal(float64(m.Width())), float64(height)*number.Reciprocal(float64(m.Height()))
	if options.Filter == FilterUnknown {
		options.Filter = FilterLanczos
		if m.Palette != nil || m.Has(raster.Alpha) || factorX*factorY > 1 {
			options.Filter = FilterMitchell
		}
	}
	k := newKernel(options, false)
	page := ScalePage(m, width, height)

	// The order of the two steps has an effect on the rounding, thus it is the same as in ImageMagick.
	var err error
	if factorX > 1.15*factorY {
		if m, err = resizeRows(m, width, factorX, k, options.Channels); err == nil {
			m, err = resizeColumns(m, height, factorY, k, options.Channels)
		}
	} else {
		if m, err = resizeColumns(m, height, factorY, k, options.Channels); err == nil {
			m, err = resizeRows(m, width, factorX, k, options.Channels)
		}
	}
	if err != nil {
		return nil, err
	}
	m.Page = page
	return m, nil
}

// Resample changes the number of pixels, so that the image has the same size in inches or centimeters with a new resolution.
//
// Parameters:
//   - x, y: the new resolution, in the unit of the image. An image without a resolution has 72 pixels for each unit.
//   - options: the filter and its settings.
func Resample(m *raster.Image, x, y float64, options FilterOptions) (*raster.Image, error) {
	size := func(pixels int, wanted, now float64) (int, bool) {
		if now == 0 {
			now = 72
		}
		v := wanted*float64(pixels)/now + 0.5
		if !(v < maxSize) { // This is also true for NaN.
			return 0, false
		}
		return int(v), wanted > 0
	}
	width, okX := size(m.Width(), x, m.Resolution.X)
	height, okY := size(m.Height(), y, m.Resolution.Y)
	if !okX || !okY {
		return nil, raster.ErrSize
	}
	result, err := Resize(m, width, height, options)
	if err == nil {
		result.Resolution.X, result.Resolution.Y = x, y
	}
	return result, err
}

// newSpans calculates the pixels of the input for each column or for each row of the result.
//
// Parameters:
//   - k: the filter.
//   - from, to: the number of columns or rows of the input and of the result.
//   - factor: the new size divided by the old size.
//
// The last result tells if the filter only repeats or removes pixels. It is then possible to keep the palette.
func newSpans(k *kernel, from, to int, factor float64) (spans []rows.Span, repeats bool) {
	k.setMagnification(factor)
	scale := max(1/factor+epsilon, 1)
	support := scale * k.reach()
	repeats = support <= 0.5
	if support < 0.5 {
		support, scale = 0.5, 1
	}
	scale = number.Reciprocal(scale)
	spans = make([]rows.Span, to)
	parallel.Rows(to, func(first, last int) {
		var weights []float64 // One block of memory for many positions.
		for i := first; i < last; i++ {
			middle := (float64(i)+0.5)/factor + epsilon
			start := int(max(middle-support+0.5, 0))
			stop := int(min(middle+support+0.5, float64(from)))
			if start >= stop {
				continue
			}
			begin, density := len(weights), 0.0
			for j := start; j < stop; j++ {
				weight := k.at(scale * (float64(j) - middle + 0.5))
				weights = append(weights, weight)
				density += weight
			}
			own := weights[begin:len(weights):len(weights)]
			if density != 0 && density != 1 {
				density = number.Reciprocal(density)
				for j := range own {
					own[j] *= density
				}
			}
			spans[i] = rows.Span{First: start, Weights: own, Nearest: int(min(max(middle, float64(start)), float64(stop)-1) + 0.5)}
		}
	})
	return spans, repeats
}

// prepare makes the image for one step of [Resize].
//
// Parameters:
//   - m: the input.
//   - width, height: the size of the result.
//   - repeats: refer to [newSpans].
//
// It returns the input for the calculation and the image for the result. The channels of the two images are the same.
func prepare(m *raster.Image, width, height int, repeats bool) (source, result *raster.Image, err error) {
	if !repeats {
		if m, err = m.Direct(false, false); err != nil {
			return nil, nil, err
		}
	}
	result, err = m.NewLike(width, height)
	return m, result, err
}

// copied returns the positions of the channels that do not get a mean of pixels, but the sample of the nearest pixel.
//
// Parameters:
//   - channels: the channels that the user selected.
func copied(m *raster.Image, channels raster.Selection) []int {
	var places []int
	for i, c := range m.Channels() {
		if !m.Changes(channels, c) {
			places = append(places, i)
		}
	}
	return places
}

// keepNearest gives the pixels that an operation can change the samples of the nearest pixels of the input. ImageMagick does this if
// the image has a write mask, thus such an area does not become smooth.
//
// Parameters:
//   - target: a row of the result.
//   - m: an image with the channels of the row.
//   - nearest: returns the pixel of the input for a column.
func keepNearest(target []float32, m *raster.Image, nearest func(x int) []float32) {
	mask, n := m.Offset(raster.MaskWrite), len(m.Channels())
	if mask < 0 {
		return
	}
	for x := 0; len(target) >= n; x, target = x+1, target[n:] {
		if p := nearest(x); p[mask] <= raster.Max/2 {
			copy(target[:n], p)
		}
	}
}

// resizeRows changes the number of columns.
//
// Parameters:
//   - width: the new number of columns.
//   - factor: the new number divided by the old number.
//   - k: the filter.
//   - channels: the channels to calculate. Refer to [FilterOptions].
func resizeRows(m *raster.Image, width int, factor float64, k *kernel, channels raster.Selection) (*raster.Image, error) {
	spans, repeats := newSpans(k, m.Width(), width, factor)
	m, result, err := prepare(m, width, m.Height(), repeats)
	if err != nil {
		return nil, err
	}
	n, still := len(m.Channels()), copied(m, channels)
	parallel.Rows(result.Height(), func(first, last int) {
		sums := newSums(m, width)
		for y := first; y < last; y++ {
			source, target := m.Row(y), result.Row(y)
			sums.across(source, spans)
			sums.store(target)
			for _, i := range still {
				for x, span := range spans {
					target[x*n+i] = source[span.Nearest*n+i]
				}
			}
			keepNearest(target, m, func(x int) []float32 { return source[spans[x].Nearest*n:] })
		}
	})
	return result, nil
}

// sums has the sums of the samples for a row of the result. If the image has an alpha channel, the weight of a color also depends on
// the alpha value.
type sums struct {
	n, colors, alpha int
	samples          []float64 // The sums for each channel of each pixel.
	shares           []float64 // The sum of the weights of the colors for each pixel.
}

// newSums makes the sums for a row.
//
// Parameters:
//   - m: an image with the channels of the row.
//   - width: the number of pixels.
func newSums(m *raster.Image, width int) *sums {
	n := len(m.Channels())
	samples := make([]float64, width*n+1) // The function [rows.Across] needs one more number.
	return &sums{n: n, colors: len(m.Space.Channels()), alpha: m.Offset(raster.Alpha), samples: samples[:width*n], shares: make([]float64, width)}
}

// isColor tells if the channels are only red, green and blue, or three equivalent channels.
func (s *sums) isColor() bool { return s.alpha < 0 && s.n == 3 }

// isColorAlpha tells if the channels are only three colors and alpha.
func (s *sums) isColorAlpha() bool { return s.alpha == 3 && s.n == 4 }

// across calculates the sums from the pixels of one row.
//
// Parameters:
//   - source: the row.
//   - spans: the pixels for each sum.
func (s *sums) across(source []float32, spans []rows.Span) {
	switch {
	case s.isColor():
		rows.Across.Best(s.samples[:len(s.samples)+1], source, spans)
		return
	case s.isColorAlpha():
		rows.AcrossColors.Best(s.samples, s.shares, source, spans)
		return
	}
	clear(s.samples)
	clear(s.shares)
	for x, span := range spans {
		own, pixels := s.samples[x*s.n:(x+1)*s.n], source[span.First*s.n:]
		for i, weight := range span.Weights {
			s.shares[x] += addPixel(own, pixels[i*s.n:(i+1)*s.n], weight, s.colors, s.alpha)
		}
	}
}

// down calculates the sums from the pixels at the same position in different rows.
//
// Parameters:
//   - from: the rows.
//   - weights: the weight of each row.
func (s *sums) down(from [][]float32, weights []float64) {
	clear(s.samples)
	clear(s.shares)
	switch {
	case s.alpha < 0:
		rows.MixSamples.Best(s.samples, from, weights)
	case s.isColorAlpha():
		rows.MixColors.Best(s.samples, s.shares, from, weights)
	default:
		for i, row := range from {
			for x := range s.shares {
				s.shares[x] += addPixel(s.samples[x*s.n:(x+1)*s.n], row[x*s.n:(x+1)*s.n], weights[i], s.colors, s.alpha)
			}
		}
	}
}

// store writes the results to a row.
func (s *sums) store(target []float32) {
	if s.alpha < 0 {
		rows.Store.Best(target, s.samples, 1)
		return
	}
	for x, share := range s.shares {
		store(target[x*s.n:(x+1)*s.n], s.samples[x*s.n:(x+1)*s.n], share, s.colors, s.alpha)
	}
}

// addPixel adds a pixel to the sums of a mix. The alpha value of the pixel is a part of the weight of its color.
//
// Parameters:
//   - sums: the sums of the channels.
//   - p: the pixel.
//   - weight: the weight of the pixel.
//   - colors: the number of color channels.
//   - alpha: the position of the alpha channel, or a negative number.
//
// It returns the weight of the color, or 0 if there is no alpha channel.
func addPixel(sums []float64, p []float32, weight float64, colors, alpha int) float64 {
	blend, total := weight, 0.0
	if alpha >= 0 {
		blend = float64(weight * unit * float64(p[alpha])) // The conversion prevents a fused operation.
		total = blend
		sums[alpha] += float64(weight * float64(p[alpha]))
	}
	for i, v := range p[:colors] {
		sums[i] += float64(blend * float64(v))
	}
	return total
}

// store writes the sums of a mix to a pixel.
//
// Parameters:
//   - q: the pixel.
//   - sums: the sums of the channels.
//   - gamma: the sum of the weights from [addPixel].
//   - colors, alpha: refer to [addPixel].
func store(q []float32, sums []float64, gamma float64, colors, alpha int) {
	scale := 1.0
	if alpha >= 0 {
		scale = number.Reciprocal(gamma)
		q[alpha] = sample(sums[alpha])
	}
	for i, v := range sums[:colors] {
		q[i] = sample(scale * v)
	}
}

// resizeColumns changes the number of rows.
//
// Parameters:
//   - height: the new number of rows.
//   - factor: the new number divided by the old number.
//   - k: the filter.
//   - channels: the channels to calculate. Refer to [FilterOptions].
func resizeColumns(m *raster.Image, height int, factor float64, k *kernel, channels raster.Selection) (*raster.Image, error) {
	spans, repeats := newSpans(k, m.Height(), height, factor)
	m, result, err := prepare(m, m.Width(), height, repeats)
	if err != nil {
		return nil, err
	}
	n, still := len(m.Channels()), copied(m, channels)
	parallel.Rows(height, func(first, last int) {
		sums := newSums(m, m.Width())
		var from [][]float32
		for y := first; y < last; y++ {
			span := spans[y]
			if len(span.Weights) == 0 {
				continue
			}
			from = from[:0]
			for i := range span.Weights {
				from = append(from, m.Row(span.First+i))
			}
			sums.down(from, span.Weights)
			target, source := result.Row(y), m.Row(span.Nearest)
			sums.store(target)
			for _, first := range still {
				for i := first; i < len(target); i += n {
					target[i] = source[i]
				}
			}
			keepNearest(target, m, func(x int) []float32 { return source[x*n:] })
		}
	})
	return result, nil
}

// sample is the same as [raster.Sample].
func sample(v float64) float32 { return raster.Sample(v) }

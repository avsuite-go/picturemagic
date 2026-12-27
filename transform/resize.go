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

// tap is one pixel of the input that has an effect on a pixel of the result.
type tap struct {
	pixel  int
	weight float64
}

// mix has all taps for one column or one row of the result.
type mix struct {
	taps    []tap
	nearest int // The pixel of the input at the same position.
}

// newMixes calculates the taps for each column or for each row of the result.
//
// Parameters:
//   - k: the filter.
//   - from, to: the number of columns or rows of the input and of the result.
//   - factor: the new size divided by the old size.
//
// The last result tells if the filter only repeats or removes pixels. It is then possible to keep the palette.
func newMixes(k *kernel, from, to int, factor float64) (mixes []mix, repeats bool) {
	k.setMagnification(factor)
	scale := max(1/factor+epsilon, 1)
	support := scale * k.reach()
	repeats = support <= 0.5
	if support < 0.5 {
		support, scale = 0.5, 1
	}
	scale = number.Reciprocal(scale)
	mixes = make([]mix, to)
	parallel.Rows(to, func(first, last int) {
		var taps []tap // One block of memory for many positions.
		for i := first; i < last; i++ {
			middle := (float64(i)+0.5)/factor + epsilon
			start := int(max(middle-support+0.5, 0))
			stop := int(min(middle+support+0.5, float64(from)))
			if start >= stop {
				continue
			}
			begin, density := len(taps), 0.0
			for j := start; j < stop; j++ {
				weight := k.at(scale * (float64(j) - middle + 0.5))
				taps = append(taps, tap{j, weight})
				density += weight
			}
			own := taps[begin:len(taps):len(taps)]
			if density != 0 && density != 1 {
				density = number.Reciprocal(density)
				for j := range own {
					own[j].weight *= density
				}
			}
			mixes[i] = mix{own, int(min(max(middle, float64(start)), float64(stop)-1) + 0.5)}
		}
	})
	return mixes, repeats
}

// prepare makes the image for one step of [Resize].
//
// Parameters:
//   - m: the input.
//   - width, height: the size of the result.
//   - repeats: refer to [newMixes].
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
	mixes, repeats := newMixes(k, m.Width(), width, factor)
	m, result, err := prepare(m, width, m.Height(), repeats)
	if err != nil {
		return nil, err
	}
	mixRow := rowMixer(m)
	n, still := len(m.Channels()), copied(m, channels)
	parallel.Rows(result.Height(), func(first, last int) {
		for y := first; y < last; y++ {
			source, target := m.Row(y), result.Row(y)
			mixRow(target, source, mixes)
			for _, i := range still {
				for x, w := range mixes {
					target[x*n+i] = source[w.nearest*n+i]
				}
			}
			keepNearest(target, m, func(x int) []float32 { return source[mixes[x].nearest*n:] })
		}
	})
	return result, nil
}

// rowMixer returns the function that calculates a row of the result from a row of the input.
//
// Parameters:
//   - m: an image with the channels of the two rows.
func rowMixer(m *raster.Image) func(target, source []float32, mixes []mix) {
	n, alpha, colors := len(m.Channels()), m.Offset(raster.Alpha), len(m.Space.Channels())
	switch {
	case alpha == 3 && n == 4:
		return mixColorAlpha
	case alpha < 0 && n == 3:
		return mixColor
	}
	return func(target, source []float32, mixes []mix) {
		sums := make([]float64, n)
		for x, w := range mixes {
			clear(sums)
			gamma := 0.0
			for _, t := range w.taps {
				p := source[t.pixel*n : t.pixel*n+n]
				gamma += addPixel(sums, p, t.weight, colors, alpha)
			}
			store(target[x*n:x*n+n], sums, gamma, colors, alpha)
		}
	}
}

// mixColor is a fast version of the function from [rowMixer] for three color channels.
//
// Parameters:
//   - target: the row of the result.
//   - source: the row of the input.
//   - mixes: the taps for each column.
func mixColor(target, source []float32, mixes []mix) {
	for x, w := range mixes {
		var r, g, b float64
		for _, t := range w.taps {
			p := source[t.pixel*3 : t.pixel*3+3 : t.pixel*3+3]
			r += float64(t.weight * float64(p[0]))
			g += float64(t.weight * float64(p[1]))
			b += float64(t.weight * float64(p[2]))
		}
		q := target[x*3 : x*3+3 : x*3+3]
		q[0], q[1], q[2] = sample(r), sample(g), sample(b)
	}
}

// mixColorAlpha is a fast version of the function from [rowMixer] for three color channels and alpha.
//
// Parameters:
//   - target: the row of the result.
//   - source: the row of the input.
//   - mixes: the taps for each column.
func mixColorAlpha(target, source []float32, mixes []mix) {
	for x, w := range mixes {
		var r, g, b, a, gamma float64
		for _, t := range w.taps {
			p := source[t.pixel*4 : t.pixel*4+4 : t.pixel*4+4]
			weight := t.weight * unit * float64(p[3])
			r += float64(weight * float64(p[0]))
			g += float64(weight * float64(p[1]))
			b += float64(weight * float64(p[2]))
			a += float64(t.weight * float64(p[3]))
			gamma += weight
		}
		gamma = number.Reciprocal(gamma)
		q := target[x*4 : x*4+4 : x*4+4]
		q[0], q[1], q[2], q[3] = sample(gamma*r), sample(gamma*g), sample(gamma*b), sample(a)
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
		blend = weight * unit * float64(p[alpha])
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
	mixes, repeats := newMixes(k, m.Height(), height, factor)
	m, result, err := prepare(m, m.Width(), height, repeats)
	if err != nil {
		return nil, err
	}
	n, still := len(m.Channels()), copied(m, channels)
	parallel.Rows(height, func(first, last int) {
		sums, gammas := make([]float64, m.Width()*n), make([]float64, m.Width())
		for y := first; y < last; y++ {
			w := mixes[y]
			if len(w.taps) == 0 {
				continue
			}
			clear(sums)
			clear(gammas)
			mixRows(sums, gammas, m, w.taps)
			target := result.Row(y)
			storeRow(target, sums, gammas, m)
			for _, first := range still {
				source := m.Row(w.nearest)
				for i := first; i < len(target); i += n {
					target[i] = source[i]
				}
			}
			source := m.Row(w.nearest)
			keepNearest(target, m, func(x int) []float32 { return source[x*n:] })
		}
	})
	return result, nil
}

// mixRows calculates a row from the rows of the input.
//
// Parameters:
//   - sums: the sums of the channels for each pixel. The function adds to them.
//   - gammas: the sum of the weights from [addPixel] for each pixel.
//   - m: the input.
//   - taps: the rows of the input and their weights.
func mixRows(sums, gammas []float64, m *raster.Image, taps []tap) {
	n, alpha, colors := len(m.Channels()), m.Offset(raster.Alpha), len(m.Space.Channels())
	if alpha >= 0 {
		for _, t := range taps {
			row := m.Row(t.pixel)
			for x := range gammas {
				gammas[x] += addPixel(sums[x*n:x*n+n], row[x*n:x*n+n], t.weight, colors, alpha)
			}
		}
		return
	}
	// Four rows at a time need fewer accesses to the memory. The order of the additions stays the same.
	for ; len(taps) >= 4; taps = taps[4:] {
		a, b, c, d := m.Row(taps[0].pixel), m.Row(taps[1].pixel), m.Row(taps[2].pixel), m.Row(taps[3].pixel)
		wa, wb, wc, wd := taps[0].weight, taps[1].weight, taps[2].weight, taps[3].weight
		a, b, c, d = a[:len(sums)], b[:len(sums)], c[:len(sums)], d[:len(sums)]
		for i, sum := range sums {
			sum += float64(wa * float64(a[i]))
			sum += float64(wb * float64(b[i]))
			sum += float64(wc * float64(c[i]))
			sum += float64(wd * float64(d[i]))
			sums[i] = sum
		}
	}
	for _, t := range taps {
		for i, v := range m.Row(t.pixel) {
			sums[i] += float64(t.weight * float64(v))
		}
	}
}

// storeRow writes the sums of [mixRows] to a row.
//
// Parameters:
//   - target: the row.
//   - sums, gammas: refer to [mixRows].
//   - m: an image with the channels of the row.
func storeRow(target []float32, sums, gammas []float64, m *raster.Image) {
	n, alpha, colors := len(m.Channels()), m.Offset(raster.Alpha), len(m.Space.Channels())
	if alpha < 0 {
		for i, v := range sums {
			target[i] = sample(v)
		}
		return
	}
	for x, gamma := range gammas {
		store(target[x*n:x*n+n], sums[x*n:x*n+n], gamma, colors, alpha)
	}
}

// sample is the same as [raster.Sample].
func sample(v float64) float32 { return raster.Sample(v) }

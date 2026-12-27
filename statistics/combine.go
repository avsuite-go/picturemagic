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

// Changed: ported to Go from EvaluateImages in MagickCore/statistic.c in ImageMagick 7.1.2-39.

package statistics

import (
	"cmp"
	"math"
	"slices"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// Layer is one image for [Combine], with its settings.
type Layer struct {
	*raster.Image
	FilterOptions
}

// member is a [Layer] while [Combine] reads it. All goroutines use the same members.
type member struct {
	*transform.View
	from []int // For each channel of the result, the position in a pixel of the layer. It is negative if there is no such channel.
	step int   // The number of channels of the layer.
}

// Combine calculates one image from the pixels at the same position in several images. The result has the size of the largest image. It
// has the channels and the metadata of the first image that has the most channels. A channel that is not in the selection of this
// image becomes 0.
//
// Parameters:
//   - layers: one or more images. They do not change.
//   - operator: the calculation. It uses the sample of an image and the result of the images before it.
//   - seed: the number for the noise operators. Refer to [colors.NoiseOptions].
//
// The second result is the position of the image that gives the channels and the metadata.
func Combine(layers []Layer, operator colors.Operator, seed *uint64) (*raster.Image, int, error) {
	base, width, height := 0, 0, 0
	members := make([]member, len(layers))
	for i, l := range layers {
		view, err := transform.NewView(l.Image, l.Virtual)
		if err != nil {
			return nil, 0, err
		}
		members[i].View = view
		width, height = max(width, l.Width()), max(height, l.Height())
		if len(view.Image().Channels()) > len(members[base].Image().Channels()) {
			base = i
		}
	}
	result, err := transform.NewScaled(members[base].Image(), width, height)
	if err != nil {
		return nil, 0, err
	}
	result.Type = raster.TypeUnknown
	for i := range members {
		m := members[i].Image()
		members[i].step = len(m.Channels())
		for j, c := range result.Channels() {
			from := -1
			// Without the median, the C program examines only as many channels as the layer has.
			if layers[i].FilterOptions.Channels.Has(c) && layers[base].FilterOptions.Channels.Has(c) && (operator == colors.OpMedian || j < members[i].step) {
				if from = m.Offset(c); from < 0 && c < raster.Black {
					from = 0 // A gray image has the same sample for red, green and blue.
				}
			}
			members[i].from = append(members[i].from, from)
		}
	}
	work := func(y, end int) {
		combine := sequence(members, operator, seed)
		if operator == colors.OpMedian {
			combine = middle(members, len(result.Channels()))
		}
		for ; y < end; y++ {
			combine(result.Row(y), y)
		}
	}
	if operator.IsNoise() && seed != nil { // One generator makes all numbers. Thus the result is the same for each number of processors.
		work(0, height)
	} else {
		parallel.Rows(height, work)
	}
	return result, base, nil
}

// sequence returns a function that calculates one row with one image after the other. Each goroutine must have its own function.
//
// Parameters:
//   - members: the images.
//   - operator, seed: refer to [Combine].
func sequence(members []member, operator colors.Operator, seed *uint64) func(result []float32, y int) {
	calculate, finish := colors.Calculation(operator, seed), func(v float64) float64 { return v }
	count := float64(len(members))
	switch operator {
	case colors.OpMean:
		calculate = colors.Calculation(colors.OpAdd, nil)
		finish = func(v float64) float64 { return v / count }
	case colors.OpMultiply:
		finish = func(v float64) float64 {
			for range len(members) - 1 {
				v *= 1.0 / raster.Max
			}
			return v
		}
	case colors.OpRootMeanSquare:
		finish = func(v float64) float64 { return math.Sqrt(v / count) }
	}
	var row []float32
	var values []float64
	return func(result []float32, y int) {
		if values == nil {
			values = make([]float64, len(result))
		}
		clear(values)
		for i, m := range members {
			n := len(m.from)
			row = slices.Grow(row[:0], len(result)/n*m.step)[:len(result)/n*m.step]
			m.Read(row, 0, y)
			for p, q := row, values; len(q) >= n; p, q = p[m.step:], q[n:] {
				for c, from := range m.from {
					switch {
					case from < 0:
					case i == 0: // The first image has no operator. Thus "RootMeanSquare" does not square its samples.
						q[c] = float64(p[from])
					default:
						q[c] = calculate(float64(p[from]), q[c])
					}
				}
			}
		}
		for i, v := range values {
			result[i] = store(finish(v))
		}
	}
}

// middle returns a function that calculates one row with the median. It puts the pixels in the order of the sum of their channels, and
// uses all channels of the pixel in the middle. Each goroutine must have its own function.
//
// Parameters:
//   - members: the images.
//   - n: the number of channels of the result.
func middle(members []member, n int) func(result []float32, y int) {
	rows, pixels := make([][]float32, len(members)), make([][]float64, len(members))
	for i := range pixels {
		pixels[i] = make([]float64, n)
	}
	return func(result []float32, y int) {
		for i, m := range members {
			if rows[i] == nil {
				rows[i] = make([]float32, len(result)/n*m.step)
			}
			m.Read(rows[i], 0, y)
		}
		for x := range len(result) / n {
			for i, m := range members {
				clear(pixels[i])
				for c, from := range m.from {
					if from >= 0 {
						pixels[i][c] = float64(rows[i][x*m.step+from])
					}
				}
			}
			// The sort is stable, as in the C program. Thus the result is the same for pixels with equal sums.
			slices.SortStableFunc(pixels, func(a, b []float64) int {
				distance := 0.0
				for c := range a {
					distance += a[c] - b[c]
				}
				return cmp.Compare(distance, 0)
			})
			for c, v := range pixels[len(pixels)/2] {
				result[x*n+c] = store(v)
			}
		}
	}
}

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

// Changed: ported to Go from StatisticImage in MagickCore/statistic.c in ImageMagick 7.1.2-39.

package statistics

import (
	"math"
	"slices"
	"strings"

	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// Kind is a value that [Filter] calculates from the samples near a pixel.
type Kind uint8

// These are the values of [Kind]. Median, Mode and NonPeak round the samples to integers with 16 bits.
const (
	KindUnknown       Kind = iota // The same as Mean.
	Contrast                      // The difference between the maximum and the minimum, as a part of their sum.
	Gradient                      // The difference between the maximum and the minimum.
	Maximum                       // The highest sample.
	Mean                          // The sum of the samples, divided by their number.
	Median                        // The sample in the middle, if they are in order.
	Minimum                       // The lowest sample.
	Mode                          // The most frequent sample.
	NonPeak                       // The median, but not the lowest or the highest of the different samples.
	RootMeanSquare                // The square root of the mean of the squares.
	StandardDeviation             // The square root of the mean of the squares of the differences from the mean.
)

// kinds has the names that ImageMagick uses.
var kinds = []string{"Undefined", "Contrast", "Gradient", "Maximum", "Mean", "Median", "Minimum", "Mode", "NonPeak", "RootMeanSquare",
	"StandardDeviation"}

// String returns the name that ImageMagick uses.
func (k Kind) String() string { return kinds[min(int(k), len(kinds)-1)] }

// ParseKind returns the value with a name. The second result tells if the name is known. The function ignores the case of the letters.
func ParseKind(text string) (Kind, bool) {
	i := slices.IndexFunc(kinds, func(name string) bool { return strings.EqualFold(name, text) })
	return Kind(max(i, 0)), i >= 0
}

// FilterOptions has the settings of [Filter].
type FilterOptions struct {
	Channels raster.Selection
	Virtual  transform.VirtualPixel // The method for the positions outside of the image.
}

// line calculates one row of the result. Each goroutine has its own.
type line interface {
	// calculate writes the results for some channels.
	//
	// Parameters:
	//   - rows: the samples near the pixels of the row.
	//   - result: the destination. It has the same number of channels.
	calculate(rows [][]float32, result []float32)
}

// area is the shape of the samples that a [line] uses.
type area struct {
	width, height int   // The number of pixels near a pixel, with the pixel itself.
	step          int   // The number of channels.
	channels      []int // The positions of the channels to calculate.
}

// Filter replaces each sample with a value that it calculates from the samples in a rectangle around it.
//
// Parameters:
//   - m: the image. It does not change.
//   - kind: the value.
//   - width, height: the size of the rectangle in pixels. The value 0 is the same as 1.
//   - o: the settings.
func Filter(m *raster.Image, kind Kind, width, height int, o FilterOptions) (*raster.Image, error) {
	view, err := transform.NewView(m, o.Virtual)
	if err != nil {
		return nil, err
	}
	m = view.Image() // The method for the positions outside can add channels. There is no palette.
	width, height = max(width, 1), max(height, 1)
	// The rows below have more pixels than the image. This examines if their size is possible.
	if width > math.MaxInt/8/len(m.Channels())/height-m.Width() {
		return nil, raster.ErrSize
	}
	result, err := m.NewLike(m.Width(), m.Height())
	if err != nil {
		return nil, err
	}
	result.Type = raster.TypeUnknown
	a := area{width: width, height: height, step: len(m.Channels()), channels: m.Offsets(o.Channels)}
	parallel.Rows(m.Height(), func(y, end int) {
		window, line := view.Window(-(width/2), m.Width()+width-1, height), newLine(kind, a)
		for ; y < end; y++ {
			row := result.Row(y)
			copy(row, m.Row(y)) // The channels that are not in the selection do not change.
			line.calculate(window.Rows(y-height/2), row)
			if m.WriteMask != nil {
				keepWritable(m, row, y)
			}
		}
	})
	return result, nil
}

// keepWritable gives the old samples to the pixels that an operation can change. ImageMagick does this, thus the mask must be between
// gray and white for an effect.
//
// Parameters:
//   - m: the image with the write mask.
//   - row: the row of the result.
//   - y: the number of the row.
func keepWritable(m *raster.Image, row []float32, y int) {
	n, old := len(m.Channels()), m.Row(y)
	for x, v := range m.WriteMask[y*m.Width() : (y+1)*m.Width()] {
		if v <= raster.Max/2 {
			copy(row[x*n:x*n+n], old[x*n:])
		}
	}
}

// newLine makes the calculation for a value.
func newLine(kind Kind, a area) line {
	switch kind {
	case Median, Mode, NonPeak:
		get := map[Kind]func(*order, int) uint16{Median: (*order).median, Mode: (*order).mode, NonPeak: (*order).nonPeak}[kind]
		return &ranked{area: a, order: new(order), get: get}
	case Contrast, Gradient, Maximum, Minimum:
		return &extremes{area: a, get: map[Kind]func(low, high float64) float64{
			Contrast: func(low, high float64) float64 {
				return raster.Max * math.Abs(float64((high-low)*number.Reciprocal(high+low)))
			},
			Gradient: func(low, high float64) float64 { return math.Abs(high - low) },
			Maximum:  func(_, high float64) float64 { return high },
			Minimum:  func(low, _ float64) float64 { return low },
		}[kind]}
	}
	count := float64(a.width) * float64(a.height)
	get := func(sum, _ float64) float64 { return sum / count }
	switch kind {
	case RootMeanSquare:
		get = func(_, squares float64) float64 { return math.Sqrt(squares / count) }
	case StandardDeviation:
		get = func(sum, squares float64) float64 {
			return math.Sqrt(squares/count - float64(sum/count*sum/count))
		}
	}
	return &sums{area: a, get: get}
}

// store changes a result to a sample. A result without a value becomes 0.
func store(v float64) float32 {
	if v != v {
		return 0
	}
	return float32(v)
}

// sums calculates values from the sum of the samples and the sum of their squares.
type sums struct {
	area
	get          func(sum, squares float64) float64
	sum, squares []float64 // The sums of the samples above each other.
}

// calculate is described in [line].
func (s *sums) calculate(rows [][]float32, result []float32) {
	n := len(rows[0])
	if s.sum == nil {
		s.sum, s.squares = make([]float64, n), make([]float64, n)
	}
	clear(s.sum)
	clear(s.squares)
	sum, squares := s.sum[:n], s.squares[:n]
	for _, row := range rows {
		for i, v := range row[:n] {
			sum[i] += float64(v)
			squares[i] += float64(float64(v) * float64(v))
		}
	}
	for _, c := range s.channels {
		for i := c; i < len(result); i += s.step {
			var a, b float64
			for j := i; j < i+s.width*s.step; j += s.step {
				a, b = a+sum[j], b+squares[j]
			}
			result[i] = store(s.get(a, b))
		}
	}
}

// extremes calculates values from the lowest and the highest sample.
type extremes struct {
	area
	get       func(low, high float64) float64
	low, high []float32 // The extremes of the samples above each other.
}

// calculate is described in [line].
func (e *extremes) calculate(rows [][]float32, result []float32) {
	e.low, e.high = append(e.low[:0], rows[0]...), append(e.high[:0], rows[0]...)
	for _, row := range rows[1:] {
		low, high := e.low[:len(row)], e.high[:len(row)]
		for i, v := range row {
			low[i], high[i] = min(low[i], v), max(high[i], v)
		}
	}
	for _, c := range e.channels {
		for i := c; i < len(result); i += e.step {
			low, high := e.low[i], e.high[i]
			for j := i + e.step; j < i+e.width*e.step; j += e.step {
				low, high = min(low, e.low[j]), max(high, e.high[j])
			}
			result[i] = store(e.get(float64(low), float64(high)))
		}
	}
}

// ranked calculates values from the order of the samples.
type ranked struct {
	area
	order *order
	get   func(o *order, count int) uint16
}

// calculate is described in [line]. For each step to the right, it adds one column of samples and removes one.
func (r *ranked) calculate(rows [][]float32, result []float32) {
	o, wide := r.order, r.width*r.step
	for _, c := range r.channels {
		for _, row := range rows {
			for i := c; i < wide; i += r.step {
				o.add(raster.To16(row[i]))
			}
		}
		for i := c; ; i += r.step {
			result[i] = float32(r.get(o, r.width*r.height))
			if i+r.step >= len(result) {
				// The order must be empty for the next channel.
				for _, row := range rows {
					for j := i; j < i+wide; j += r.step {
						o.remove(raster.To16(row[j]))
					}
				}
				break
			}
			for _, row := range rows {
				o.add(raster.To16(row[i+wide]))
				o.remove(raster.To16(row[i]))
			}
		}
	}
}

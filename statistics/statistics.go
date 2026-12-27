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

// Changed: ported to Go from GetImageStatistics in MagickCore/statistic.c and GetImageDepth in MagickCore/attribute.c in
// ImageMagick 7.1.2-39.

// Package statistics measures the samples and the colors of an image. It also makes images from the statistics of adjacent pixels, or of
// the pixels of several images. The functions do not change their input.
package statistics

import (
	"math"
	"slices"

	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
)

// bins is the number of groups of samples for the entropy and the median.
const bins = 65536

// Values has the results for one channel, or the mean of the results for all channels.
type Values struct {
	Depth     int     // The number of bits that can store the samples without a change.
	Min, Max  float64 // The range of the samples.
	Mean      float64
	Median    float64
	Deviation float64 // The standard deviation.
	Kurtosis  float64
	Skewness  float64
	Entropy   float64 // The quantity of information, from 0 to 1.
}

// Channel has the results for one channel.
type Channel struct {
	Channel raster.Channel
	Values
}

// Statistics has the results for an image.
type Statistics struct {
	Channels []Channel // The selected channels in the order of the image. [raster.Index] is not there.
	Overall  Values    // The mean of the channels. Depth, Min and Max are for the samples of all channels.
}

// Of returns the statistics of an image. It uses only the pixels that the read mask accepts. If the selection has no channel of the image, the values are 0, but the range is empty.
//
// Parameters:
//   - m: the image.
//   - selection: the channels to measure.
func Of(m *raster.Image, selection raster.Selection) Statistics {
	m = m.Visible()
	var s Statistics
	s.Overall = Values{Depth: 1, Min: math.MaxFloat64, Max: -math.MaxFloat64}
	for i, c := range m.Channels() {
		if selection.Has(c) {
			s.Channels = append(s.Channels, Channel{Channel: c, Values: measure(m, i)})
		}
	}
	all, count := &s.Overall, float64(len(s.Channels))
	for _, c := range s.Channels {
		all.Depth, all.Min, all.Max = max(all.Depth, c.Depth), min(all.Min, c.Min), max(all.Max, c.Max)
		all.Mean += c.Mean / count
		all.Median += c.Median / count
		all.Deviation += c.Deviation / count
		all.Kurtosis += c.Kurtosis / count
		all.Skewness += c.Skewness / count
		all.Entropy += c.Entropy / count
	}
	return s
}

// row has the sums for one row of an image. Sums for full rows give the same result for each number of processors.
type row struct {
	low, high        float32
	sum              float64
	two, three, four float64 // The sums of the powers of the differences from the mean.
}

// measure returns the statistics of one channel.
//
// Parameters:
//   - m: the image.
//   - channel: the position of the channel in a pixel.
func measure(m *raster.Image, channel int) Values {
	if m.Width() == 0 { // The read mask accepts no pixel.
		return Values{Depth: 1, Min: math.MaxFloat64, Max: -math.MaxFloat64}
	}
	rows, low, high, mean := total(m, channel)
	count := float64(m.Width()) * float64(m.Height())
	v := Values{Depth: depthOf(m, channel), Min: float64(low), Max: float64(high)}
	if low == high {
		v.Mean, v.Median = mean, mean
		return v
	}
	v.Mean = mean
	v.moments(m, rows, channel, count)
	v.distribution(m, channel, count)
	return v
}

// MeanOf returns the mean of the samples of one channel. It uses only the pixels that the read mask accepts. If there are none, the
// result is 0.
//
// Parameters:
//   - channel: the position of the channel in a pixel.
func MeanOf(m *raster.Image, channel int) float64 {
	if m = m.Visible(); m.Width() == 0 {
		return 0
	}
	_, _, _, mean := total(m, channel)
	return mean
}

// total returns the sum of each row, and the range and the mean of all samples.
//
// Parameters:
//   - channel: the position of the channel in a pixel.
func total(m *raster.Image, channel int) (rows []row, low, high float32, mean float64) {
	step := len(m.Channels())
	rows = make([]row, m.Height())
	parallel.Rows(m.Height(), func(from, to int) {
		for y := from; y < to; y++ {
			samples := m.Row(y)[channel:]
			r := row{low: samples[0], high: samples[0]}
			for i := 0; i < len(samples); i += step {
				v := samples[i]
				r.low, r.high, r.sum = min(r.low, v), max(r.high, v), r.sum+float64(v)
			}
			rows[y] = r
		}
	})
	sum := 0.0
	low, high = rows[0].low, rows[0].high
	for _, r := range rows {
		low, high, sum = min(low, r.low), max(high, r.high), sum+r.sum
	}
	if low == high {
		return rows, low, high, float64(low)
	}
	return rows, low, high, sum / (float64(m.Width()) * float64(m.Height()))
}

// moments calculates the values that use the differences from the mean.
//
// Parameters:
//   - m: the image.
//   - rows: the memory for the sums of the rows.
//   - channel: the position of the channel in a pixel.
//   - count: the number of pixels.
func (v *Values) moments(m *raster.Image, rows []row, channel int, count float64) {
	step := len(m.Channels())
	parallel.Rows(m.Height(), func(from, to int) {
		for y := from; y < to; y++ {
			samples := m.Row(y)[channel:]
			var two, three, four float64
			for i := 0; i < len(samples); i += step {
				d := float64(samples[i]) - v.Mean
				square := float64(d * d)
				two += square
				three += float64(square * d)
				four += float64(square * square)
			}
			rows[y].two, rows[y].three, rows[y].four = two, three, four
		}
	})
	var two, three, four float64
	for _, r := range rows {
		two, three, four = two+r.two, three+r.three, four+r.four
	}
	correction := count / (count - 1)
	v.Deviation = math.Sqrt(two / (count - 1))
	v.Skewness = math.Sqrt(count) * three / math.Pow(two*correction, 1.5)
	v.Kurtosis = count*four/(two*two*correction*correction) - 3
}

// distribution calculates the entropy and the median.
//
// Parameters:
//   - m: the image.
//   - channel: the position of the channel in a pixel.
//   - count: the number of pixels.
func (v *Values) distribution(m *raster.Image, channel int, count float64) {
	groups, step := make([]int, bins), len(m.Channels())
	for i := channel; i < len(m.Pix); i += step {
		groups[raster.To16(m.Pix[i])]++
	}
	used := 0
	for _, n := range groups {
		if n > 0 {
			used++
		}
	}
	if used > 1 {
		scale := 1 / math.Log2(float64(used))
		for _, n := range groups {
			if n > 0 {
				part := float64(n) / count
				v.Entropy -= float64(part * math.Log2(part) * scale)
			}
		}
	}
	// The median is in the first group that has half of the samples in it or before it. Only that group needs a sort.
	middle, group := (m.Width()*m.Height()-1)/2, 0
	for middle >= groups[group] {
		middle -= groups[group]
		group++
	}
	members := make([]float32, 0, groups[group])
	for i := channel; i < len(m.Pix); i += step {
		if int(raster.To16(m.Pix[i])) == group {
			members = append(members, m.Pix[i])
		}
	}
	slices.Sort(members)
	v.Median = float64(members[middle])
}

// Range returns the lowest and the highest sample. As in ImageMagick, the read mask has no effect.
//
// Parameters:
//   - m: the image.
//   - selection: the channels to measure.
func Range(m *raster.Image, selection raster.Selection) (low, high float64) {
	low, high = math.MaxFloat64, -math.MaxFloat64
	for i, c := range m.Channels() {
		if !selection.Has(c) {
			continue
		}
		for j := i; j < len(m.Pix); j += len(m.Channels()) {
			low, high = min(low, float64(m.Pix[j])), max(high, float64(m.Pix[j]))
		}
	}
	return low, high
}

// Depth returns the number of bits that can store all samples of an image without a change. For an image with a palette and without
// alpha, it is the number for the colors in the palette.
//
// Parameters:
//   - m: the image.
//   - selection: the channels to examine.
func Depth(m *raster.Image, selection raster.Selection) int {
	if m.Has(raster.Index) && !m.Has(raster.Alpha) {
		depth := 1
		for _, c := range m.Palette {
			for depth < 16 && !((fits(c.Red, depth) || !selection.Has(raster.Red)) && (fits(c.Green, depth) || !selection.Has(raster.Green)) &&
				(fits(c.Blue, depth) || !selection.Has(raster.Blue))) {
				depth++
			}
		}
		return depth
	}
	var channels []int
	for i, c := range m.Channels() {
		if selection.Has(c) {
			channels = append(channels, i)
		}
	}
	return depthOf(m, channels...)
}

// depthOf returns the number of bits that can store the samples of some channels without a change. The result can depend on the
// order of the samples, because a sample that fits in 2 bits does not always fit in 3 bits. Thus the function uses one processor.
//
// Parameters:
//   - m: the image.
//   - channels: the positions of the channels in a pixel.
func depthOf(m *raster.Image, channels ...int) int {
	depth, step := 1, len(m.Channels())
	last := make([]float32, step)
	for p := m.Pix; len(p) >= step; p = p[step:] {
		for _, i := range channels {
			if p[i] == last[i] {
				continue
			}
			for !fits(p[i], depth) {
				if depth++; depth == 16 {
					return depth
				}
				clear(last) // The value 0 fits in each depth. Other values must be examined for the new depth.
			}
			last[i] = p[i]
		}
	}
	return depth
}

// ranges has the numbers that [fits] uses for each depth from 1 to 16.
var ranges = func() (table [17]struct{ perSample, inverse float64 }) {
	for depth := 1; depth < len(table); depth++ {
		limit := float64(raster.DepthMax(depth))
		table[depth].perSample, table[depth].inverse = limit/raster.Max, 1/limit
	}
	return table
}()

// fits tells if an integer can store a sample without a change.
//
// Parameters:
//   - v: the sample.
//   - depth: the number of bits of the integer.
func fits(v float32, depth int) bool {
	// This calculation is the same as in raster.FromRange, but the divisions are only in the table. The number is not important if
	// the sample does not fit, and thus the rounding of raster.ToRange is not necessary.
	r := &ranges[depth]
	n := float64(int64(float64(v)*r.perSample + 0.5))
	return v <= raster.Max && v == float32(raster.Max*float64(n*r.inverse))
}

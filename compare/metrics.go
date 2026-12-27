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

// Changed: ported to Go from MagickCore/compare.c in ImageMagick 7.1.2-39.

package compare

import (
	"math"
	"strings"

	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/statistics"
)

const (
	epsilon = 1e-12
	unit    = 1.0 / raster.Max // The factor from a sample to the range from 0 to 1.
)

// Metric is a method to measure the difference between two images.
type Metric uint8

// The metrics. With [Undefined], the result is the same as with [RootMeanSquared].
const (
	Undefined Metric = iota
	Absolute
	DotProductCorrelation
	StructuralDissimilarity
	Fuzz
	MeanAbsolute
	MeanPerPixel
	MeanSquared
	NormalizedCrossCorrelation
	PeakAbsolute
	DifferentPixels
	PhaseCorrelation
	PerceptualHash
	PeakSignalToNoise
	RootMeanSquared
	StructuralSimilarity
)

// metrics has the names that ImageMagick uses, and the functions.
var metrics = [...]struct {
	name    string
	measure func(p *pair, o *Options) (Result, error)
}{
	Undefined:                  {"Undefined", errorMetric(rootMeanSquared)},
	Absolute:                   {"AE", errorMetric(absolute)},
	DotProductCorrelation:      {"DPC", correlation},
	StructuralDissimilarity:    {"DSSIM", unlikeness},
	Fuzz:                       {"Fuzz", errorMetric(fuzz)},
	MeanAbsolute:               {"MAE", errorMetric(meanAbsolute)},
	MeanPerPixel:               {"MEPP", errorMetric(meanAbsolute)},
	MeanSquared:                {"MSE", errorMetric(meanSquared)},
	NormalizedCrossCorrelation: {"NCC", correlation},
	PeakAbsolute:               {"PAE", errorMetric(peak)},
	DifferentPixels:            {"PDC", errorMetric(differentPixels)},
	PhaseCorrelation:           {"PHASE", edges},
	PerceptualHash:             {"PHASH", perceptual},
	PeakSignalToNoise:          {"PSNR", errorMetric(peakSignalToNoise)},
	RootMeanSquared:            {"RMSE", errorMetric(rootMeanSquared)},
	StructuralSimilarity:       {"SSIM", structure},
}

// String returns the name that ImageMagick uses.
func (m Metric) String() string { return metrics[m].name }

// ParseMetric returns the metric with a name. The second result tells if the name is known. The function ignores the case of the
// letters.
func ParseMetric(text string) (Metric, bool) {
	for i := range metrics {
		if strings.EqualFold(metrics[i].name, text) {
			return Metric(i), true
		}
	}
	return Undefined, false
}

// Result is the distance between two images. If the images are equal, all values are 0. The only exception is [PeakSignalToNoise],
// which is then 1.
type Result struct {
	Channels []raster.Channel // The compared channels.
	Values   []float64        // One distance for each compared channel.
	Overall  float64          // The distance for all channels.

	MeanSquare float64 // For [MeanPerPixel], the sum of the squared differences of the channels, as a mean of the pixels.
	Largest    float64 // For [MeanPerPixel], the largest difference.
}

// change replaces all distances. A distance that is almost 0 or that is not a number becomes 0.
//
// Parameters:
//   - f: calculates the new distance from the old one.
func (r *Result) change(f func(float64) float64) {
	safe := func(v float64) float64 {
		if v = f(v); math.Abs(v) >= epsilon {
			return v
		}
		return 0
	}
	r.Overall = safe(r.Overall)
	for i, v := range r.Values {
		r.Values[i] = safe(v)
	}
}

// half changes a likeness from -1 to 1 to a distance from 0 to 1. The distance of equal images is 0.
func half(v float64) float64 { return (1 - v) / 2 }

// Measure calculates the distance between two images.
//
// Parameters:
//   - first, second: the images. They do not change.
//   - metric: the method.
//   - o: the settings.
func Measure(first, second Side, metric Metric, o Options) (Result, error) {
	p, err := newPair(first, second, o)
	if err != nil {
		return Result{}, err
	}
	r, err := metrics[metric].measure(p, &o)
	if err != nil {
		return Result{}, err
	}
	r.Channels = p.channels
	switch metric {
	case DotProductCorrelation, NormalizedCrossCorrelation, PhaseCorrelation, StructuralSimilarity:
		r.change(half)
	default:
		r.change(func(v float64) float64 { return v })
	}
	return r, nil
}

// errorSum has sums of the differences between samples. The differences have the range from 0 to 1. The far samples are those that
// have a larger difference than the fuzz distance permits.
type errorSum struct {
	absolute, square       float64
	farAbsolute, farSquare float64
	far                    float64 // The number of far samples.
	largest                float64
}

// add adds one sum to a different one.
func (s *errorSum) add(more *errorSum) {
	s.absolute += more.absolute
	s.square += more.square
	s.farAbsolute += more.farAbsolute
	s.farSquare += more.farSquare
	s.far += more.far
	s.largest = max(s.largest, more.largest)
}

// errorSums has the sums for an area of the images.
type errorSums struct {
	channels  []errorSum
	farPixels float64 // The number of pixels with one or more far samples.
}

// addRow adds the differences of one row.
//
// Parameters:
//   - r: the row.
//   - limit: the largest square of the difference of two samples that are not far.
func (s *errorSums) addRow(r *row, limit float64) {
	n := len(s.channels)
	for a, b := r.a, r.b; len(a) >= n && n > 0; a, b = a[n:], b[n:] {
		pixel := 0.0
		for c := range s.channels {
			sum, d := &s.channels[c], a[c]-b[c]
			size := unit * math.Abs(d)
			square := float64(size * size)
			sum.absolute += size
			sum.square += square
			sum.largest = max(sum.largest, size)
			if !(float64(d*d) <= limit) {
				sum.farAbsolute += size
				sum.farSquare += square
				sum.far++
				pixel = 1
			}
		}
		s.farPixels += pixel
	}
}

// errorMetric makes a metric from the sums of the differences.
//
// Parameters:
//   - calculate: returns the distance. Its parameters are the sums for one channel or for all channels, the number of all far samples,
//     and the number of samples in the sums. For all channels, the number of far samples in the sums is the number of far pixels.
func errorMetric(calculate func(s *errorSum, far, samples float64) float64) func(p *pair, o *Options) (Result, error) {
	return func(p *pair, _ *Options) (Result, error) {
		n := len(p.channels)
		sums := sum(p, func() *errorSums { return &errorSums{channels: make([]errorSum, n)} },
			func(total *errorSums, r *row) { total.addRow(r, p.limit) },
			func(total, more *errorSums) {
				for c := range total.channels {
					total.channels[c].add(&more.channels[c])
				}
				total.farPixels += more.farPixels
			})
		var all errorSum
		for c := range sums.channels {
			all.add(&sums.channels[c])
		}
		area, far := float64(p.width)*float64(p.height), all.far
		result := Result{Values: make([]float64, n), MeanSquare: all.square / area, Largest: all.largest}
		for c := range sums.channels {
			result.Values[c] = calculate(&sums.channels[c], far, area)
		}
		all.far = sums.farPixels * float64(n) // The function divides it by the number of samples.
		result.Overall = calculate(&all, far, area*float64(max(n, 1)))
		return result, nil
	}
}

// The next functions calculate a distance. For the parameters, refer to [errorMetric].

func absolute(s *errorSum, _, samples float64) float64        { return s.farAbsolute / samples }
func differentPixels(s *errorSum, _, samples float64) float64 { return s.far / samples }
func fuzz(s *errorSum, far, _ float64) float64                { return s.farSquare * number.Reciprocal(far) }
func meanAbsolute(s *errorSum, _, samples float64) float64    { return s.absolute / samples }
func meanSquared(s *errorSum, _, samples float64) float64     { return s.square / samples }
func peak(s *errorSum, _, _ float64) float64                  { return s.largest }
func rootMeanSquared(s *errorSum, _, samples float64) float64 { return math.Sqrt(s.square / samples) }

// peakSignalToNoise returns a part of the largest possible ratio, which is 120 decibels.
func peakSignalToNoise(s *errorSum, _, samples float64) float64 {
	ratio := number.Reciprocal(s.square / samples)
	return math.Log10(max(ratio, math.SmallestNonzeroFloat64)) / math.Log10(1/epsilon)
}

// products has the sums of the samples of two images and of their products.
type products struct{ a, b, aa, bb, ab float64 }

// add adds one sum to a different one.
func (s *products) add(more *products) {
	s.a, s.b = s.a+more.a, s.b+more.b
	s.aa, s.bb, s.ab = s.aa+more.aa, s.bb+more.bb, s.ab+more.ab
}

// coefficient returns the correlation, from -1 to 1.
func (s *products) coefficient() float64 {
	return s.ab * number.Reciprocal(math.Sqrt(s.aa)*math.Sqrt(s.bb))
}

// correlation is the metric for [NormalizedCrossCorrelation] and [DotProductCorrelation]. The C program has two functions for these
// metrics, but the functions do the same calculation.
func correlation(p *pair, _ *Options) (Result, error) {
	for i, c := range p.channels {
		p.first.means = append(p.first.means, statistics.MeanOf(p.first.Image(), p.first.offsets[i]))
		mean := 0.0
		if p.second.Image().Has(c) { // For a gray second image, the C program has no mean for green and blue.
			mean = statistics.MeanOf(p.second.Image(), p.second.offsets[i])
		}
		p.second.means = append(p.second.means, mean)
	}
	sums := sumProducts(p)
	var all products
	result := Result{Values: make([]float64, len(sums))}
	for i := range sums {
		all.add(&sums[i])
		result.Values[i] = sums[i].coefficient()
	}
	result.Overall = all.coefficient()
	return result, nil
}

// sumProducts returns the sums of the products for each channel.
func sumProducts(p *pair) []products {
	n := len(p.channels)
	return sum(p, func() []products { return make([]products, n) },
		func(total []products, r *row) {
			for i := range total {
				var s products
				for j := i; j < len(r.a); j += n {
					a, b := unit*r.a[j], unit*r.b[j]
					s.a += a
					s.b += b
					s.aa += float64(a * a)
					s.bb += float64(b * b)
					s.ab += float64(a * b)
				}
				total[i] = s
			}
		},
		func(total, more []products) {
			for i := range total {
				total[i].add(&more[i])
			}
		})
}

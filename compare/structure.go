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

// Changed: ported to Go from MagickCore/compare.c and from GetImagePerceptualHash in MagickCore/statistic.c in ImageMagick 7.1.2-39.

package compare

import (
	"fmt"
	"math"
	"slices"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/morphology"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/statistics"
)

// Window has the settings of [StructuralSimilarity] and [StructuralDissimilarity].
type Window struct {
	Radius, Sigma float64 // The size of the area around each pixel, and the standard deviation of the weights in it.
	K1, K2        float64 // Two small numbers. They prevent a division by almost 0.
}

// UsualWindow has the usual settings.
var UsualWindow = Window{Radius: 5, Sigma: 1.5, K1: 0.01, K2: 0.03}

// UsualSpaces returns the usual color spaces for [PerceptualHash].
func UsualSpaces() []raster.Colorspace { return slices.Clone(usualSpaces) }

// usualSpaces are the color spaces of [UsualSpaces].
var usualSpaces = []raster.Colorspace{raster.XyY, raster.HSB}

// average returns a result with the mean of the distances of the channels.
func average(values []float64) Result {
	r := Result{Values: values}
	for _, v := range values {
		r.Overall += v
	}
	r.Overall /= float64(max(len(values), 1))
	return r
}

// The local values that [structure] calculates for each sample. Each value is a weighted sum in the area around the sample.
const (
	localA  = iota // The samples of the first image.
	localB         // The samples of the second image.
	localAA        // The squares of the first image.
	localBB        // The squares of the second image.
	localAB        // The products.
	locals         // The number of values.
)

// structure is the metric for [StructuralSimilarity]. It compares the means, the variances and the covariance near each pixel.
func structure(p *pair, o *Options) (Result, error) {
	w := UsualWindow
	if o.Window != nil {
		w = *o.Window
	}
	weights, err := bell(w)
	if err != nil {
		return Result{}, err
	}
	p.first.plain, p.second.plain = true, true
	n, c1, c2 := len(p.channels), w.K1*w.K1, w.K2*w.K2
	rows := make([][]float64, p.height)
	parallel.Rows(p.height, func(y, end int) {
		f := newLocalFilter(p, weights, y)
		for ; y < end; y++ {
			total := make([]float64, n)
			row := f.y - len(weights)/2
			for i, v := range f.next() {
				if !p.accepts(i/n, row) {
					continue
				}
				meanA, meanB := v[localA], v[localB]
				aa, bb, ab := float64(meanA*meanA), float64(meanB*meanB), float64(meanA*meanB)
				likeness := (2*ab + c1) * (float64(2*(v[localAB]-ab)) + c2)
				total[i%n] += float64(likeness * number.Reciprocal((aa+bb+c1)*(v[localAA]-aa+(v[localBB]-bb)+c2)))
			}
			rows[y] = total
		}
	})
	values, area := make([]float64, n), p.area()
	for _, r := range rows {
		for i, v := range r {
			values[i] += v
		}
	}
	for i := range values {
		values[i] /= area
	}
	return average(values), nil
}

// unlikeness is the metric for [StructuralDissimilarity].
func unlikeness(p *pair, o *Options) (Result, error) {
	r, err := structure(p, o)
	if err == nil {
		r.change(half)
	}
	return r, err
}

// bell returns the weights of one row for the settings. The weight of a position is the product of the weights of its row and its
// column, and thus one row is sufficient.
func bell(w Window) ([]float64, error) {
	kernels, err := morphology.ParseKernels(fmt.Sprintf("gaussian:%.17gx%.17g", w.Radius, w.Sigma))
	if err != nil {
		return nil, err
	}
	k := kernels[0]
	weights := make([]float64, k.Width)
	for i, v := range k.Values {
		weights[i%k.Width] += v
	}
	return weights, nil
}

// localFilter calculates the local values, one row after the other. It keeps the rows that are near the current row, thus it reads each
// row only once.
type localFilter struct {
	*pair
	row
	weights  []float64
	y        int                 // The next row to read.
	products [][locals]float64   // The values of one row, without weights.
	near     [][][locals]float64 // A ring of rows with the sums of the horizontal weights.
	result   [][locals]float64
}

// newLocalFilter makes a filter.
//
// Parameters:
//   - p: the images.
//   - weights: the weights for the distances in one direction.
//   - y: the first row of the result.
func newLocalFilter(p *pair, weights []float64, y int) *localFilter {
	size := p.width * len(p.channels)
	f := &localFilter{pair: p, weights: weights, y: y - len(weights)/2, near: make([][][locals]float64, len(weights)),
		products: make([][locals]float64, size+(len(weights)-1)*len(p.channels)), result: make([][locals]float64, size)}
	for i := range f.near {
		f.near[i] = make([][locals]float64, size)
	}
	for range len(weights) - 1 {
		f.advance()
	}
	return f
}

// next returns the local values for the next row. The slice is valid until the next call.
func (f *localFilter) next() [][locals]float64 {
	f.advance()
	clear(f.result)
	first := f.y - len(f.weights)
	for i, weight := range f.weights {
		gather(f.result, f.near[f.slot(first+i)], weight)
	}
	return f.result
}

// slot returns the position of a row in the ring.
func (f *localFilter) slot(y int) int { return (y + len(f.weights)) % len(f.weights) }

// advance reads one row and calculates the horizontal sums.
func (f *localFilter) advance() {
	n, more := len(f.channels), len(f.weights)-1
	f.read(&f.row, -(len(f.weights) / 2), f.y, f.width+more)
	for i, a := range f.a {
		a, b := unit*a, unit*f.b[i]
		f.products[i] = [locals]float64{a, b, float64(a * a), float64(b * b), float64(a * b)}
	}
	target := f.near[f.slot(f.y)]
	clear(target)
	for i, weight := range f.weights {
		gather(target, f.products[i*n:], weight)
	}
	f.y++
}

// gather adds values with a weight.
//
// Parameters:
//   - target: the sums.
//   - source: the values. The slice can be longer than the target.
//   - weight: the factor for all values.
func gather(target, source [][locals]float64, weight float64) {
	source = source[:len(target)]
	for i := range target {
		t, s := &target[i], &source[i]
		t[localA] += float64(weight * s[localA])
		t[localB] += float64(weight * s[localB])
		t[localAA] += float64(weight * s[localAA])
		t[localBB] += float64(weight * s[localBB])
		t[localAB] += float64(weight * s[localAB])
	}
}

// surface is the kernel that finds the edges for [PhaseCorrelation].
const surface = "LoG:0,1"

// edges is the metric for [PhaseCorrelation]. It is the correlation of the edges in the images.
func edges(p *pair, _ *Options) (Result, error) {
	kernels, err := morphology.ParseKernels(surface)
	if err != nil {
		return Result{}, err
	}
	var sides [2]Side
	for i, s := range p.sides {
		sides[i] = s
		sides[i].Image, err = morphology.Apply(s.Image, morphology.Convolve, 1, kernels, morphology.Options{Channels: s.Channels, Virtual: s.Virtual})
		if err != nil {
			return Result{}, err
		}
	}
	q, err := newPair(sides[0], sides[1], Options{})
	if err != nil {
		return Result{}, err
	}
	q.width, q.height = p.width, p.height
	q.first.plain, q.second.plain = true, true
	n := len(q.channels)
	sums := sumProducts(q)
	area, values := q.area(), make([]float64, n)
	for i := range sums {
		values[i] = sums[i].pearson(area)
	}
	return average(values), nil
}

// pearson returns the correlation of samples that can have a mean that is not 0. The result is from -1 to 1.
//
// Parameters:
//   - n: the number of samples of each image.
func (s *products) pearson(n float64) float64 {
	varianceA := float64(n*s.aa) - float64(s.a*s.a)
	varianceB := float64(n*s.bb) - float64(s.b*s.b)
	if varianceA < epsilon && varianceB < epsilon {
		if math.Abs(s.a-s.b) < epsilon {
			return 1
		}
		return 0
	}
	divisor := math.Sqrt(varianceA) * math.Sqrt(varianceB)
	if divisor < epsilon {
		return 0
	}
	return min(max((float64(n*s.ab)-float64(s.a*s.b))/divisor, -1), 1)
}

// perceptual is the metric for [PerceptualHash]. It compares the moments of the images in several color spaces.
func perceptual(p *pair, o *Options) (Result, error) {
	spaces := o.Spaces
	if spaces == nil {
		spaces = usualSpaces
	}
	values := make([]float64, len(p.channels))
	for _, space := range spaces {
		var hashes [2]func(raster.Channel) [7]float64
		for i, s := range p.sides {
			var err error
			if hashes[i], err = Hash(s, space); err != nil {
				return Result{}, err
			}
		}
		parallel.Tasks(len(values), func(i int) {
			// The C program uses the position of the channel in the image as the number of a channel.
			channel := raster.Channel(p.first.offsets[i])
			a, b := hashes[0](channel), hashes[1](channel)
			for j := range a {
				if d := b[j] - a[j]; d == d {
					values[i] += float64(d * d)
				}
			}
		})
	}
	r := average(values)
	if o.Normalize {
		r.change(func(v float64) float64 { return math.Sqrt(v / float64(len(spaces))) })
	}
	return r, nil
}

// Hash prepares the hash of an image in a color space. The result is a function that calculates the numbers of one channel.
//
// Parameters:
//   - s: the image.
//   - space: the color space.
//
// The numbers are for [PerceptualHash]. They change little if a program changes the size or the quality of the image.
func Hash(s Side, space raster.Colorspace) (func(raster.Channel) [7]float64, error) {
	m, err := morphology.Blur(s.Image, 0, 1, morphology.Options{Channels: s.Channels, Virtual: s.Virtual})
	if err != nil {
		return nil, err
	}
	if m, err = colors.Convert(m, space, colors.Options{}); err != nil {
		return nil, err
	}
	return func(channel raster.Channel) [7]float64 {
		var numbers [7]float64
		if m.Has(channel) && s.Channels.Has(channel) {
			moments := statistics.MomentsOf(m, m.Offset(channel))
			numbers = moments.Hu()
		}
		for i, v := range numbers {
			// math.Log10 is not correct for numbers that are almost 0, but math.Log2 is.
			numbers[i] = -math.Log2(max(math.Abs(v), math.SmallestNonzeroFloat64)) * (math.Ln2 / math.Ln10)
		}
		return numbers
	}, nil
}

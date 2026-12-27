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

// Changed: ported to Go from MagickCore/feature.c in ImageMagick 7.1.2-39.

package statistics

import (
	"math"
	"slices"

	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// directions are the steps from a pixel to its neighbor, in pixels for the distance 1: to the right, down, and down on the two diagonals.
var directions = [4][2]int{{1, 0}, {0, 1}, {-1, 1}, {1, 1}}

// Feature has one value for each direction: horizontal, vertical, and the diagonals to the left and to the right.
type Feature [len(directions)]float64

// Features describes the texture of a channel with the statistics of Haralick. They tell how frequently two intensities are neighbors.
type Features struct {
	AngularSecondMoment, Contrast, Correlation, SumOfSquares, InverseDifferenceMoment, SumAverage, SumVariance, SumEntropy, Entropy,
	DifferenceVariance, DifferenceEntropy, MeasureOfCorrelation1, MeasureOfCorrelation2 Feature
	// MaximumCorrelation has no value, because ImageMagick does not calculate it.
	MaximumCorrelation Feature
}

// FeaturesOf calculates the features of some channels. The result is nil if the image is not larger than the distance.
//
// Parameters:
//   - m: the image.
//   - channels: the positions of the channels in a pixel.
//   - distance: the distance between two neighbors, in pixels.
//   - virtual: the method for the neighbors outside of the image.
func FeaturesOf(m *raster.Image, channels []int, distance int, virtual transform.VirtualPixel) ([]Features, error) {
	if distance < 0 || distance >= m.Width() || distance >= m.Height() {
		return nil, nil
	}
	view, err := transform.NewView(m, virtual)
	if err != nil {
		return nil, err
	}
	planes := make([]plane, len(channels))
	levels := 0
	for i, channel := range channels {
		planes[i] = newPlane(view, m, channel)
		levels = max(levels, planes[i].levels)
	}
	result := make([]Features, len(channels))
	parallel.Tasks(len(channels)*len(directions), func(task int) {
		i, direction := task/len(directions), task%len(directions)
		dx, dy := distance*directions[direction][0], distance*directions[direction][1]
		pairs := planes[i].neighbors(levels, dx, dy)
		// The divisor counts only the pairs that are fully in the image, but the pairs at the edge are also a part of the sums.
		scale := 1 / float64(2*(m.Height()-dy)*(m.Width()-max(dx, -dx)))
		texture := newTexture(pairs, levels, scale)
		texture.features(&result[i], direction)
	})
	return result, nil
}

// plane has the ranks of the intensities in one channel. The rank is the number of the lower intensities that the channel has.
type plane struct {
	view          *transform.View
	width, height int
	offset        int     // The position of the channel in a pixel of the view.
	levels        int     // The number of the different intensities.
	table         []int32 // The rank of each intensity with 16 bits, or -1 if the channel does not have it.
}

// newPlane finds the ranks of the intensities in a channel.
//
// Parameters:
//   - view: the image with the pixels around it. Its pixels can have more channels.
//   - m: the image.
//   - channel: the position of the channel in a pixel.
func newPlane(view *transform.View, m *raster.Image, channel int) plane {
	p := plane{view: view, width: m.Width(), height: m.Height(), offset: view.Image().Offset(m.Channels()[channel]),
		table: make([]int32, raster.Max+1)}
	for i := channel; i < len(m.Pix); i += len(m.Channels()) {
		p.table[raster.To16(m.Pix[i])] = 1
	}
	for i, used := range p.table {
		p.table[i] = -1
		if used != 0 {
			p.table[i] = int32(p.levels)
			p.levels++
		}
	}
	return p
}

// read calculates the ranks of a row. A pixel outside of the image can have an intensity without a rank.
//
// Parameters:
//   - ranks: the destination.
//   - row: a buffer for the samples of the row.
//   - x, y: the position of the first pixel.
func (p *plane) read(ranks []int32, row []float32, x, y int) {
	p.view.Read(row, x, y)
	step := len(row) / len(ranks)
	for i := range ranks {
		ranks[i] = p.table[raster.To16(row[i*step+p.offset])]
	}
}

// pair is two intensities that are neighbors, and the number of the times.
type pair struct{ y, x, count int32 }

// neighbors returns the pairs of intensities, in the order of y and then x. Each pair is also there with the opposite order.
//
// Parameters:
//   - levels: a number that is larger than all ranks.
//   - dx, dy: the step to the neighbor.
func (p *plane) neighbors(levels, dx, dy int) []pair {
	list := make([][2]uint16, 0, 2*p.width*p.height)
	row := make([]float32, p.width*len(p.view.Image().Channels()))
	ranks, next := make([]int32, p.width), make([]int32, p.width)
	for y := range p.height {
		p.read(ranks, row, 0, y)
		p.read(next, row, dx, y+dy)
		for x, a := range ranks {
			if b := next[x]; b >= 0 {
				list = append(list, [2]uint16{uint16(a), uint16(b)}, [2]uint16{uint16(b), uint16(a)})
			}
		}
	}
	// Two sorts by one number are faster than a sort that compares pairs, and their time does not depend on the image.
	list = sortBy(1, sortBy(0, list, levels), levels)
	var pairs []pair
	for i, v := range list {
		if i == 0 || v != list[i-1] {
			pairs = append(pairs, pair{y: int32(v[1]), x: int32(v[0])})
		}
		pairs[len(pairs)-1].count++
	}
	return pairs
}

// sortBy sorts pairs by one of their numbers. Pairs with an equal number stay in their order.
//
// Parameters:
//   - part: the position of the number.
//   - list: the pairs.
//   - levels: a number that is larger than all numbers.
func sortBy(part int, list [][2]uint16, levels int) [][2]uint16 {
	starts := make([]int, levels+1)
	for _, p := range list {
		starts[int(p[part])+1]++
	}
	for i := range levels {
		starts[i+1] += starts[i]
	}
	result := make([][2]uint16, len(list))
	for _, p := range list {
		result[starts[p[part]]] = p
		starts[p[part]]++
	}
	return result
}

// texture has the probabilities of the pairs.
type texture struct {
	pairs   []pair
	scale   float64   // The probability of a pair that is there one time.
	density []float64 // The probability of an intensity.
}

// newTexture calculates the probability of each intensity.
//
// Parameters:
//   - pairs: the pairs.
//   - levels: the number of the intensities.
//   - scale: the probability of a pair that is there one time.
func newTexture(pairs []pair, levels int, scale float64) *texture {
	t := &texture{pairs: pairs, scale: scale, density: make([]float64, levels)}
	for _, p := range pairs {
		t.density[p.y] += t.probability(p)
	}
	return t
}

// probability returns the probability of a pair.
func (t *texture) probability(p pair) float64 { return float64(p.count) * t.scale }

// smallest is the smallest number for which [surprise] calculates the logarithm.
const smallest = 1e-11

// surprise returns the part of a probability in an entropy.
//
// Parameters:
//   - p: the probability.
//   - q: the probability for the logarithm. It is usually the same.
func surprise(p, q float64) float64 { return float64(p * math.Log2(max(q, smallest))) }

// entropy returns the entropy of a list of probabilities.
func entropy(list []float64) float64 {
	sum := 0.0
	for _, p := range list {
		sum -= surprise(p, p)
	}
	return sum
}

// features calculates all features for one direction.
//
// Parameters:
//   - f: the features to change.
//   - i: the position of the direction.
func (t *texture) features(f *Features, i int) {
	levels := len(t.density)
	n := float64(levels)
	products, mean, squares, cross := 0.0, 0.0, 0.0, 0.0
	sums, differences := make([]float64, 2*levels+2), make([]float64, levels)
	for _, p := range t.pairs {
		v, x, y := t.probability(p), int(p.x), int(p.y)
		f.AngularSecondMoment[i] += float64(v * v)
		products += float64(float64(x*y) * v)
		f.InverseDifferenceMoment[i] += v / float64((y-x)*(y-x)+1)
		f.Entropy[i] -= surprise(v, v)
		cross -= surprise(v, float64(t.density[x]*t.density[y]))
		sums[x+y+2] += v
		differences[max(y-x, x-y)] += v
	}
	for y, v := range t.density {
		mean += float64(float64(y) * v)
		squares += float64(float64(y*y) * v)
	}
	root := math.Sqrt(squares - float64(mean*mean))
	f.Correlation[i] = (products - float64(mean*mean)) / float64(root*root)
	for _, p := range t.pairs {
		d := float64(p.y) - mean + 1
		f.SumOfSquares[i] += float64(d * d * t.probability(p))
	}
	sums = sums[:2*levels] // As in ImageMagick, the pair of the two highest intensities has no effect.
	for x, v := range sums {
		f.SumAverage[i] += float64(float64(x) * v)
	}
	f.SumEntropy[i] = entropy(sums)
	for x, v := range sums {
		d := float64(x) - f.SumEntropy[i]
		f.SumVariance[i] += float64(d * d * v)
	}
	total, square := 0.0, 0.0
	for z, v := range differences {
		total += v
		square += float64(v * v)
		f.Contrast[i] += float64(float64(z*z) * v)
	}
	f.DifferenceEntropy[i] = entropy(differences)
	f.DifferenceVariance[i] = (float64(n*n*square) - float64(total*total)) / (n * n * n * n)
	single := entropy(t.density)
	f.MeasureOfCorrelation1[i] = (f.Entropy[i] - cross) / single
	f.MeasureOfCorrelation2[i] = math.Sqrt(math.Abs(1 - math.Exp(-2*(t.independent()-f.Entropy[i]))))
	f.MaximumCorrelation[i] = math.NaN()
}

// independent returns the entropy of the pairs if the neighbors did not depend on each other.
//
// Many intensities have the same probability, because it is a small number of pixels. Thus the function calculates each pair of
// different probabilities only one time. An image with 16 bits can have 65,536 intensities, but only some hundred probabilities.
func (t *texture) independent() float64 {
	type group struct{ probability, count float64 }
	var groups []group
	for i, p := range slices.Sorted(slices.Values(t.density)) {
		if i == 0 || p != groups[len(groups)-1].probability {
			groups = append(groups, group{probability: p})
		}
		groups[len(groups)-1].count++
	}
	sum := 0.0
	for _, y := range groups {
		for _, x := range groups {
			v := x.probability * y.probability
			sum -= float64(x.count * y.count * surprise(v, v))
		}
	}
	return sum
}

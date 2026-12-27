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

// Changed: ported to Go from GetImageFeatures in MagickCore/feature.c in ImageMagick 7.1.2-39.

package statistics

import (
	"math"
	"slices"

	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// Feature is one of the numbers of Haralick, which describe the texture of a channel.
type Feature int

// These are the features, in the order of the C program.
const (
	AngularSecondMoment Feature = iota
	TextureContrast
	Correlation
	SumOfSquaresVariance
	InverseDifferenceMoment
	SumAverage
	SumVariance
	SumEntropy
	TextureEntropy
	DifferenceVariance
	DifferenceEntropy
	CorrelationMeasure1
	CorrelationMeasure2
	MaximumCorrelation // This is not a number, as in the C program.
	featureCount
)

// featureNames has the names of the features in ImageMagick.
var featureNames = [featureCount]string{"Angular Second Moment", "Contrast", "Correlation", "Sum of Squares Variance",
	"Inverse Difference Moment", "Sum Average", "Sum Variance", "Sum Entropy", "Entropy", "Difference Variance", "Difference Entropy",
	"Information Measure of Correlation 1", "Information Measure of Correlation 2", "Maximum Correlation Coefficient"}

// String returns the name that ImageMagick uses.
func (f Feature) String() string { return featureNames[f] }

// Features has the features of one channel. The second index is the direction from a pixel to its neighbor: right, down, down and left,
// and down and right.
type Features [featureCount][4]float64

// FeaturesOf calculates the features of all channels of an image. The result has the order of the channels in a pixel. It is nil if
// the distance is not smaller than the image.
//
// Parameters:
//   - m: the image.
//   - distance: the distance in pixels between two neighbors.
//   - virtual: the method for the neighbors outside of the image.
func FeaturesOf(m *raster.Image, distance int, virtual transform.VirtualPixel) ([]Features, error) {
	if distance < 0 || distance >= min(m.Width(), m.Height()) {
		return nil, nil
	}
	view, err := transform.NewView(m, virtual)
	if err != nil {
		return nil, err
	}
	channels := m.Offsets(0)
	textures := make([]texture, len(channels))
	parallel.Tasks(len(channels), func(i int) { textures[i] = newTexture(m, channels[i]) })
	levels := 0
	for _, t := range textures {
		levels = max(levels, t.levels)
	}
	result := make([]Features, len(m.Channels()))
	parallel.Tasks(4*len(channels), func(task int) {
		i, direction := task/4, task%4
		dx := []int{distance, 0, -distance, distance}[direction]
		dy := []int{0, distance, distance, distance}[direction]
		for feature, v := range textures[i].features(view, dx, dy, levels) {
			result[channels[i]][feature][direction] = v
		}
	})
	return result, nil
}

// texture has the levels of the light in one channel.
type texture struct {
	*raster.Image
	channel int          // The position of the channel in a pixel.
	levels  int          // The number of different samples with 16 bits.
	number  [65536]int32 // The number of the level for each sample, or -1.
}

// newTexture gives numbers to the levels of a channel.
//
// Parameters:
//   - m: the image.
//   - channel: the position of the channel in a pixel.
func newTexture(m *raster.Image, channel int) texture {
	t := texture{Image: m, channel: channel}
	step := len(m.Channels())
	for i := channel; i < len(m.Pix); i += step {
		t.number[raster.To16(m.Pix[i])] = 1
	}
	for i, used := range t.number {
		t.number[i] = -1
		if used != 0 {
			t.number[i] = int32(t.levels)
			t.levels++
		}
	}
	return t
}

// neighbors returns the levels that are adjacent to each level. The levels adjacent to the level i are at the positions from starts[i]
// to starts[i+1]. Each pair of pixels is there two times, one time for each of its pixels.
//
// Parameters:
//   - view: the image.
//   - dx, dy: the distance from a pixel to its neighbor.
func (t *texture) neighbors(view *transform.View, dx, dy int) (starts []int, levels []uint16) {
	all := view.Image() // It can have more channels.
	step, offset := len(all.Channels()), all.Offset(t.Channels()[t.channel])
	row, other := make([]float32, t.Width()*step), make([]float32, t.Width()*step)
	pairs := func(yield func(a, b int32)) {
		for y := range t.Height() {
			view.Read(row, 0, y)
			view.Read(other, dx, y+dy)
			for i := offset; i < len(row); i += step {
				// The color of a pixel outside of the image can be a level that the image does not have.
				a, b := t.number[raster.To16(row[i])], t.number[raster.To16(other[i])]
				if a >= 0 && b >= 0 {
					yield(a, b)
				}
			}
		}
	}
	starts = make([]int, t.levels+2)
	pairs(func(a, b int32) {
		starts[a+2]++
		starts[b+2]++
	})
	for i := range starts[1:] {
		starts[i+1] += starts[i]
	}
	levels = make([]uint16, starts[len(starts)-1])
	next := starts[1:] // After the loop, each value is the start of the subsequent level.
	pairs(func(a, b int32) {
		levels[next[a]] = uint16(b)
		next[a]++
		levels[next[b]] = uint16(a)
		next[b]++
	})
	return starts[:t.levels+1], levels
}

// features calculates the features for one direction.
//
// The C program uses a matrix with a value for each pair of levels. Most values are 0 if there are many levels. Thus this function
// examines only the pairs that are in the image.
//
// Parameters:
//   - view: the image.
//   - dx, dy: the distance from a pixel to its neighbor.
//   - levels: the largest number of levels in a channel.
func (t *texture) features(view *transform.View, dx, dy, levels int) (f [featureCount]float64) {
	starts, adjacent := t.neighbors(view, dx, dy)
	scale := number.Reciprocal(2 * float64(t.Height()-dy) * float64(t.Width()-max(dx, -dx)))
	density := make([]float64, t.levels) // The part of the pairs that have a level.
	mean, squares := 0.0, 0.0
	for i := range density {
		density[i] = scale * float64(starts[i+1]-starts[i])
		mean += float64(float64(i) * density[i])
		squares += float64(float64(i) * float64(i) * density[i])
	}
	sums, differences := make([]float64, 2*levels+1), make([]float64, levels)
	counts, found := make([]int32, t.levels), make([]uint16, 0, t.levels)
	products, crossed := 0.0, 0.0
	for i := range density {
		found = found[:0]
		for _, j := range adjacent[starts[i]:starts[i+1]] {
			if counts[j] == 0 {
				found = append(found, j)
			}
			counts[j]++
		}
		for _, level := range found {
			j := int(level)
			p, distance := scale*float64(counts[j]), max(i-j, j-i)
			counts[j] = 0
			products += float64(float64(i) * float64(j) * p)
			crossed += information(p, density[i]*density[j])
			sums[i+j+2] += p
			differences[distance] += p
			f[AngularSecondMoment] += float64(p * p)
			f[InverseDifferenceMoment] += p / (float64(float64(distance)*float64(distance)) + 1)
			f[TextureEntropy] += information(p, p)
		}
	}
	variance := squares - float64(mean*mean)
	f[Correlation] = (products - float64(mean*mean)) / float64(math.Sqrt(variance)*math.Sqrt(variance))
	single := 0.0
	for i, p := range density {
		d := float64(i) - mean + 1
		f[SumOfSquaresVariance] += float64(d * d * p)
		single += information(p, p)
	}
	for i, p := range sums[:2*levels] { // As in the C program, the last sum has no effect.
		f[SumAverage] += float64(float64(i) * p)
		f[SumEntropy] += information(p, p)
	}
	for i, p := range sums[:2*levels] {
		d := float64(i) - f[SumEntropy] // The C program uses the entropy, and not the average.
		f[SumVariance] += float64(d * d * p)
	}
	total, power := 0.0, 0.0
	for i, p := range differences {
		total += p
		power += float64(p * p)
		f[TextureContrast] += float64(float64(i) * float64(i) * p)
		f[DifferenceEntropy] += information(p, p)
	}
	area := float64(levels) * float64(levels)
	f[DifferenceVariance] = (float64(area*power) - float64(total*total)) / float64(area*area)
	f[CorrelationMeasure1] = (f[TextureEntropy] - crossed) / single
	f[CorrelationMeasure2] = math.Sqrt(math.Abs(1 - math.Exp(-2*(independent(density)-f[TextureEntropy]))))
	f[MaximumCorrelation] = math.NaN()
	return f
}

// independent returns the entropy of the pairs if the two levels of a pair do not depend on each other.
//
// Many levels have the same density, because a density is a small integer with a factor. The function examines each pair of different
// densities only one time.
//
// Parameters:
//   - density: the part of the pairs that have each level.
func independent(density []float64) float64 {
	type group struct{ density, count float64 }
	var groups []group
	for _, p := range slices.Sorted(slices.Values(density)) {
		if n := len(groups); n == 0 || groups[n-1].density != p {
			groups = append(groups, group{density: p})
		}
		groups[len(groups)-1].count++
	}
	entropy := 0.0
	for i, a := range groups {
		for _, b := range groups[:i] {
			p := float64(a.density * b.density)
			entropy += float64(2 * a.count * b.count * information(p, p))
		}
		p := float64(a.density * a.density)
		entropy += float64(a.count * a.count * information(p, p))
	}
	return entropy
}

// information returns a term of an entropy in bits.
//
// Parameters:
//   - weight: the probability of the term.
//   - p: the probability for the logarithm. If it is almost 0, the function uses a larger one.
func information(weight, p float64) float64 { return -float64(weight * math.Log2(max(p, 1e-11))) }

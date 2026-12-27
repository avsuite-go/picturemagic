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

// Changed: ported to Go from MotionBlurImage and RotationalBlurImage in MagickCore/effect.c in ImageMagick 7.1.2-39.

package effects

import (
	"math"
	"slices"

	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/internal/rows"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// average adds samples with weights. If the image has an alpha channel, the weight of a color also depends on the alpha value.
type average struct {
	n, alpha int       // The number of channels, and the position of the alpha channel or a negative number.
	offsets  []int     // The channels that change.
	sums     []float64 // The sums of the samples of one or more pixels.
	weights  []float64 // The sums of the weights of the colors, one for each pixel.
}

// newAverage prepares the calculation.
//
// Parameters:
//   - m: the image.
//   - pixels: the number of pixels of the result that the program calculates at the same time.
//   - channels: the channels that change.
func newAverage(m *raster.Image, pixels int, channels raster.Selection) *average {
	n := len(m.Channels())
	return &average{n: n, alpha: m.Offset(raster.Alpha), offsets: m.Offsets(channels), sums: make([]float64, pixels*n), weights: make([]float64, pixels)}
}

// reset starts a new calculation.
func (a *average) reset() {
	clear(a.sums)
	clear(a.weights)
}

// add adds one pixel to each sum.
//
// Parameters:
//   - row: the samples of the pixels.
//   - weight: their weight.
func (a *average) add(row []float32, weight float64) {
	if a.alpha < 0 {
		row = row[:len(a.sums)]
		for i := range a.sums {
			a.sums[i] += float64(weight * float64(row[i]))
		}
		return
	}
	for x := range a.weights {
		p, sums := row[x*a.n:(x+1)*a.n], a.sums[x*a.n:(x+1)*a.n]
		share := weight * (unit * float64(p[a.alpha]))
		for i, v := range p {
			factor := share
			if i == a.alpha {
				factor = weight
			}
			sums[i] += float64(factor * float64(v))
		}
		a.weights[x] += share
	}
}

// addRows adds one pixel of each row to each sum. It is faster than [average.add] for images without alpha.
//
// Parameters:
//   - from: the rows.
//   - weights: the weight of each row.
func (a *average) addRows(from [][]float32, weights []float64) {
	if a.alpha < 0 {
		rows.MixSamples.Best(a.sums, from, weights)
		return
	}
	for i, row := range from {
		a.add(row, weights[i])
	}
}

// store writes the results.
//
// Parameters:
//   - row: the destination. The function does not change the channels that are not selected.
//   - total: the sum of the weights.
func (a *average) store(row []float32, total float64) {
	total = number.Reciprocal(total)
	if a.alpha < 0 && len(a.offsets) == a.n {
		rows.Store.Best(row, a.sums, total)
		return
	}
	for x, weight := range a.weights {
		factor := total
		if a.alpha >= 0 {
			factor = number.Reciprocal(weight)
		}
		for _, i := range a.offsets {
			if i == a.alpha {
				row[x*a.n+i] = raster.Sample(total * a.sums[x*a.n+i])
			} else {
				row[x*a.n+i] = raster.Sample(factor * a.sums[x*a.n+i])
			}
		}
	}
}

// MotionBlur blurs the image in one direction, as if the camera moved.
//
// Parameters:
//   - m: the image. It does not change.
//   - radius: the length of the blur in pixels, or 0 if the function must calculate it.
//   - sigma: the standard deviation.
//   - angle: the direction in degrees.
//   - o: the settings.
func MotionBlur(m *raster.Image, radius, sigma, angle float64, o Options) (*raster.Image, error) {
	view, err := transform.NewView(m, o.Virtual)
	if err != nil {
		return nil, err
	}
	m = view.Image()
	result := m.Clone()

	type step struct {
		x, y   int
		weight float64
	}
	steps := make([]step, lineWidth(radius, sigma))
	if math.Abs(sigma) < epsilon {
		sigma = epsilon
	}
	width, total := float64(len(steps)), 0.0
	sine, cosine := math.Sincos(radians(angle))
	sine, cosine = width*sine, width*cosine
	length := number.Hypot(sine, cosine)
	for i := range steps {
		v := float64(i)
		steps[i] = step{
			x: int(math.Ceil(v*cosine/length - 0.5)), y: int(math.Ceil(v*sine/length - 0.5)),
			weight: number.Exp(-(v*v)/(2*sigma*sigma)) / (math.Sqrt(2*math.Pi) * sigma),
		}
		total += steps[i].weight
	}
	parallel.Rows(m.Height(), func(y, end int) {
		const group = 4 // The number of rows that the program adds at the same time.
		sums, from, weights := newAverage(m, m.Width(), o.Channels), make([][]float32, group), make([]float64, group)
		for i := range from {
			from[i] = make([]float32, len(m.Row(0)))
		}
		for ; y < end; y++ {
			sums.reset()
			for part := range slices.Chunk(steps, group) {
				for i, s := range part {
					view.Read(from[i], s.x, y+s.y)
					weights[i] = s.weight / total
				}
				sums.addRows(from[:len(part)], weights[:len(part)])
			}
			sums.store(result.Row(y), 1)
		}
	})
	return result, nil
}

// RotationalBlur blurs the image along circles, as if the camera turned.
//
// Parameters:
//   - m: the image. It does not change.
//   - angle: the angle in degrees.
//   - o: the settings.
func RotationalBlur(m *raster.Image, angle float64, o Options) (*raster.Image, error) {
	view, err := transform.NewView(m, o.Virtual)
	if err != nil {
		return nil, err
	}
	m = view.Image()
	result := m.Clone()

	centerX, centerY := float64(m.Width()-1)/2, float64(m.Height()-1)/2
	radius := number.Hypot(centerX, centerY)
	angle = radians(angle)
	count := math.Abs(4 * angle * math.Sqrt(radius))
	if !(count < math.MaxInt32) {
		return nil, raster.ErrSize
	}
	type turn struct{ cosine, sine float64 }
	turns := make([]turn, int(count)+2)
	part := angle / float64(len(turns)-1)
	offset := part * float64(len(turns)-1) / 2
	for i := range turns {
		turns[i].sine, turns[i].cosine = math.Sincos(float64(part*float64(i)) - offset)
	}
	n := len(m.Channels())
	parallel.Rows(m.Height(), func(y, end int) {
		sums := newAverage(m, 1, o.Channels)
		for ; y < end; y++ {
			row := result.Row(y)
			for x := range m.Width() {
				dx, dy := float64(x)-centerX, float64(y)-centerY
				step := 1 // The pixels near the center use only some of the angles.
				if distance := number.Hypot(dx, dy); distance != 0 {
					step = max(min(int(radius/distance), len(turns)-1), 1)
				}
				sums.reset()
				used := 0.0
				for i := 0; i < len(turns); i += step {
					t := &turns[i]
					fromX := centerX + float64(dx*t.cosine) - float64(dy*t.sine) + 0.5
					fromY := centerY + float64(dx*t.sine) + float64(dy*t.cosine) + 0.5
					sums.add(view.At(int(fromX), int(fromY)), 1)
					used++
				}
				sums.store(row[x*n:], used)
			}
		}
	})
	return result, nil
}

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

// Changed: ported to Go from MorphologyPrimitive in MagickCore/morphology.c in ImageMagick 7.1.2-39.

package morphology

import (
	"math"

	"github.com/avsuite-go/picturemagic/internal/number"
	lines "github.com/avsuite-go/picturemagic/internal/rows"
	"github.com/avsuite-go/picturemagic/raster"
)

// convolve calculates the sum of the pixels multiplied by the values of the kernel. The alpha channel also is a weight for the colors.
func convolve(p *pass) func() worker {
	cells := p.cells(true, func(v float64) bool { return v != 0 })
	weights := make([]float64, len(cells))
	for i, c := range cells {
		weights[i] = c.value
	}
	if p.in.Has(raster.Alpha) && p.in.AlphaMode == raster.AlphaBlend {
		return func() worker { return p.blend(cells, weights) }
	}
	return func() worker {
		rows := p.numbers()
		sums, from := make([]float64, p.in.Width()*p.n), make([][]float64, len(cells))
		return p.eachRow(func(y int, out []float32) {
			fill(sums, p.o.Bias)
			for i, c := range cells {
				from[i] = find(p, rows, y, c, p.n)
			}
			lines.Mix.Best(sums, from, weights)
			for i, v := range sums {
				out[i] = sample(v)
			}
		})
	}
}

// blend makes a worker for [convolve] that uses alpha as a weight.
//
// Parameters:
//   - cells: the positions of the kernel values.
//   - weights: the kernel values.
func (p *pass) blend(cells []cell, weights []float64) worker {
	width, alpha := p.in.Width(), p.in.Offset(raster.Alpha)
	raw := make([]float32, p.width*p.n)
	// A row of the feed has all samples of the first channel, then all samples of the second channel, and so on. The last part is alpha
	// in the range from 0 to 1.
	rows := newFeed(p.kernel.Height, p.width*(p.n+1), func(row []float64, y int) {
		p.view.Read(raw, p.left, y)
		for channel := range p.n {
			plane := row[channel*p.width : (channel+1)*p.width]
			for i := range plane {
				plane[i] = float64(raw[i*p.n+channel])
			}
		}
		for i, v := range row[alpha*p.width : (alpha+1)*p.width] {
			row[p.n*p.width+i] = unit * v
		}
	})
	zeroSum := p.kernel.zeroSum()
	sums, total := make([][]float64, p.n), make([]float64, width)
	for i := range sums {
		sums[i] = make([]float64, width)
	}
	from, shares := make([][]float64, len(cells)), make([][]float64, len(cells))
	return p.eachRow(func(y int, out []float32) {
		for _, s := range sums {
			fill(s, p.o.Bias)
		}
		fill(total, 0)
		for i, c := range cells {
			shares[i] = rows.at(y + c.y)[c.x-p.left+p.n*p.width:]
		}
		lines.Mix.Best(total, shares, weights)
		for channel, sum := range sums {
			for i, c := range cells {
				from[i] = rows.at(y + c.y)[c.x-p.left+channel*p.width:]
			}
			if channel == alpha {
				lines.Mix.Best(sum, from, weights)
			} else {
				lines.MixShares.Best(sum, from, shares, weights)
			}
		}
		for x, v := range total {
			gamma := 1.0
			if !zeroSum && math.Abs(v) >= epsilon {
				gamma = number.Reciprocal(v)
			}
			pixel := out[x*p.n : (x+1)*p.n]
			for channel, sum := range sums {
				if channel == alpha {
					pixel[channel] = sample(sum[x])
				} else {
					pixel[channel] = sample(gamma * sum[x])
				}
			}
		}
	})
}

// fill sets all numbers of a list to a value.
func fill(list []float64, v float64) {
	for i := range list {
		list[i] = v
	}
}

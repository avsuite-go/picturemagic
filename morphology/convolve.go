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
	"slices"

	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/raster"
)

// group is the number of kernel values that one loop over a row uses. With four values, the calculation writes each sum only once for
// four additions.
const group = 4

// convolve calculates the sum of the pixels multiplied by the values of the kernel. The alpha channel also is a weight for the colors.
func convolve(p *pass) func() worker {
	cells := p.cells(true, func(v float64) bool { return v != 0 })
	for len(cells)%group != 0 {
		cells = append(cells, cell{}) // The value 0 does not change the sum.
	}
	if p.in.Has(raster.Alpha) && p.in.AlphaMode == raster.AlphaBlend {
		return func() worker { return p.blend(cells) }
	}
	return func() worker {
		rows := p.numbers()
		sums := make([]float64, p.in.Width()*p.n)
		return p.eachRow(func(y int, out []float32) {
			fill(sums, p.o.Bias)
			for part := range slices.Chunk(cells, group) {
				var from [group][]float64
				var weights [group]float64
				for i, c := range part {
					from[i], weights[i] = find(p, rows, y, c, p.n), c.value
				}
				addScaled(sums, &from, &weights)
			}
			for i, v := range sums {
				out[i] = sample(v)
			}
		})
	}
}

// blend makes a worker for [convolve] that uses alpha as a weight.
//
// Parameters:
//   - cells: the values of the kernel. Their number is a multiple of [group].
func (p *pass) blend(cells []cell) worker {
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
	var products [group][]float64
	for i := range products {
		products[i] = make([]float64, width)
	}
	return p.eachRow(func(y int, out []float32) {
		for _, s := range sums {
			fill(s, p.o.Bias)
		}
		fill(total, 0)
		for part := range slices.Chunk(cells, group) {
			var planes [group][]float64
			var weights [group]float64
			for i, c := range part {
				planes[i], weights[i] = rows.at(y + c.y)[c.x-p.left:], c.value
				multiply(products[i], planes[i][p.n*p.width:], c.value)
			}
			add(total, &products)
			for channel, sum := range sums {
				from := planes
				for i := range from {
					from[i] = from[i][channel*p.width:]
				}
				if channel == alpha {
					addScaled(sum, &from, &weights)
				} else {
					addProducts(sum, &from, &products)
				}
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

// multiply calculates out = from · weight.
func multiply(out, from []float64, weight float64) {
	from = from[:len(out)]
	for i, v := range from {
		out[i] = v * weight
	}
}

// add calculates sums = sums + from[0] + from[1] + …, in this order.
func add(sums []float64, from *[group][]float64) {
	n := len(sums)
	a, b, c, d := from[0][:n], from[1][:n], from[2][:n], from[3][:n]
	for i, v := range sums {
		sums[i] = v + a[i] + b[i] + c[i] + d[i]
	}
}

// addScaled calculates sums = sums + from[0]·weights[0] + from[1]·weights[1] + …, in this order.
func addScaled(sums []float64, from *[group][]float64, weights *[group]float64) {
	n := len(sums)
	a, b, c, d := from[0][:n], from[1][:n], from[2][:n], from[3][:n]
	k0, k1, k2, k3 := weights[0], weights[1], weights[2], weights[3]
	for i, v := range sums {
		sums[i] = v + float64(k0*a[i]) + float64(k1*b[i]) + float64(k2*c[i]) + float64(k3*d[i])
	}
}

// addProducts calculates sums = sums + from[0]·weights[0] + from[1]·weights[1] + …, in this order. Each number has its own weight.
func addProducts(sums []float64, from, weights *[group][]float64) {
	n := len(sums)
	a, b, c, d := from[0][:n], from[1][:n], from[2][:n], from[3][:n]
	k0, k1, k2, k3 := weights[0][:n], weights[1][:n], weights[2][:n], weights[3][:n]
	for i, v := range sums {
		sums[i] = v + float64(k0[i]*a[i]) + float64(k1[i]*b[i]) + float64(k2[i]*c[i]) + float64(k3[i]*d[i])
	}
}

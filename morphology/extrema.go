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

// Changed: ported to Go from GetKernelRuns, MorphologyExtremaPrimitive and MorphologyPrimitive in MagickCore/morphology.c in ImageMagick 7.1.2-39.

package morphology

import (
	"math"
	"math/bits"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/raster"
)

// span is a group of adjacent values in one row of a kernel. Two smaller groups with the same length cover it. The length is a power of
// two, thus a table with the smallest samples for these lengths gives the result for the full group.
type span struct {
	row         int // The row, from the top of the kernel.
	level       int // The length of the smaller groups is 1<<level.
	first, last int // The columns where the two smaller groups start.
}

// spans finds the spans of a kernel.
//
// Parameters:
//   - cells: the values that select pixels, one row after the other.
func (p *pass) spans(cells []cell) (list []span, levels int) {
	levels = 1
	for i := 0; i < len(cells); {
		length := 1
		for i+length < len(cells) && cells[i+length].y == cells[i].y && cells[i+length].x == cells[i].x+length {
			length++
		}
		level, first := bits.Len(uint(length))-1, cells[i].x-p.left
		list = append(list, span{cells[i].y - p.above, level, first, first + length - 1<<level})
		levels = max(levels, level+1)
		i += length
	}
	return list, levels
}

// erode finds the smallest sample in the area. The area always includes the pixel itself.
func erode(p *pass) func() worker {
	cells := p.cells(false, func(v float64) bool { return v >= 0.5 })
	return p.smallest(cells, 0, func(least int32, center float32) float32 { return min(fromKey(least), center) })
}

// dilate finds the largest sample in the area. It is the smallest one in the opposite order.
func dilate(p *pass) func() worker {
	cells := p.cells(true, func(v float64) bool { return v > 0.5 })
	return p.smallest(cells, -1, func(least int32, _ float32) float32 {
		if least == none { // The kernel does not select a pixel.
			return 0
		}
		return fromKey(^least)
	})
}

// none is the key of infinity. No sample has a larger key, also in the opposite order.
const none = 0x7F800000

// toKey changes a sample to an integer. The integers have the same order as the samples, and the processor compares them faster.
func toKey(v float32) int32 {
	bits := int32(math.Float32bits(v))
	return bits ^ bits>>31&math.MaxInt32 // The bits of a negative number are in the opposite order.
}

// fromKey changes the result of [toKey] to the sample.
func fromKey(key int32) float32 { return math.Float32frombits(uint32(key ^ key>>31&math.MaxInt32)) }

// smallest finds the smallest sample in an area.
//
// Parameters:
//   - cells: the values of the kernel that select the area.
//   - reverse: the bits that change in each key. The value 0 keeps the order of the samples, and -1 reverses it.
//   - finish: the function that calculates the result from the smallest key and from the sample of the pixel itself.
func (p *pass) smallest(cells []cell, reverse int32, finish func(least int32, center float32) float32) func() worker {
	list, levels := p.spans(cells)
	return func() worker {
		row := make([]float32, p.width*p.n)
		// The table has the smallest keys of the groups that start at each pixel. Row n of it has groups with a length of 1<<n.
		table := make([][]int32, levels)
		for i := range table {
			table[i] = make([]int32, p.width*p.n)
		}
		var least [][]int32 // The smallest keys for some rows of the result.
		return func(from, to int) {
			for len(least) < to-from {
				least = append(least, make([]int32, p.in.Width()*p.n))
			}
			for _, row := range least[:to-from] {
				for i := range row {
					row[i] = none
				}
			}
			// Each row of the image goes to all rows of the result that need it. Thus the function calculates its table only once.
			for v := range to - from + p.kernel.Height - 1 {
				p.view.Read(row, p.left, from+p.above+v)
				for i, s := range row {
					table[0][i] = toKey(s) ^ reverse
				}
				for level := 1; level < levels; level++ {
					half := table[level-1]
					merge(table[level][:(p.width+1-1<<level)*p.n], half, half[p.n<<(level-1):])
				}
				for _, s := range list {
					if s.row > v {
						break
					}
					if row := v - s.row; row < to-from {
						lower(least[row], table[s.level][s.first*p.n:], table[s.level][s.last*p.n:])
					}
				}
			}
			for y := from; y < to; y++ {
				center, out := p.in.Row(y), p.out.Row(y)
				for i, v := range least[y-from] {
					out[i] = finish(v, center[i])
				}
			}
		}
	}
}

// merge calculates out = min(a, b).
func merge(out, a, b []int32) {
	a, b = a[:len(out)], b[:len(out)]
	for i, v := range a {
		out[i] = min(v, b[i])
	}
}

// lower calculates out = min(out, a, b).
func lower[T int32 | float32](out, a, b []T) {
	a, b = a[:len(out)], b[:len(out)]
	for i, v := range out {
		out[i] = min(v, a[i], b[i])
	}
}

// raise calculates out = max(out, a).
func raise(out, a []float32) {
	a = a[:len(out)]
	for i, v := range out {
		out[i] = max(v, a[i])
	}
}

// These methods compare the pixel with a pattern.
var (
	hitAndMiss = pattern(func(_, found float64) float64 { return found })
	thin       = pattern(func(center, found float64) float64 { return center - found })
	thicken    = pattern(func(center, found float64) float64 { return center + found })
)

// pattern makes a primitive that finds a pattern. The kernel has values near 1 for bright pixels, values near 0 for dark pixels, and
// values near 0.5 for pixels that can have each brightness.
//
// Parameters:
//   - finish: the function that calculates the result from the sample itself, and from the difference between the smallest bright sample
//     and the largest dark sample.
func pattern(finish func(center, found float64) float64) primitive {
	return func(p *pass) func() worker {
		bright := p.cells(false, func(v float64) bool { return v > 0.7 })
		dark := p.cells(false, func(v float64) bool { return v < 0.3 })
		return func() worker {
			rows := p.samples()
			least, most := make([]float32, p.in.Width()*p.n), make([]float32, p.in.Width()*p.n)
			return p.eachRow(func(y int, out []float32) {
				for i := range least {
					least[i], most[i] = raster.Max, 0
				}
				for _, c := range bright {
					row := find(p, rows, y, c, p.n)
					lower(least, row, row)
				}
				for _, c := range dark {
					raise(most, find(p, rows, y, c, p.n))
				}
				for i, center := range p.in.Row(y) {
					out[i] = sample(finish(float64(center), max(float64(least[i])-float64(most[i]), 0)))
				}
			})
		}
	}
}

// darkest copies the pixel with the smallest brightness in the area.
func darkest(p *pass) func() worker { return p.choose(false, 1) }

// brightest copies the pixel with the largest brightness in the area.
func brightest(p *pass) func() worker { return p.choose(true, -1) }

// choose copies one pixel of the area. If more than one pixel is correct, it uses the first one.
//
// Parameters:
//   - turned: turn the kernel by 180 degrees.
//   - sign: the function multiplies the brightness with this number, and selects the pixel with the smallest result.
func (p *pass) choose(turned bool, sign float64) func() worker {
	cells := p.cells(turned, func(v float64) bool { return v >= 0.5 })
	light := colors.Meter(p.in)
	return func() worker {
		rows := p.samples()
		brightness := newFeed(p.kernel.Height, p.width, func(row []float64, y int) {
			from := rows.at(y)
			for i := range row {
				row[i] = sign * light(from[i*p.n:(i+1)*p.n])
			}
		})
		least, chosen := make([]float64, p.in.Width()), make([]int, p.in.Width())
		return p.eachRow(func(y int, out []float32) {
			copy(out, p.in.Row(y)) // The kernel can be without a correct value.
			fill(least, math.Inf(1))
			for number, c := range cells {
				for x, v := range find(p, brightness, y, c, 1) {
					if v < least[x] {
						least[x], chosen[x] = v, number
					}
				}
			}
			if len(cells) == 0 {
				return
			}
			for x, number := range chosen {
				c := cells[number]
				from := (x + c.x - p.left) * p.n
				copy(out[x*p.n:(x+1)*p.n], rows.at(y + c.y)[from:])
			}
		})
	}
}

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

// Changed: ported to Go from coders/dds.c in ImageMagick 7.1.2-39.

package dds

import (
	"math"
	"sync"

	"github.com/avsuite-go/picturemagic/internal/number"
)

// vector has a color from 0 to 1 and its weight. All calculations use 32 bits, as in the C program. The conversions to float32 prevent fused
// operations. A structure is much faster than an array here, because the compiler keeps its fields in registers.
type vector struct{ red, green, blue, weight float32 }

// same returns a vector with four equal components.
func same(f float32) vector { return vector{f, f, f, f} }

// plus returns the sum of two vectors.
func (v vector) plus(o vector) vector {
	return vector{v.red + o.red, v.green + o.green, v.blue + o.blue, v.weight + o.weight}
}

// minus returns the difference of two vectors.
func (v vector) minus(o vector) vector {
	return vector{v.red - o.red, v.green - o.green, v.blue - o.blue, v.weight - o.weight}
}

// times returns the products of the components.
func (v vector) times(o vector) vector {
	return vector{float32(v.red * o.red), float32(v.green * o.green), float32(v.blue * o.blue), float32(v.weight * o.weight)}
}

// scale returns the vector multiplied by a number.
func (v vector) scale(f float32) vector { return v.times(same(f)) }

// dot returns the sum of the products of the colors.
func (v vector) dot(o vector) float32 {
	return float32(v.red*o.red) + float32(v.green*o.green) + float32(v.blue*o.blue)
}

// These are the highest numbers of the components in the file.
const (
	redLimit   = 31
	greenLimit = 63
	blueLimit  = 31
)

// snap returns the nearest color that the file can have.
func (v vector) snap() vector {
	return vector{snap(v.red, redLimit, 1.0/redLimit), snap(v.green, greenLimit, 1.0/greenLimit), snap(v.blue, blueLimit, 1.0/blueLimit), v.weight}
}

// snap returns the nearest component that the file can have.
//
// Parameters:
//   - v: the component. If it is not a number, the result is also not a number.
//   - limit: the highest number of the component.
//   - step: the distance between two numbers.
func snap(v, limit, step float32) float32 {
	if v <= 0 {
		return 0
	}
	if v > 1 {
		v = 1
	}
	if v != v {
		return v
	}
	return float32(int32(float32(v*limit)+0.5)) * step
}

// pack returns the number with 16 bits for a color.
func (v vector) pack() uint16 {
	limit := func(v, limit float32) uint16 {
		switch v *= limit; {
		case !(v > 0):
			return 0
		case v >= limit:
			return uint16(limit)
		}
		return uint16(v + 0.5)
	}
	return limit(v.red, redLimit)<<11 | limit(v.green, greenLimit)<<5 | limit(v.blue, blueLimit)
}

// cluster has the different colors of a block.
type cluster struct {
	points   [16]vector
	count    int
	position [16]int // For each pixel, the number of its color, or -1 outside of the image.
}

// add adds a pixel. If its color is already there, the weight of the color increases.
//
// Parameters:
//   - pixel: the number of the pixel.
//   - v: the color and its weight.
func (c *cluster) add(pixel int, v vector) {
	for i := range c.count {
		if p := &c.points[i]; p.red == v.red && p.green == v.green && p.blue == v.blue {
			p.weight += v.weight
			c.position[pixel] = i
			return
		}
	}
	c.points[c.count], c.position[pixel] = v, c.count
	c.count++
}

// write writes a block of 8 bytes.
//
// Parameters:
//   - out: receives the data.
//   - start, end: the two colors.
//   - numbers: for each color of the cluster, 0 for start, 1 for end, or 2 and 3 for the colors between them.
func (c *cluster) write(out []byte, start, end vector, numbers *[16]uint8) {
	a, b, value := start.pack(), end.pack(), uint32(0)
	for i, position := range c.position {
		n := uint8(3)
		if position >= 0 {
			n = numbers[position]
		}
		switch {
		case a < b:
			n ^= 1
		case a == b:
			n = 0
		}
		value |= uint32(n) << (2 * i)
	}
	order.PutUint16(out, max(a, b)) // This order selects the method without transparent pixels.
	order.PutUint16(out[2:], min(a, b))
	order.PutUint32(out[4:], value)
}

// source gives an integer with 8 bits from two integers of the file.
type source struct{ start, end, loss uint8 }

// sources has the best sources for each integer: with the first color only, and with two thirds of the first color and one third of the second.
type sources [256][2]source

// singles has the sources for components with 5 and with 6 bits.
var singles = sync.OnceValue(func() (tables [2]sources) {
	for t, bits := range []int{5, 6} {
		expand := func(v int) int { return v<<(8-bits) | v>>(2*bits-8) }
		distance := func(a, b int) int { return max(a-b, b-a) }
		for v := range 256 {
			best := [2]source{{loss: 255}, {loss: 255}}
			highest := 0
			for start := range 1 << bits {
				if d := distance(expand(start), v); d < int(best[0].loss) {
					best[0] = source{uint8(start), 0, uint8(d)}
				}
				for end := range 1 << bits {
					// If two results are equally good, the C program has the higher one.
					result := (2*expand(start) + expand(end)) / 3
					if d := distance(result, v); d < int(best[1].loss) || d == int(best[1].loss) && result > highest {
						best[1], highest = source{uint8(start), uint8(end), uint8(d)}, result
					}
				}
			}
			tables[t][v] = best
		}
	}
	return tables
})

// single writes a block with one color.
func (c *cluster) single(out []byte) {
	tables, p := singles(), &c.points[0]
	var start, end vector
	var numbers [16]uint8
	least := math.MaxInt
	for way := range 2 {
		find := func(table *sources, v float32) source { return table[uint8(float32(v*255)+0.5)][way] }
		red, green, blue := find(&tables[0], p.red), find(&tables[1], p.green), find(&tables[0], p.blue)
		a := vector{red: float32(red.start) / redLimit, green: float32(green.start) / greenLimit, blue: float32(blue.start) / blueLimit}
		b := vector{red: float32(red.end) / redLimit, green: float32(green.end) / greenLimit, blue: float32(blue.end) / blueLimit}
		loss := 0
		for _, s := range []source{red, green, blue} {
			loss += int(s.loss) * int(s.loss)
		}
		if loss <= least {
			start, end, least = a, b, loss
			numbers[0] = uint8(2 * way)
		}
	}
	c.write(out, start, end, &numbers)
}

// axis returns the direction in which the colors are most different.
func (c *cluster) axis() vector {
	var center vector
	var total float32
	for _, p := range c.points[:c.count] {
		total += p.weight
		center = center.plus(p.scale(p.weight))
	}
	if total > 1.192092896e-07 {
		center = vector{red: center.red / total, green: center.green / total, blue: center.blue / total}
	}
	var red, green, blue vector // The rows of the covariance matrix.
	for _, p := range c.points[:c.count] {
		a := p.minus(center)
		b := a.scale(p.weight)
		red = red.plus(b.scale(a.red))
		green = green.plus(b.scale(a.green))
		blue = blue.plus(b.scale(a.blue))
	}
	green.red, blue.red, blue.green = red.green, red.blue, green.blue
	v := same(1)
	for range 8 {
		w := red.scale(v.red)
		w = green.scale(v.green).plus(w)
		w = blue.scale(v.blue).plus(w)
		v = w.scale(float32(number.Reciprocal(float64(max(w.red, w.green, w.blue)))))
	}
	return v
}

// quick uses the two colors at the ends of the axis.
func (c *cluster) quick(out []byte) {
	axis, points := c.axis(), c.points[:c.count]
	start, end := points[0], points[0]
	low := points[0].dot(axis)
	high := low
	for _, p := range points[1:] {
		if v := p.dot(axis); v < low {
			start, low = p, v
		} else if v > high {
			end, high = p, v
		}
	}
	const third, thirds = float32(1.0 / 3), float32(2.0 / 3)
	start, end = start.snap(), end.snap()
	codes := [4]vector{start, end, start.scale(thirds).plus(end.scale(third)), start.scale(third).plus(end.scale(thirds))}
	var numbers [16]uint8
	for i, p := range points {
		least := float32(1e+37)
		for n, code := range codes {
			difference := p.minus(code)
			if d := difference.dot(difference); d < least {
				least, numbers[i] = d, uint8(n)
			}
		}
	}
	c.write(out, start, end, &numbers)
}

// ordered has the colors in their order along an axis.
type ordered struct {
	points [16]vector // The colors multiplied by their weights.
	sum    vector
	order  [16]uint8 // The number of each color in the cluster.
}

// sort returns the colors in their order along an axis.
func (c *cluster) sort(axis vector) (r ordered) {
	var values [16]float32
	for i, p := range c.points[:c.count] {
		v, j := p.dot(axis), i
		for ; j > 0 && v < values[j-1]; j-- {
			values[j], r.order[j] = values[j-1], r.order[j-1]
		}
		values[j], r.order[j] = v, uint8(i)
	}
	for i, n := range r.order[:c.count] {
		p := c.points[n]
		r.points[i] = p.scale(p.weight)
		r.points[i].weight = p.weight
		r.sum = r.sum.plus(r.points[i])
	}
	return r
}

// slow tries all methods to divide the ordered colors into four groups, one for each color of the block. Then it repeats this with a better axis.
func (c *cluster) slow(out []byte) {
	const repeats = 8
	var start, end vector
	var numbers [16]uint8
	least := float32(1e+37)
	var known [repeats][16]uint8
	axis := c.axis()
	for i := range repeats {
		list := c.sort(axis)
		for _, order := range known[:i] {
			if order == list.order {
				c.write(out, start, end, &numbers)
				return
			}
		}
		known[i] = list.order
		better := false
		c.divide(&list, func(first, second, third int, a, b vector, loss float32) {
			if loss >= least || loss != loss {
				return
			}
			start, end, least, better = a, b, loss, true
			for j, n := range list.order[:c.count] {
				switch {
				case j < first:
					numbers[n] = 0
				case j < second:
					numbers[n] = 2
				case j < third:
					numbers[n] = 3
				default:
					numbers[n] = 1
				}
			}
		})
		if !better {
			break
		}
		axis = end.minus(start)
	}
	c.write(out, start, end, &numbers)
}

// divide calculates the best two colors for each method to divide the ordered colors into four groups.
//
// Parameters:
//   - list: the ordered colors.
//   - result: receives the starts of the second, third and fourth group, the two colors, and the loss of quality.
func (c *cluster) divide(list *ordered, result func(first, second, third int, a, b vector, loss float32)) {
	var part0 vector
	for i := range c.count {
		var part1 vector
		for j := i; ; j++ {
			var part2 vector
			k := j
			if j == 0 {
				part2, k = list.points[0], 1
			}
			for ; ; k++ {
				a, b, loss := bestColors(part0, part1, part2, list.sum.minus(part2).minus(part1).minus(part0))
				result(i, j, k, a, b, loss)
				if k == c.count {
					break
				}
				part2 = list.points[k].plus(part2)
			}
			if j == c.count {
				break
			}
			part1 = list.points[j].plus(part1)
		}
		part0 = list.points[i].plus(part0)
	}
}

// bestColors calculates the two colors with the method of the smallest squares.
//
// Parameters:
//   - part0, part1, part2, part3: the sums of the groups. The first group gets the first color, and the last group gets the second color.
func bestColors(part0, part1, part2, part3 vector) (a, b vector, loss float32) {
	third, thirds := vector{1.0 / 3, 1.0 / 3, 1.0 / 3, 1.0 / 9}, vector{2.0 / 3, 2.0 / 3, 2.0 / 3, 4.0 / 9}
	alphaX := part2.times(third).plus(part1.times(thirds).plus(part0))
	betaX := part1.times(third).plus(part2.times(thirds).plus(part3))
	alpha2, beta2 := alphaX.weight, betaX.weight
	const ninths = float32(2.0 / 9)
	alphaBeta := float32(ninths * (part1.weight + part2.weight))
	factor := 1 / (float32(alpha2*beta2) - float32(alphaBeta*alphaBeta))
	a = alphaX.scale(beta2).minus(betaX.scale(alphaBeta)).scale(factor).snap()
	b = betaX.scale(alpha2).minus(alphaX.scale(alphaBeta)).scale(factor).snap()
	squares := a.times(a).scale(alpha2).plus(b.times(b).scale(beta2))
	mixed := a.times(b).scale(alphaBeta).minus(a.times(alphaX)).minus(b.times(betaX))
	e := mixed.scale(2).plus(squares)
	return a, b, e.red + e.green + e.blue
}

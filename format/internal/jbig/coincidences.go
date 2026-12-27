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

package jbig

// coincidences finds the best position for the adaptive pixel. This is important for images with a regular pattern of dots. The method is in
// the annex C of T.82. For each stripe, it counts how frequently the pixel at a position is equal to the current pixel.
type coincidences struct {
	counts [margin]int // The index is the distance to the left. The index 0 is for the usual position, and the indexes 1 and 2 are not used.
	total  int
	max    int // The maximum distance.
	done   bool
	move   move // The new position for the next stripe.
}

// lowest counts the pixels of a row with the lowest resolution.
//
// Parameters:
//   - row: the pixels.
//   - usual: the pixels at the usual position of the adaptive pixel.
func (c *coincidences) lowest(row, usual []uint8) {
	if c.done {
		return
	}
	for x := c.max; x < len(row)-2; x++ {
		c.count(row, x, usual[x])
	}
}

// finer counts one pixel of a row that does not have the lowest resolution.
//
// Parameters:
//   - row: the row with the pixels at its sides.
//   - x: the position in the row.
//   - usual: the pixel at the usual position of the adaptive pixel.
func (c *coincidences) finer(row []uint8, x int, usual uint8) {
	if !c.done && x >= margin+c.max {
		c.count(row, x, usual)
	}
}

// count compares a pixel with all possible adaptive pixels.
//
// Parameters:
//   - row, x: the pixel.
//   - usual: the pixel at the usual position of the adaptive pixel.
func (c *coincidences) count(row []uint8, x int, usual uint8) {
	v := row[x]
	c.total++
	c.counts[0] += int(v ^ usual ^ 1)
	for n := 3; n <= c.max; n++ {
		c.counts[n] += int(v ^ row[x-n] ^ 1)
	}
}

// endRow examines the counts after a row if there are sufficient pixels.
func (c *coincidences) endRow() {
	const sufficient = 2048
	c.done = c.done || c.total >= sufficient
}

// next returns the position for the next stripe, and then removes the counts.
//
// Parameters:
//   - old: the current distance.
func (c *coincidences) next(old int) (result move) {
	if c.done {
		best, least, most, fewest := 0, c.counts[0], 0, c.total
		for n := 3; n <= c.max; n++ {
			v := c.counts[n]
			least, most, fewest = min(least, v), max(most, v), min(fewest, v)
			if v > c.counts[best] {
				best = n
			}
		}
		highest, current := c.counts[best], c.counts[old]
		// A change makes the probabilities incorrect for some time. Thus the new position must be much better.
		if missed := c.total - highest; missed < c.total>>3 && highest-current > missed && highest-current > c.total>>4 &&
			highest-(c.total-current) > missed && highest-(c.total-current) > c.total>>4 && highest-least > c.total>>2 &&
			(old != 0 || most-fewest > c.total>>3) {
			result = move{used: true, x: best}
		}
	}
	*c = coincidences{max: c.max}
	return result
}

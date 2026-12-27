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

import "bytes"

// margin is the number of white pixels at each side of a row. It is more than the maximum distance of the adaptive pixel.
const margin = 128

// Plane is an image with one byte for each pixel. The value 1 is black.
type Plane struct {
	Width, Height int

	pixels []uint8
	stride int
}

// NewPlane returns a white image.
//
// Parameters:
//   - width, height: the size.
func NewPlane(width, height int) *Plane {
	stride := width + 2*margin
	return &Plane{Width: width, Height: height, stride: stride, pixels: make([]uint8, stride*height)}
}

// Row returns a row. A change of the result changes the image.
func (p *Plane) Row(y int) []uint8 { return p.wide(y)[margin : margin+p.Width] }

// wide returns a row together with the white pixels at its sides.
func (p *Plane) wide(y int) []uint8 { return p.pixels[y*p.stride:][:p.stride] }

// reduce returns the image with half of the resolution.
func (p *Plane) reduce() *Plane {
	small := NewPlane((p.Width+1)/2, (p.Height+1)/2)
	above, resultsAbove := make([]uint8, p.stride), make([]uint8, small.stride)
	for y := range small.Height {
		current, next, results := p.wide(2*y), p.wide(min(2*y+1, p.Height-1)), small.wide(y)
		for x := margin; x < margin+small.Width; x++ {
			left := margin + 2*(x-margin)
			number := 0
			for i, v := range [...]uint8{next[left+1], next[left], next[left-1], current[left+1], current[left], current[left-1],
				above[left+1], above[left], above[left-1], results[x-1], resultsAbove[x], resultsAbove[x-1]} {
				number |= int(v) << i
			}
			results[x] = smaller(number)
		}
		above, resultsAbove = next, results
	}
	return small
}

// layer is one resolution of an image. It has the data that stay valid from one stripe to the next one.
type layer struct {
	*Plane
	low    *Plane // The image with half of the resolution, or nil for the lowest resolution.
	header *Header
	number int // The number of the resolution. The lowest one is 0.

	states       [4096]uint8 // For each context, the state of its probability.
	first        int         // The first row after the last reset. The rows before it are white.
	blank        []uint8     // A white row.
	shiftX       int         // The position of the adaptive pixel to the left of the pixel. If shiftX and shiftY are 0, it is the usual one.
	shiftY       int         // The number of rows from the adaptive pixel to the pixel.
	unequal      uint8       // For the lowest resolution: 1 tells that the previous row is not equal to the one before it.
	exceptions   bool        // For the other resolutions: a pixel of this pair of rows is not as [layer.common] tells.
	certain      *predictions
	coincidences *coincidences // Only for an encoder.
}

// newLayer returns the data for a resolution.
//
// Parameters:
//   - h: the header.
//   - number: the number of the resolution.
//   - p: the pixels.
//   - low: the image with half of the resolution, or nil.
func newLayer(h *Header, number int, p, low *Plane) *layer {
	l := &layer{Plane: p, low: low, header: h, number: number, blank: make([]uint8, p.stride)}
	if h.Options&optionCertain != 0 {
		if l.certain = h.certain; l.certain == nil {
			l.certain = usualPredictions()
		}
	}
	l.reset(0)
	return l
}

// reset removes all knowledge of the previous rows.
//
// Parameters:
//   - row: the next row.
func (l *layer) reset(row int) {
	l.states = [4096]uint8{}
	l.first, l.unequal, l.shiftX, l.shiftY = row, 1, 0, 0
}

// before returns a row above the current one, or a white row if there is no such row.
func (l *layer) before(y int) []uint8 {
	if y < l.first {
		return l.blank
	}
	return l.wide(y)
}

// stripe writes or reads a stripe.
//
// Parameters:
//   - c: the coder.
//   - number: the number of the stripe.
//   - move: a change of the position of the adaptive pixel.
func (l *layer) stripe(c coder, number int, move move) {
	from, to := l.header.rows(number, l.number, l.Height)
	for y := from; y < to; y++ {
		if move.used && y-from == move.row {
			l.shiftX, l.shiftY = move.x, move.y
		}
		if l.low == nil {
			l.lowestRow(c, y)
		} else {
			l.finerRow(c, y, to)
		}
		if l.coincidences != nil {
			l.coincidences.endRow()
		}
	}
}

// adaptive returns the row and the distance of the adaptive pixel.
//
// Parameters:
//   - y: the current row.
//   - usual: the usual position in the previous row.
func (l *layer) adaptive(y, usual int) (row []uint8, distance int) {
	if l.shiftX == 0 && l.shiftY == 0 {
		return l.before(y - 1), usual
	}
	if l.shiftY == 0 {
		return l.wide(y), -l.shiftX
	}
	return l.before(y - l.shiftY), -l.shiftX
}

// lowestRow writes or reads a row of the lowest resolution.
//
// Parameters:
//   - c: the coder.
//   - y: the row.
func (l *layer) lowestRow(c coder, y int) {
	row, above, top := l.wide(y), l.before(y-1), l.before(y-2)
	twoRows := l.header.Options&optionTwoRows != 0
	if l.header.Options&optionEqualRows != 0 {
		// These are the contexts for the mark in T.82, with the numbers of the contexts below.
		context := 0x0e5
		if twoRows {
			context = 0x195
		}
		var unequal uint8
		if c.writes() && !bytes.Equal(row, above) {
			unequal = 1
		}
		if l.unequal ^= c.bit(&l.states[context], unequal^l.unequal^1) ^ 1; l.unequal == 0 {
			copy(row, above)
			return
		}
	}
	const usual = 2
	adaptive, distance := l.adaptive(y, usual)
	if l.coincidences != nil {
		l.coincidences.lowest(row[margin:margin+l.Width], above[margin+usual:])
	}
	// In a context, the oldest row has the high bits, and the pixel before the current one has the low bit. The variables have the
	// pixels of one row. Thus each step of the loop only adds one pixel to each of them.
	current, previous, oldest := 0, int(above[margin]), int(top[margin])
	if twoRows {
		// Five pixels of the previous row, the adaptive pixel, and four pixels of the current row.
		for x := margin; x < margin+l.Width; x++ {
			previous = previous<<1&0x1f | int(above[x+1])
			row[x] = c.bit(&l.states[previous<<5|int(adaptive[x+distance])<<4|current], row[x])
			current = current<<1&0xf | int(row[x])
		}
		return
	}
	// Three pixels of the oldest row, four pixels of the previous row, the adaptive pixel, and two pixels of the current row.
	for x := margin; x < margin+l.Width; x++ {
		previous = previous<<1&0xf | int(above[x+1])
		oldest = oldest<<1&0x7 | int(top[x+1])
		row[x] = c.bit(&l.states[oldest<<7|previous<<3|int(adaptive[x+distance])<<2|current], row[x])
		current = current<<1&0x3 | int(row[x])
	}
}

// common returns the color of a pixel and its eight neighbors, or [unknown] if they do not have the same color.
//
// Parameters:
//   - above, current, below: the rows.
//   - x: the column of the pixel.
func common(above, current, below []uint8, x int) uint8 {
	a, b, c := above[x-1:x+2], current[x-1:x+2], below[x-1:x+2]
	switch a[0] + a[1] + a[2] + b[0] + b[1] + b[2] + c[0] + c[1] + c[2] {
	case 0:
		return 0
	case 9:
		return 1
	}
	return unknown
}

// finerRow writes or reads a row that is not of the lowest resolution. If the pixel with the lower resolution and its neighbors have the same
// color, the row does not have the pixel. It also does not have pixels that are certain.
//
// Parameters:
//   - c: the coder.
//   - y: the row.
//   - end: the end of the stripe. The rows of the low resolution after the stripe are not known.
func (l *layer) finerRow(c coder, y, end int) {
	row, above, top := l.wide(y), l.before(y-1), l.before(y-2)
	small, second := y/2, y&1
	lowAbove, low, lowBelow := l.blank[:l.low.stride], l.low.wide(small), l.low.wide(min(small+1, (end-1)/2))
	if y-l.first >= 2 {
		lowAbove = l.low.wide(small - 1)
	}
	typical := l.header.Options&optionTypical != 0
	if typical && second == 0 {
		const context = 0xff0 // The context for the mark in T.82, with the numbers of the contexts below.
		var mark uint8
		if c.writes() && l.findExceptions(row, l.wide(min(y+1, l.Height-1)), lowAbove, low, lowBelow) {
			mark = 1
		}
		l.exceptions = c.bit(&l.states[context], mark) != 0
	}
	const usual = -1
	adaptive, distance := l.adaptive(y, usual)
	var count *coincidences
	if l.coincidences != nil {
		count = l.coincidences
	}
	for x, left := margin, margin; left < margin+l.Width; x, left = x+1, left+2 {
		if typical && !l.exceptions {
			if v := common(lowAbove, low, lowBelow, x); v != unknown {
				row[left] = v
				if left+1 < margin+l.Width {
					row[left+1] = v
				}
				continue
			}
		}
		known := 0
		if l.certain != nil {
			known = int(lowAbove[x-1]) | int(lowAbove[x])<<1 | int(low[x-1])<<2 | int(low[x])<<3
			if second == 0 {
				known |= int(above[left-1])<<4 | int(above[left])<<5 | int(above[left+1])<<6 | int(row[left-1])<<7
			} else {
				known |= int(top[left-1])<<4 | int(top[left])<<5 | int(top[left+1])<<6 | int(above[left-1])<<7 | int(above[left])<<8 |
					int(above[left+1])<<9 | int(row[left-1])<<certainNext
			}
		}
		for side := range min(2, margin+l.Width-left) {
			at := left + side
			position := second<<1 | side
			if l.certain != nil {
				if side == 1 {
					known |= int(row[left]) << certainTargets[position-1]
				}
				if v := l.certain[position][known]; v != unknown {
					row[at] = v
					continue
				}
			}
			// The context has the position, six pixels of the image, and the four nearest pixels of the image with the low resolution.
			near := x - 1 + side
			context := position<<10 | int(top[at])<<9 | int(above[at])<<8 | int(above[at+1])<<7 | int(adaptive[at+distance])<<6 |
				int(row[at-1])<<5 | int(row[at-2])<<4 | int(low[near])<<3 | int(low[near+1])<<2 | int(lowBelow[near])<<1 | int(lowBelow[near+1])
			if row[at] = c.bit(&l.states[context], row[at]); count != nil {
				count.finer(row, at, above[at+usual])
			}
		}
	}
}

// findExceptions tells if one of the four pixels does not have the color that [common] gives.
//
// Parameters:
//   - row, next: the pair of rows.
//   - above, current, below: the rows of the image with the low resolution.
func (l *layer) findExceptions(row, next, above, current, below []uint8) bool {
	for x, left := margin, margin; left < margin+l.Width; x, left = x+1, left+2 {
		if v := common(above, current, below, x); v != unknown && (row[left] != v || row[left+1] != v || next[left] != v || next[left+1] != v) {
			return true
		}
	}
	return false
}

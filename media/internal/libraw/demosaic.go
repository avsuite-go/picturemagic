// Copyright 2019-2025 LibRaw LLC (info@libraw.org)
// Copyright (dcraw.c) 1997-2018 by Dave Coffin
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from misc_demosaic.cpp in LibRaw 0.22.3.

package libraw

import "slices"

// The methods to calculate the missing colors of each pixel, as the numbers of the quality option.
const (
	demosaicLinear = 0
	demosaicVNG    = 1
	demosaicPPG    = 2
	demosaicAHD    = 3
	demosaicDCB    = 4
	demosaicDHT    = 11
	demosaicAAHD   = 12
)

// patternSize is a number of rows and columns after which each color filter pattern repeats.
const patternSize = 48

// colorPattern has the color of each pixel in a part of the picture.
type colorPattern [patternSize][patternSize]uint8

// colorPattern gives the colors of the pixels. The color of the pixel at row and col is at
// the remainders of these numbers.
func (lr *libRaw) colorPattern() *colorPattern {
	var p colorPattern
	for row := range p {
		for col := range p[row] {
			p[row][col] = uint8(lr.fcol(row, col))
		}
	}
	return &p
}

// demosaic calculates the missing colors of each pixel.
//
// Parameters:
//   - quality: the method, a constant demosaic….
func (lr *libRaw) demosaic(quality int) {
	colors := lr.id.colors
	regular := true
	if lr.id.filters > 1000 {
		for r := range 4 {
			for c := range 8 {
				colors = max(lr.fcol(r, c)+1, colors)
				if lr.fc(r, c) == lr.fc(r+1, c) || lr.fc(r, c) == lr.fc(r, c+1) {
					regular = false
				}
			}
		}
	}
	xtrans := lr.id.filters == 9
	switch {
	case quality == demosaicLinear:
		lr.linInterpolate()
	case quality == demosaicVNG || colors > 3 || !regular || !xtrans && lr.id.filters <= 1000:
		lr.vngInterpolate()
	case quality == demosaicPPG && !xtrans:
		lr.ppgInterpolate()
	case xtrans && quality > 2:
		lr.xtransInterpolate(3)
	case xtrans:
		lr.xtransInterpolate(1)
	case quality == demosaicDCB:
		lr.dcb()
	case quality == demosaicDHT:
		lr.dhtInterpolate()
	case quality == demosaicAAHD:
		lr.aahdInterpolate()
	default:
		lr.ahdInterpolate()
	}
}

// borderInterpolate calculates the missing colors near the edges of the picture as the average
// of the pixels around.
//
// Parameters:
//   - border: the number of pixels at each edge.
func (lr *libRaw) borderInterpolate(border int) {
	width, height := lr.sizes.width, lr.sizes.height
	for row := range height {
		for col := 0; col < width; col++ {
			if col == border && row >= border && row < height-border {
				col = max(width-border, 0)
			}
			var sum, count [4]int
			for y := max(row-1, 0); y < min(row+2, height); y++ {
				for x := max(col-1, 0); x < min(col+2, width); x++ {
					f := lr.fcol(y, x)
					sum[f] += int(lr.image[y*width+x][f])
					count[f]++
				}
			}
			f := lr.fcol(row, col)
			for c := range lr.id.colors {
				if c != f && count[c] != 0 {
					lr.image[row*width+col][c] = uint16(sum[c] / count[c])
				}
			}
		}
	}
}

// linearCell tells how to calculate the missing colors at one position of the pattern.
type linearCell struct {
	from []linearTerm // The pixels around that have another color.
	to   []linearTerm // The missing colors. The factor is in units of 1/256.
}

// linearTerm is one color of a pixel with its factor.
type linearTerm struct{ offset, color, factor int }

// linInterpolate calculates the missing colors as the weighted average of the pixels around.
func (lr *libRaw) linInterpolate() {
	width, height := lr.sizes.width, lr.sizes.height
	size := 16
	if lr.id.filters == 9 {
		size = 6
	}
	lr.borderInterpolate(1)
	cells := make([]linearCell, size*size)
	for row := range size {
		for col := range size {
			cell := &cells[row*size+col]
			f := lr.fcol(row, col)
			var sum [4]int
			for y := -1; y <= 1; y++ {
				for x := -1; x <= 1; x++ {
					// The nearest pixels have a double weight.
					weight := 1 << (b2i(y == 0) + b2i(x == 0))
					if c := lr.fcol(row+y+patternSize, col+x+patternSize); c != f {
						cell.from = append(cell.from, linearTerm{width*y + x, c, weight})
						sum[c] += weight
					}
				}
			}
			for c := range lr.id.colors {
				if c != f {
					factor := 0
					if sum[c] > 0 {
						factor = 256 / sum[c]
					}
					cell.to = append(cell.to, linearTerm{0, c, factor})
				}
			}
		}
	}
	each(max(height-2, 0), func(i int) {
		row := i + 1
		line := cells[row%size*size:][:size]
		for col := 1; col < width-1; col++ {
			at := row*width + col
			cell := &line[col%size]
			var sum [4]int
			for _, t := range cell.from {
				sum[t.color] += int(lr.image[at+t.offset][t.color]) * t.factor
			}
			for _, t := range cell.to {
				lr.image[at][t.color] = uint16(sum[t.color] * t.factor >> 8)
			}
		}
	})
}

// vngInterpolateTerms has the pairs of pixels for the gradients: the offsets of both pixels,
// the weight as a power of two, and a bit for each direction.
var vngInterpolateTerms = [384]int8{
	-2, -2, 0, -1, 0, 0x01, -2, -2, 0, 0, 1, 0x01, -2, -1, -1, 0,
	0, 0x01, -2, -1, 0, -1, 0, 0x02, -2, -1, 0, 0, 0, 0x03, -2, -1,
	0, 1, 1, 0x01, -2, 0, 0, -1, 0, 0x06, -2, 0, 0, 0, 1, 0x02,
	-2, 0, 0, 1, 0, 0x03, -2, 1, -1, 0, 0, 0x04, -2, 1, 0, -1,
	1, 0x04, -2, 1, 0, 0, 0, 0x06, -2, 1, 0, 1, 0, 0x02, -2, 2,
	0, 0, 1, 0x04, -2, 2, 0, 1, 0, 0x04, -1, -2, -1, 0, 0, -128,
	-1, -2, 0, -1, 0, 0x01, -1, -2, 1, -1, 0, 0x01, -1, -2, 1, 0,
	1, 0x01, -1, -1, -1, 1, 0, -120, -1, -1, 1, -2, 0, 0x40, -1, -1,
	1, -1, 0, 0x22, -1, -1, 1, 0, 0, 0x33, -1, -1, 1, 1, 1, 0x11,
	-1, 0, -1, 2, 0, 0x08, -1, 0, 0, -1, 0, 0x44, -1, 0, 0, 1,
	0, 0x11, -1, 0, 1, -2, 1, 0x40, -1, 0, 1, -1, 0, 0x66, -1, 0,
	1, 0, 1, 0x22, -1, 0, 1, 1, 0, 0x33, -1, 0, 1, 2, 1, 0x10,
	-1, 1, 1, -1, 1, 0x44, -1, 1, 1, 0, 0, 0x66, -1, 1, 1, 1,
	0, 0x22, -1, 1, 1, 2, 0, 0x10, -1, 2, 0, 1, 0, 0x04, -1, 2,
	1, 0, 1, 0x04, -1, 2, 1, 1, 0, 0x04, 0, -2, 0, 0, 1, -128,
	0, -1, 0, 1, 1, -120, 0, -1, 1, -2, 0, 0x40, 0, -1, 1, 0,
	0, 0x11, 0, -1, 2, -2, 0, 0x40, 0, -1, 2, -1, 0, 0x20, 0, -1,
	2, 0, 0, 0x30, 0, -1, 2, 1, 1, 0x10, 0, 0, 0, 2, 1, 0x08,
	0, 0, 2, -2, 1, 0x40, 0, 0, 2, -1, 0, 0x60, 0, 0, 2, 0,
	1, 0x20, 0, 0, 2, 1, 0, 0x30, 0, 0, 2, 2, 1, 0x10, 0, 1,
	1, 0, 0, 0x44, 0, 1, 1, 2, 0, 0x10, 0, 1, 2, -1, 1, 0x40,
	0, 1, 2, 0, 0, 0x60, 0, 1, 2, 1, 0, 0x20, 0, 1, 2, 2,
	0, 0x10, 1, -2, 1, 0, 0, -128, 1, -1, 1, 1, 0, -120, 1, 0,
	1, 2, 0, 0x08, 1, 0, 2, -1, 0, 0x40, 1, 0, 2, 1, 0, 0x10,
}

// vngInterpolateChood has the offsets of the eight directions, first the rows, then the columns.
var vngInterpolateChood = [16]int8{-1, -1, -1, 0, -1, 1, 0, 1, 1, 1, 1, 0, 1, -1, 0, -1}

// vngGradient is the difference of two pixels of the same color.
type vngGradient struct {
	from, to   int // The offsets of the pixels.
	color      int
	shift      int   // The weight of the difference, as a power of two.
	directions []int // The directions to which the difference belongs.
}

// vngNeighbor is the pixel at one of the eight directions.
type vngNeighbor struct {
	near int // The offset of the neighbor.
	far  int // The offset of the next pixel in the same direction with the color of the center, or 0.
}

// vngCell has the data to calculate one position of the pattern.
type vngCell struct {
	gradients []vngGradient
	neighbors [8]vngNeighbor
}

// vngCells makes the data for each position of the pattern.
//
// Parameters:
//   - rows, cols: the size of the pattern.
func (lr *libRaw) vngCells(rows, cols int) []vngCell {
	const base = 3 * patternSize
	width := lr.sizes.width
	cells := make([]vngCell, rows*cols)
	for row := range rows {
		for col := range cols {
			cell := &cells[row*cols+col]
			for t := 0; t < len(vngInterpolateTerms); t += 6 {
				v := vngInterpolateTerms[t:][:6]
				y1, x1, y2, x2 := int(v[0]), int(v[1]), int(v[2]), int(v[3])
				color := lr.fcol(row+y1+base, col+x1+base)
				if lr.fcol(row+y2+base, col+x2+base) != color {
					continue
				}
				diag := 1
				if lr.fcol(row, col+1) == color && lr.fcol(row+1, col) == color {
					diag = 2
				}
				if abs(y1-y2) == diag && abs(x1-x2) == diag {
					continue
				}
				g := vngGradient{from: y1*width + x1, to: y2*width + x2, color: color, shift: int(v[4])}
				for d := range 8 {
					if int(v[5])&(1<<d) != 0 {
						g.directions = append(g.directions, d)
					}
				}
				cell.gradients = append(cell.gradients, g)
			}
			color := lr.fcol(row, col)
			for d := range cell.neighbors {
				y, x := int(vngInterpolateChood[2*d]), int(vngInterpolateChood[2*d+1])
				cell.neighbors[d].near = y*width + x
				if lr.fcol(row+y+base, col+x+base) != color && lr.fcol(row+y*2+base, col+x*2+base) == color {
					cell.neighbors[d].far = (y*width + x) * 2
				}
			}
		}
	}
	return cells
}

// vngInterpolate calculates the missing colors with a threshold for the gradients: only the
// directions with a small difference go into the average.
func (lr *libRaw) vngInterpolate() {
	width, height := lr.sizes.width, lr.sizes.height
	if width < 8 || height < 8 {
		return
	}
	lr.linInterpolate()
	rows, cols := 8, 2
	switch lr.id.filters {
	case 1:
		rows, cols = 16, 16
	case 9:
		rows, cols = 6, 6
	}
	cells := lr.vngCells(rows, cols)
	pattern := lr.colorPattern()
	colors := min(lr.id.colors, 4)
	out := slices.Clone(lr.image)
	each(height-4, func(i int) {
		row := i + 2
		for col := 2; col < width-2; col++ {
			at := row*width + col
			cell := &cells[row%rows*cols+col%cols]
			var total [8]int
			for i := range cell.gradients {
				g := &cell.gradients[i]
				diff := abs(int(lr.image[at+g.from][g.color])-int(lr.image[at+g.to][g.color])) << g.shift
				for _, d := range g.directions {
					total[d] += diff
				}
			}
			low, high := total[0], total[0]
			for _, v := range total[1:] {
				low, high = min(low, v), max(high, v)
			}
			if high == 0 {
				continue
			}
			color := int(pattern[row%patternSize][col%patternSize])
			center := &lr.image[at]
			var sum [4]int
			count := 0
			for d, v := range total {
				if v > low+high>>1 {
					continue
				}
				n := &cell.neighbors[d]
				near := &lr.image[at+n.near]
				for c := range colors {
					if c == color && n.far != 0 {
						sum[c] += (int(center[c]) + int(lr.image[at+n.far][c])) >> 1
					} else {
						sum[c] += int(near[c])
					}
				}
				count++
			}
			for c := range colors {
				t := int(center[color])
				if c != color {
					t += (sum[c] - sum[color]) / count
				}
				out[at][c] = uint16(clip(t))
			}
		}
	})
	lr.image = out
}

// ppgInterpolate calculates the missing colors in groups of pixels. It uses the direction in
// which the green pixels have the smallest differences.
func (lr *libRaw) ppgInterpolate() {
	width, height := lr.sizes.width, lr.sizes.height
	lr.borderInterpolate(3)
	steps := [2]int{1, width}
	each(max(height-6, 0), func(i int) {
		row := i + 3
		col := 3 + lr.fc(row, 3)&1
		c := lr.fc(row, col)
		for ; col < width-3; col += 2 {
			at := row*width + col
			v := func(i, c int) int { return int(lr.image[at+i][c]) }
			var guess, diff [2]int
			for i, d := range steps {
				guess[i] = (v(-d, 1)+v(0, c)+v(d, 1))*2 - v(-2*d, c) - v(2*d, c)
				diff[i] = (abs(v(-2*d, c)-v(0, c))+abs(v(2*d, c)-v(0, c))+abs(v(-d, 1)-v(d, 1)))*3 +
					(abs(v(3*d, 1)-v(d, 1))+abs(v(-3*d, 1)-v(-d, 1)))*2
			}
			i := b2i(diff[0] > diff[1])
			d := steps[i]
			lr.image[at][1] = uint16(ulim(guess[i]>>2, v(d, 1), v(-d, 1)))
		}
	})
	// Calculate red and blue for each green pixel.
	each(max(height-2, 0), func(i int) {
		row := i + 1
		col := 1 + lr.fc(row, 2)&1
		c := lr.fc(row, col+1)
		for ; col < width-1; col += 2 {
			at := row*width + col
			v := func(i, c int) int { return int(lr.image[at+i][c]) }
			for _, d := range steps {
				lr.image[at][c] = uint16(clip((v(-d, c) + v(d, c) + 2*v(0, 1) - v(-d, 1) - v(d, 1)) >> 1))
				c = 2 - c
			}
		}
	})
	// Calculate blue for red pixels, and red for blue pixels.
	each(max(height-2, 0), func(i int) {
		row := i + 1
		col := 1 + lr.fc(row, 1)&1
		c := 2 - lr.fc(row, col)
		for ; col < width-1; col += 2 {
			at := row*width + col
			v := func(i, c int) int { return int(lr.image[at+i][c]) }
			var guess, diff [2]int
			for i, d := range [2]int{width + 1, width - 1} {
				diff[i] = abs(v(-d, c)-v(d, c)) + abs(v(-d, 1)-v(0, 1)) + abs(v(d, 1)-v(0, 1))
				guess[i] = v(-d, c) + v(d, c) + 2*v(0, 1) - v(-d, 1) - v(d, 1)
			}
			if diff[0] != diff[1] {
				lr.image[at][c] = uint16(clip(guess[b2i(diff[0] > diff[1])] >> 1))
			} else {
				lr.image[at][c] = uint16(clip((guess[0] + guess[1]) >> 2))
			}
		}
	})
}

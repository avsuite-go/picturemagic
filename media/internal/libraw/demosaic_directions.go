// Copyright 2013 Anton Petrusevich
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from aahd_demosaic.cpp and dht_demosaic.cpp in LibRaw 0.22.3.

package libraw

// demosaicMargin is the number of additional pixels at each edge in the methods DHT and AAHD.
const demosaicMargin = 4

// The bits of a directionMap.
const (
	dirStrongHV   = 1 // The horizontal or vertical direction is much better than the other one.
	dirHorizontal = 2
	dirVertical   = 4
	dirStrongDiag = 8  // The diagonal direction is much better than the other one.
	dirFalling    = 16 // From the top left to the bottom right.
	dirRising     = 32 // From the bottom left to the top right.
	dirHot        = 64 // The pixel is defective.
)

// directionMap has the best directions to calculate the missing colors of each pixel.
type directionMap struct {
	cells  []uint8
	stride int
}

// refine changes the direction of a pixel to the other direction, if more pixels around have the
// other direction, and the neighbors in the current direction do not have it.
//
// Parameters:
//   - at: the index of the pixel.
//   - first, second: the bits of the two directions.
//   - along: the distances of the neighbors in the two directions.
//   - around: the distances of the pixels around.
//   - limit: the number of pixels with the other direction that is not sufficient.
func (m *directionMap) refine(at int, first, second uint8, along [2]int, around []int, limit int) {
	current, other, step := first, second, along[0]
	if m.cells[at]&second != 0 {
		current, other, step = second, first, along[1]
	}
	count := 0
	for _, d := range around {
		if m.cells[at+d]&other != 0 {
			count++
		}
	}
	if count > limit && (m.cells[at-step]|m.cells[at+step])&current == 0 {
		m.cells[at] = m.cells[at]&^current | other
	}
}

// refineHV corrects the horizontal and the vertical directions of the full picture.
//
// Parameters:
//   - width, height: the size of the picture.
//   - keep: the bits of the pixels that stay as they are in the first two passes.
func (m *directionMap) refineHV(width, height int, keep uint8) {
	around := []int{-m.stride, m.stride, -1, 1}
	along := [2]int{1, m.stride}
	for pass := range 2 {
		// The pixels of one pass are not neighbors.
		each(height, func(row int) {
			at := (row+demosaicMargin)*m.stride + demosaicMargin
			for col := row&1 ^ pass; col < width; col += 2 {
				if m.cells[at+col]&keep == 0 {
					m.refine(at+col, dirHorizontal, dirVertical, along, around, 2)
				}
			}
		})
	}
	m.refineIsolated(width, height, dirStrongHV, dirHorizontal, dirVertical, along, around)
}

// refineIsolated corrects the pixels for which all pixels around have the other direction.
//
// Parameters:
//   - width, height: the size of the picture.
//   - keep: the bits of the pixels that stay as they are.
//   - first, second, along, around: as for refine.
func (m *directionMap) refineIsolated(width, height int, keep, first, second uint8, along [2]int, around []int) {
	for row := range height {
		at := (row+demosaicMargin)*m.stride + demosaicMargin
		for ; at < (row+demosaicMargin)*m.stride+demosaicMargin+width; at++ {
			if m.cells[at]&keep == 0 {
				m.refine(at, first, second, along, around, len(around)-1)
			}
		}
	}
}

// bayerRow gives the first column of a row with red or blue, and this color.
//
// Parameters:
//   - row: the row.
func (lr *libRaw) bayerRow(row int) (start, color int) {
	start = lr.fcol(row, 0) & 1
	return start, lr.fcol(row, start)
}

// marginImage is a picture with a margin, and the range of its colors.
type marginImage[T uint16 | float32] struct {
	pixels   [][3]T
	stride   int
	smallest [3]T
	largest  [3]T
}

// newMarginImage copies the raw samples of the picture to a picture with a margin.
//
// Parameters:
//   - lr: the picture.
//   - empty: the value for samples that are missing or zero.
func newMarginImage[T uint16 | float32](lr *libRaw, empty T) *marginImage[T] {
	width, height := lr.sizes.width, lr.sizes.height
	m := &marginImage[T]{stride: width + 2*demosaicMargin}
	m.pixels = make([][3]T, m.stride*(height+2*demosaicMargin))
	if empty != 0 {
		for i := range m.pixels {
			m.pixels[i] = [3]T{empty, empty, empty}
		}
	}
	for c := range 3 {
		m.smallest[c] = T(lr.image[0][c])
	}
	for row := range height {
		line := m.pixels[(row+demosaicMargin)*m.stride+demosaicMargin:]
		for col := range width {
			c := lr.fcol(row, col&1)
			if c == 3 {
				c = 1
			}
			if v := lr.image[row*width+col][c]; v != 0 {
				m.largest[c] = max(m.largest[c], T(v))
				m.smallest[c] = min(m.smallest[c], T(v))
				line[col][c] = T(v)
			}
		}
	}
	return m
}

// extreme tells if a sample is larger than all samples around, or smaller than all.
//
// Parameters:
//   - at: the index of the pixel.
//   - own: the color of the pixel.
//   - side, vertical: the colors of the horizontal and of the vertical neighbors.
func (m *marginImage[T]) extreme(at, own, side, vertical int) bool {
	p, w := m.pixels, m.stride
	c := p[at][own]
	if c > p[at+1][side] {
		return c > p[at-1][side] && c > p[at-w][vertical] && c > p[at+w][vertical] &&
			c > p[at+2][own] && c > p[at-2][own] && c > p[at-2*w][own] && c > p[at+2*w][own]
	}
	return c < p[at+1][side] && c < p[at-1][side] && c < p[at-w][vertical] && c < p[at+w][vertical] &&
		c < p[at+2][own] && c < p[at-2][own] && c < p[at-2*w][own] && c < p[at+2*w][own]
}

// average8 gives the average of the eight nearest samples of the same color in a square.
//
// Parameters:
//   - at: the index of the pixel.
//   - c: the color.
func (m *marginImage[T]) average8(at, c int) float32 {
	p, w := m.pixels, 2*m.stride
	sum := float32(p[at-w-2][c]) + float32(p[at-w][c]) + float32(p[at-w+2][c]) + float32(p[at-2][c]) +
		float32(p[at+2][c]) + float32(p[at+w-2][c]) + float32(p[at+w][c]) + float32(p[at+w+2][c])
	return sum / 8
}

// eachExtreme calls a function for each sample that is larger or smaller than all samples around.
//
// Parameters:
//   - lr: the picture.
//   - f: the function. Its parameters are the same as those of extreme.
func (m *marginImage[T]) eachExtreme(lr *libRaw, f func(at, own, side, vertical int)) {
	for row := range lr.sizes.height {
		start, color := lr.bayerRow(row)
		first := (row+demosaicMargin)*m.stride + demosaicMargin
		for at := first + start; at < first+lr.sizes.width; at += 2 {
			if m.extreme(at, color, 1, 1) {
				f(at, color, 1, 1)
			}
		}
		for at := first + (start ^ 1); at < first+lr.sizes.width; at += 2 {
			if m.extreme(at, 1, color, color^2) {
				f(at, 1, color, color^2)
			}
		}
	}
}

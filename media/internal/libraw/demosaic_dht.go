// Copyright 2013 Anton Petrusevich
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from dht_demosaic.cpp in LibRaw 0.22.3.

package libraw

import "slices"

// ratio gives the quotient of the larger and the smaller of two values. The brightness of two
// pixels with the quotient 2 has a difference of one stop.
//
// Parameters:
//   - a, b: the values.
func ratio(a, b float32) float32 {
	if a > b {
		return a / b
	}
	return b / a
}

// dhtState is the state of the DHT method of Anton Petrusevich.
type dhtState struct {
	*marginImage[float32]
	directionMap
	lr *libRaw
}

// dhtInterpolate calculates the missing colors with the DHT method. It assumes that the quotient
// of two colors changes slowly.
func (lr *libRaw) dhtInterpolate() {
	if !slices.Contains([]uint32{0x16161616, 0x61616161, 0x49494949, 0x94949494}, lr.id.filters) {
		lr.ahdInterpolate()
		return
	}
	s := &dhtState{marginImage: newMarginImage[float32](lr, 0.5), lr: lr}
	s.directionMap = directionMap{make([]uint8, len(s.pixels)), s.marginImage.stride}
	for c := range 3 {
		s.smallest[c] += 0.5
	}
	width, height := lr.sizes.width, lr.sizes.height
	w := s.marginImage.stride
	s.hideHot()
	s.rows(s.findHV)
	s.refineHV(width, height, dirStrongHV)
	s.rows(func(at, own int) {
		if own != 1 {
			s.green(at, own)
		}
	})
	s.rows(s.findDiagonal)
	s.refineIsolated(width, height, dirStrongDiag, dirFalling, dirRising, [2]int{w + 1, w - 1},
		[]int{-w, w, -1, 1, -w - 1, -w + 1, w - 1, w + 1})
	s.rows(func(at, own int) {
		if own != 1 {
			s.redForBlue(at, own^2)
		}
	})
	s.rows(func(at, own int) {
		if own == 1 {
			s.redBlue(at)
		}
	})
	for i := range lr.image {
		if i >= width*height {
			break
		}
		at := (i/width+demosaicMargin)*w + i%width + demosaicMargin
		p := s.pixels[at]
		if s.cells[at]&dirHot != 0 {
			c := lr.fcol(i/width, i%width)
			p[c] = float32(lr.image[i][c])
		}
		lr.image[i] = [4]uint16{uint16(p[0]), uint16(p[1]), uint16(p[2]), uint16(p[1])}
	}
}

// rows calls a function for each pixel, in parallel.
//
// Parameters:
//   - f: the function. Its parameters are the index of the pixel and its color.
func (s *dhtState) rows(f func(at, own int)) {
	each(s.lr.sizes.height, func(row int) {
		start, color := s.lr.bayerRow(row)
		first := (row+demosaicMargin)*s.marginImage.stride + demosaicMargin
		for col := range s.lr.sizes.width {
			if col&1 == start {
				f(first+col, color)
			} else {
				f(first+col, 1)
			}
		}
	})
}

// hideHot replaces the samples of defective pixels with the average of two neighbors.
func (s *dhtState) hideHot() {
	const limit = 64
	p, w := s.pixels, s.marginImage.stride
	s.eachExtreme(s.lr, func(at, own, side, vertical int) {
		if ratio(p[at][own], s.average8(at, own)) <= limit {
			return
		}
		s.cells[at] |= dirHot
		dv := ratio(p[at-2*w][own]*p[at-w][vertical], p[at+2*w][own]*p[at+w][vertical])
		dh := ratio(p[at-2][own]*p[at-1][side], p[at+2][own]*p[at+1][side])
		step := 2 * w
		if dv > dh {
			step = 2
		}
		p[at][own] = (p[at+step][own] + p[at-step][own]) / 2
	})
}

// change gives a measure for the change of the colors in one direction.
//
// Parameters:
//   - at: the index of the pixel.
//   - step: the distance of the next pixel.
//   - own: the color of the pixel.
//   - next: the color of the next pixel.
func (s *dhtState) change(at, step, own, next int) float32 {
	p := s.pixels
	center := p[at][own]
	before, after := p[at-2*step][own], p[at+2*step][own]
	h1 := 2 * p[at-step][next] / (before + center)
	h2 := 2 * p[at+step][next] / (after + center)
	k := ratio(h1, h2) * ratio(center*center, before*after)
	k *= k
	k *= k
	k *= k
	return k * ratio(p[at-3*step][next]*p[at+3*step][next], p[at-step][next]*p[at+step][next])
}

// select2 gives the direction with the smaller change.
//
// Parameters:
//   - first, second: the changes of the directions.
//   - firstBit, secondBit: the bits of the directions.
//   - strong: the bit to add if the difference is large.
//   - limit: the smallest quotient that is a large difference.
func select2(first, second float32, firstBit, secondBit, strong uint8, limit float32) uint8 {
	bit := secondBit
	if first < second {
		bit = firstBit
	}
	if ratio(first, second) > limit {
		bit |= strong
	}
	return bit
}

// findHV selects the horizontal or the vertical direction for a pixel.
//
// Parameters:
//   - at: the index of the pixel.
//   - own: its color.
func (s *dhtState) findHV(at, own int) {
	side, vertical := 1, 1
	if own == 1 {
		row := at/s.marginImage.stride - demosaicMargin
		_, side = s.lr.bayerRow(row)
		vertical = side ^ 2
	}
	s.cells[at] |= select2(s.change(at, 1, own, side), s.change(at, s.marginImage.stride, own, vertical),
		dirHorizontal, dirVertical, dirStrongHV, 256)
}

// findDiagonal selects a diagonal direction for a pixel.
//
// Parameters:
//   - at: the index of the pixel.
//   - own: its color.
func (s *dhtState) findDiagonal(at, own int) {
	p, w := s.pixels, s.marginImage.stride
	k := float32(1)
	if own != 1 {
		k = ratio(p[at-w-1][1]/p[at-w-1][own], p[at+w+1][1]/p[at+w+1][own])
	}
	center := p[at][1] * p[at][1]
	falling := k * ratio(p[at-w-1][1]*p[at+w+1][1], center)
	rising := k * ratio(p[at-w+1][1]*p[at+w-1][1], center)
	s.cells[at] |= select2(rising, falling, dirRising, dirFalling, dirStrongDiag, 1.4)
}

// set stores a calculated sample. It makes the part of the value that is outside of the range
// of the neighbors smaller.
//
// Parameters:
//   - at: the index of the pixel.
//   - c: the color.
//   - v: the value.
//   - a, b: the samples of the neighbors.
func (s *dhtState) set(at, c int, v, a, b float32) {
	low, high := min(a, b)/1.2, float32(max(a, b)*1.2)
	if v < low {
		d := float32(low * 0.6)
		v = low - sqrt32(d*(low-v+d)) + d
	} else if v > high {
		d := float32(high * 0.4)
		v = high + sqrt32(d*(v-high+d)) - d
	}
	if v > s.largest[c] {
		v = s.largest[c]
	} else if v < s.smallest[c] {
		v = s.smallest[c]
	}
	s.pixels[at][c] = v
}

// green calculates green for a red or a blue pixel.
//
// Parameters:
//   - at: the index of the pixel.
//   - own: its color.
func (s *dhtState) green(at, own int) {
	step := 1
	if s.cells[at]&dirVertical != 0 {
		step = s.marginImage.stride
	}
	p := s.pixels
	center, before, after := p[at][own], p[at-2*step][own], p[at+2*step][own]
	h1 := 2 * p[at-step][1] / (before + center)
	h2 := 2 * p[at+step][1] / (after + center)
	b1, b2 := 1/ratio(center, before), 1/ratio(center, after)
	b1, b2 = square(b1), square(b2)
	s.set(at, 1, center*(float32(b1*h1)+float32(b2*h2))/(b1+b2), p[at-step][1], p[at+step][1])
}

// blend calculates a color from two neighbors that have it.
//
// Parameters:
//   - at: the index of the pixel.
//   - step: the distance of the neighbors.
//   - c: the color.
//   - w1, w2: the weights of the neighbors.
func (s *dhtState) blend(at, step, c int, w1, w2 float32) {
	p, q := &s.pixels[at-step], &s.pixels[at+step]
	s.set(at, c, s.pixels[at][1]*(w1*p[c]/p[1]+w2*q[c]/q[1])/(w1+w2), p[c], q[c])
}

// redForBlue calculates red for a blue pixel, or blue for a red pixel.
//
// Parameters:
//   - at: the index of the pixel.
//   - c: the color to calculate.
func (s *dhtState) redForBlue(at, c int) {
	step := s.marginImage.stride - 1
	if s.cells[at]&dirFalling != 0 {
		step = s.marginImage.stride + 1
	}
	center := s.pixels[at][1]
	g1, g2 := 1/ratio(center, s.pixels[at-step][1]), 1/ratio(center, s.pixels[at+step][1])
	s.blend(at, step, c, g1*(g1*g1), g2*(g2*g2))
}

// redBlue calculates red and blue for a green pixel.
//
// Parameters:
//   - at: the index of the pixel.
func (s *dhtState) redBlue(at int) {
	step := 1
	if s.cells[at]&dirVertical != 0 {
		step = s.marginImage.stride
	}
	center := s.pixels[at][1]
	g1, g2 := 1/ratio(center, s.pixels[at-step][1]), 1/ratio(center, s.pixels[at+step][1])
	s.blend(at, step, 0, g1*g1, g2*g2)
	s.blend(at, step, 2, g1*g1, g2*g2)
}

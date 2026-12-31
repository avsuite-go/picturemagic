// Copyright 2013 Anton Petrusevich
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from aahd_demosaic.cpp in LibRaw 0.22.3.

package libraw

import "slices"

// aahd is the state of the modified AHD method of Anton Petrusevich. The index of the pictures
// is the direction: 0 for horizontal and 1 for vertical.
type aahd struct {
	directionMap
	lr     *libRaw
	images [2]*marginImage[uint16]
	yuv    [2][][3]int32
	same   [2][]uint8 // The number of similar neighbors.
}

// aahdInterpolate calculates the missing colors in the horizontal and in the vertical direction,
// and selects the better direction for each pixel.
func (lr *libRaw) aahdInterpolate() {
	m := newMarginImage[uint16](lr, 0)
	s := &aahd{directionMap: directionMap{make([]uint8, len(m.pixels)), m.stride}, lr: lr}
	s.images[0] = m
	s.hideHot(m)
	other := *m
	other.pixels = slices.Clone(m.pixels)
	s.images[1] = &other
	height := lr.sizes.height
	each(height, s.greenRow)
	each(height, s.redBlueRow)
	each(height, s.lastRow)
	s.evaluate()
	s.refineHV(lr.sizes.width, height, 0)
	s.store()
}

// first gives the index of the first pixel in a row.
//
// Parameters:
//   - row: the row.
func (s *aahd) first(row int) int { return (row+demosaicMargin)*s.stride + demosaicMargin }

// hideHot replaces the samples of defective pixels with the average of two neighbors.
//
// Parameters:
//   - m: the picture.
func (s *aahd) hideHot(m *marginImage[uint16]) {
	p, w := m.pixels, m.stride
	m.eachExtreme(s.lr, func(at, own, side, vertical int) {
		c, average := int(p[at][own]), int(m.average8(at, own))
		if c>>4 <= average && c<<4 >= average {
			return
		}
		s.cells[at] |= dirHot
		// change gives the difference of the neighbors in one direction.
		change := func(step, next int) int {
			far := int(p[at-2*step][own]) - int(p[at+2*step][own])
			near := int(p[at-step][next]) - int(p[at+step][next])
			return abs(far) + abs(near) + abs(near-far)
		}
		step := 2 * w
		if change(w, vertical) > change(1, side) {
			step = 2
		}
		p[at][own] = uint16((int(p[at+step][own]) + int(p[at-step][own])) / 2)
	})
}

// set stores a calculated sample, limited to the range of its color.
//
// Parameters:
//   - d: the direction.
//   - at: the index of the pixel.
//   - c: the color.
//   - v: the value.
func (s *aahd) set(d, at, c, v int) {
	m := s.images[d]
	m.pixels[at][c] = uint16(max(min(v, int(m.largest[c])), int(m.smallest[c])))
}

// greenRow calculates green for the red and the blue pixels of a row.
//
// Parameters:
//   - row: the row.
func (s *aahd) greenRow(row int) {
	start, own := s.lr.bayerRow(row)
	for d, step := range [2]int{1, s.stride} {
		p := s.images[d].pixels
		for at := s.first(row) + start; at < s.first(row)+s.lr.sizes.width; at += 2 {
			center, before, after := int(p[at][own]), int(p[at-step][1]), int(p[at+step][1])
			h1 := 2*before - (int(p[at-2*step][own]) + center)
			h2 := 2*after - (int(p[at+2*step][own]) + center)
			v := center + (h1+h2)/4
			low, high := min(before, after), max(before, after)
			low -= low / 8
			high += high / 8
			if v < low {
				v = low - int(sqrt32(float32(low-v)))
			} else if v > high {
				v = high + int(sqrt32(float32(v-high)))
			}
			s.set(d, at, 1, v)
		}
	}
}

// redBlueRow calculates for the green pixels of a row the color of the neighbors in each direction.
//
// Parameters:
//   - row: the row.
func (s *aahd) redBlueRow(row int) {
	start, color := s.lr.bayerRow(row)
	for d, step := range [2]int{1, s.stride} {
		p, c := s.images[d].pixels, color^d<<1
		for at := s.first(row) + (start ^ 1); at < s.first(row)+s.lr.sizes.width; at += 2 {
			h1 := int(p[at-step][c]) - int(p[at-step][1])
			h2 := int(p[at+step][c]) - int(p[at+step][1])
			s.set(d, at, c, int(p[at][1])+(h1+h2)/2)
		}
	}
}

// lastRow calculates the last missing color for the pixels of a row. It uses the pair of
// neighbors with the smallest change.
//
// Parameters:
//   - row: the row.
func (s *aahd) lastRow(row int) {
	w := s.stride
	steps := [2][3]int{{-w - 1, -w, -w + 1}, {-w - 1, -1, w - 1}}
	start, color := s.lr.bayerRow(row)
	for col := range s.lr.sizes.width {
		at := s.first(row) + col
		for d := range 2 {
			p := s.images[d].pixels
			c := color ^ 2
			if col&1 != start {
				c ^= d << 1
			}
			center := int(p[at][1])
			best, change := 0, 0
			for _, a := range steps[d] {
				g1, v1 := int(p[at+a][1]), int(p[at+a][c])
				for _, b := range steps[d] {
					g2, v2 := int(p[at-b][1]), int(p[at-b][c])
					if n := abs(2*center-(g1+g2)) + abs(v1-v2)/4 + abs(v1-g1+g2-v2)/4; change == 0 || n < change {
						change = n
						best = v1 - g1 + v2 - g2
					}
				}
			}
			s.set(d, at, c, center+best/2)
		}
	}
}

// toYUV changes the pixels of both pictures to a color space with brightness and color.
func (s *aahd) toYUV() {
	coefficients := [3][3]float32{{0.2627, 0.6780, 0.0593}, {-0.13963, -0.36037, 0.5}, {0.5034, -0.4629, -0.0405}}
	var matrix [3][3]float32
	for i := range 3 {
		for j := range 3 {
			for k := range 3 {
				matrix[i][j] += float32(coefficients[i][k] * s.lr.color.rgbCam[k][j])
			}
		}
	}
	var gamma [0x10000]uint16
	for i := range gamma {
		r := float32(i) / 0x10000
		if float64(r) < 0.0181 {
			r *= 4.5
		} else {
			r = float32(1.0993*pow32(r, 0.45)) - 0.0993
		}
		gamma[i] = uint16(0x10000 * r)
	}
	for d, m := range s.images {
		s.yuv[d] = make([][3]int32, len(m.pixels))
		each(len(m.pixels)/m.stride, func(row int) {
			for at := row * m.stride; at < (row+1)*m.stride; at++ {
				p := &m.pixels[at]
				r, g, b := float32(gamma[p[0]]), float32(gamma[p[1]]), float32(gamma[p[2]])
				for i := range matrix {
					s.yuv[d][at][i] = int32(float32(matrix[i][0]*r) + float32(matrix[i][1]*g) + float32(matrix[i][2]*b))
				}
			}
		})
	}
}

// distance gives the square of the color difference of two pixels. It can overflow, as in LibRaw.
//
// Parameters:
//   - p, q: the pixels.
func distance(p, q *[3]int32) int32 { return square(p[1]-q[1]) + square(p[2]-q[2]) }

// bend gives the square of the second derivative at a pixel. It can overflow, as in LibRaw.
//
// Parameters:
//   - p: the picture.
//   - at: the index of the pixel.
//   - step: the distance of the neighbors.
func bend(p [][3]int32, at, step int) int32 {
	a, b, c := &p[at-step], &p[at], &p[at+step]
	return square(2*b[0]-a[0]-c[0]) + square(2*b[1]-a[1]-c[1]) + square(2*b[2]-a[2]-c[2])
}

// evaluate selects the better direction for each pixel.
func (s *aahd) evaluate() {
	s.toYUV()
	for d := range s.same {
		s.same[d] = make([]uint8, len(s.cells))
	}
	// A pixel changes the numbers of pixels up to three rows away. Thus bands that are not adjacent are independent.
	const band = 8
	height := s.lr.sizes.height
	for odd := range 2 {
		each((height+band-1)/band/2+1, func(pair int) {
			start := (2*pair + odd) * band
			for row := start; row < min(start+band, height); row++ {
				for at := s.first(row); at < s.first(row)+s.lr.sizes.width; at++ {
					s.countSimilar(at)
				}
			}
		})
	}
	w := s.stride
	each(height, func(row int) {
		for at := s.first(row); at < s.first(row)+s.lr.sizes.width; at++ {
			var sum [2]int
			for d, same := range s.same {
				for _, first := range [3]int{at - w - 1, at - 1, at + w - 1} {
					sum[d] += int(same[first]) + int(same[first+1]) + int(same[first+2])
				}
			}
			if sum[0] != sum[1] {
				s.cells[at] |= dirStrongHV | pick[uint8](sum[1] > sum[0], dirVertical, dirHorizontal)
				continue
			}
			vertical := bend(s.yuv[1], at, w) + bend(s.yuv[1], at-w, w)/2 + bend(s.yuv[1], at+w, w)/2
			horizontal := bend(s.yuv[0], at, 1) + bend(s.yuv[0], at-1, 1)/2 + bend(s.yuv[0], at+1, 1)/2
			s.cells[at] |= pick[uint8](vertical > horizontal, dirHorizontal, dirVertical)
		}
	})
}

// countSimilar compares a pixel with its neighbors, and counts each similar neighbor.
//
// Parameters:
//   - at: the index of the pixel.
func (s *aahd) countSimilar(at int) {
	steps := [4]int{-1, 1, -s.stride, s.stride}
	var light, color [2][4]int32
	for d := range 2 {
		p := &s.yuv[d][at]
		for k, step := range steps {
			q := &s.yuv[d][at+step]
			light[d][k], color[d][k] = abs(p[0]-q[0]), distance(p, q)
		}
	}
	lightLimit := min(max(light[0][0], light[0][1]), max(light[1][2], light[1][3]))
	colorLimit := min(max(color[0][0], color[0][1]), max(color[1][2], color[1][3]))
	for d := range 2 {
		p := &s.yuv[d][at]
		for k, step := range steps {
			if light[d][k] > lightLimit || color[d][k] > colorLimit {
				continue
			}
			s.same[d][at+step]++
			if k/2 != d {
				continue
			}
			// Examine also the next pixels in the direction of the picture.
			for far := 2 * step; far != 4*step; far += step {
				q := &s.yuv[d][at+far]
				if abs(p[0]-q[0]) >= lightLimit || distance(p, q) >= colorLimit {
					break
				}
				s.same[d][at+far]++
			}
		}
	}
}

// store writes the pixels of the better direction to the picture. Defective pixels get their
// original sample.
func (s *aahd) store() {
	width := s.lr.sizes.width
	each(s.lr.sizes.height, func(row int) {
		for col := range width {
			at := s.first(row) + col
			out := &s.lr.image[row*width+col]
			p := s.images[b2i(s.cells[at]&dirVertical != 0)].pixels[at]
			if s.cells[at]&dirHot != 0 {
				c := s.lr.fcol(row, col)
				p[c] = out[c]
			}
			*out = [4]uint16{p[0], p[1], p[2], p[1]}
		}
	})
}

// Copyright 2019-2025 LibRaw LLC (info@libraw.org)
// Copyright (dcraw.c) 1997-2018 by Dave Coffin
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from xtrans_demosaic.cpp in LibRaw 0.22.3.

package libraw

import (
	"math"
	"slices"
)

// xtransOrth has the four directions, as pairs of rows and columns.
var xtransOrth = [12]int{1, 0, 0, 1, -1, 0, 0, -1, 1, 0, 0, 1}

// xtransHexagons has the offsets of the green pixels around a pixel that is not green, and around
// a green pixel.
var xtransHexagons = [2][16]int{{0, 1, 0, -1, 2, 0, -1, 0, 1, 1, 1, -1}, {0, 1, 0, -2, 1, 0, -2, 0, 1, 1, -2, -2, 1, -1, -1, 1}}

// xtransLayout tells where the green pixels are in the X-Trans pattern.
type xtransLayout struct {
	hexInImage [3][3][8]int // The offsets of the green pixels around each pixel, in the picture.
	hexInTile  [3][3][8]int // The same, in a part of the picture.
	row, col   int          // The position of the green pixel that has no green neighbors at its sides.
}

// xtransLayout examines the color filter pattern. It stops the decoder if the pattern is not correct.
func (lr *libRaw) xtransLayout() *xtransLayout {
	var count [4]int
	for _, line := range lr.id.xtrans {
		for _, c := range line {
			count[c&3]++
		}
	}
	if count[0] < 6 || count[0] > 10 || count[1] < 16 || count[1] > 24 || count[2] < 6 || count[2] > 10 || count[3] != 0 {
		panic(errCorrupt)
	}
	const unset = 32700
	var t xtransLayout
	for i := range 9 {
		for c := range 8 {
			t.hexInImage[i/3][i%3][c] = unset
		}
	}
	for row := range 3 {
		for col := range 3 {
			for ng, d := 0, 0; d < 10; d += 2 {
				g := b2i(lr.xtransColor(row, col) == 1)
				if lr.xtransColor(row+xtransOrth[d]+6, col+xtransOrth[d+2]+6) == 1 {
					ng = 0
				} else {
					ng++
				}
				if ng == 4 {
					t.row, t.col = row, col
				}
				if ng != g+1 {
					continue
				}
				for c := range 8 {
					a, b := xtransHexagons[g][c*2], xtransHexagons[g][c*2+1]
					v := xtransOrth[d]*a + xtransOrth[d+1]*b
					h := xtransOrth[d+2]*a + xtransOrth[d+3]*b
					t.hexInImage[row][col][c^g*2&d] = h + v*lr.sizes.width
					t.hexInTile[row][col][c^g*2&d] = h + v*tileSize
				}
			}
		}
	}
	for i := range 9 {
		if slices.Contains(t.hexInImage[i/3][i%3][:], unset) {
			panic(errCorrupt)
		}
	}
	return &t
}

// xtransColor gives the color of a pixel.
//
// Parameters:
//   - row, col: the position, which must not be negative.
func (lr *libRaw) xtransColor(row, col int) int { return int(lr.id.xtrans[row%6][col%6]) }

// xtransGreenLimits sets the second and the fourth channel of the pixels that are not green to
// the smallest and the largest green value around.
//
// Parameters:
//   - layout: the pattern.
func (lr *libRaw) xtransGreenLimits(layout *xtransLayout) {
	width, height := lr.sizes.width, lr.sizes.height
	retries := 0
	for row := 2; row < height-2; row++ {
		low, high := uint16(0xffff), uint16(0)
		for col := 2; col < width-2; col++ {
			if lr.xtransColor(row, col) == 1 {
				low, high = 0xffff, 0
				continue
			}
			at := row*width + col
			if high == 0 {
				for _, d := range layout.hexInImage[row%3][col%3][:6] {
					v := lr.image[at+d][1]
					low, high = min(low, v), max(high, v)
				}
			}
			lr.image[at][1], lr.image[at][3] = low, high
			// Pixels in blocks of 2×2 use the same limits.
			switch (row - layout.row) % 3 {
			case 1:
				if row < height-3 {
					row++
					col--
				}
			case 2:
				low, high = 0xffff, 0
				col += 2
				if col < width-3 && row > 2 {
					row--
					retries++
					if retries > width*height {
						panic(errCorrupt)
					}
				}
			}
		}
	}
}

// xtransPlane has the pixels of a part of the picture for one direction.
type xtransPlane [tileSize * tileSize][3]uint16

// xtransTile is the memory for one part of the picture.
type xtransTile struct {
	lr        *libRaw
	layout    *xtransLayout
	planes    []*xtransPlane // One picture for each direction, and again for the other passes.
	lab       [tileSize * tileSize][3]int16
	slopes    []*[tileSize * tileSize]float32 // The second derivative of the color, for each direction.
	same      []*[tileSize * tileSize]uint8   // The number of similar neighbors, for each direction.
	top, left int                             // The position in the picture.
	rows      int                             // The size of the part.
	cols      int
}

// xtransInterpolate calculates the missing colors of pictures from Fujifilm X-Trans sensors,
// with the method of Frank Markesteijn.
//
// Parameters:
//   - passes: the number of passes, 1 or 3. More passes have a better quality.
func (lr *libRaw) xtransInterpolate(passes int) {
	width, height := lr.sizes.width, lr.sizes.height
	if width < tileSize || height < tileSize || lr.id.filters != 9 {
		panic(errCorrupt)
	}
	layout := lr.xtransLayout()
	lab := lr.newLabConverter()
	lr.xtransGreenLimits(layout)
	directions := 4
	if passes > 1 {
		directions = 8
	}
	out := slices.Clone(lr.image)
	const step = tileSize - 16
	each((height-22+step-1)/step, func(i int) {
		tile := &xtransTile{lr: lr, layout: layout, top: 3 + i*step}
		for range directions {
			tile.planes = append(tile.planes, new(xtransPlane))
			tile.slopes = append(tile.slopes, new([tileSize * tileSize]float32))
			tile.same = append(tile.same, new([tileSize * tileSize]uint8))
		}
		for left := 3; left < width-19; left += step {
			tile.left = left
			tile.rows, tile.cols = min(tileSize, height-3-tile.top), min(tileSize, width-3-left)
			tile.load()
			planes := tile.planes
			for pass := range passes {
				if pass == 1 {
					for d := range 4 {
						*tile.planes[d+4] = *tile.planes[d]
					}
					planes = tile.planes[4:]
				}
				if pass != 0 {
					tile.refineGreen(planes)
				}
				tile.solitaryGreen(planes)
				tile.redForBlue(planes)
				tile.greenBlocks(planes)
			}
			tile.compare(lab)
			tile.combine(out)
		}
	})
	lr.image = out
	lr.borderInterpolate(8)
}

// color gives the color of a pixel of the part.
//
// Parameters:
//   - y, x: the position in the part.
func (t *xtransTile) color(y, x int) int { return t.lr.xtransColor(t.top+y, t.left+x) }

// alone tells if a row has green pixels without green neighbors at the sides.
//
// Parameters:
//   - y: the row in the part.
func (t *xtransTile) alone(y int) bool { return (t.top+y-t.layout.row)%3 == 0 }

// limitGreen limits a green value to the range of the green pixels around.
//
// Parameters:
//   - v: the value.
//   - pixel: the pixel of the picture, which has the limits.
func limitGreen(v int, pixel *[4]uint16) uint16 {
	return uint16(max(int(pixel[1]), min(v, int(pixel[3]))))
}

// load reads the part of the picture, and calculates green in four directions.
func (t *xtransTile) load() {
	width := t.lr.sizes.width
	image := t.lr.image
	first := t.planes[0]
	for y := range t.rows {
		line := image[(t.top+y)*width+t.left:]
		for x := range t.cols {
			copy(first[y*tileSize+x][:], line[x][:3])
		}
	}
	for d := 1; d < 4; d++ {
		*t.planes[d] = *first
	}
	for y := range t.rows {
		swap := b2i(t.alone(y))
		for x := range t.cols {
			f := t.color(y, x)
			if f == 1 {
				continue
			}
			at := (t.top+y)*width + t.left + x
			v := func(d, c int) int { return int(image[at+d][c]) }
			hex := &t.layout.hexInImage[(t.top+y)%3][(t.left+x)%3]
			green := [4]int{
				174*(v(hex[1], 1)+v(hex[0], 1)) - 46*(v(2*hex[1], 1)+v(2*hex[0], 1)),
				223*v(hex[3], 1) + v(hex[2], 1)*33 + 92*(v(0, f)-v(-hex[2], f)),
			}
			for c := range 2 {
				h := hex[4+c]
				green[2+c] = 164*v(h, 1) + 92*v(-2*h, 1) + 33*(2*v(0, f)-v(3*h, f)-v(-3*h, f))
			}
			for c, g := range green {
				t.planes[c^swap][y*tileSize+x][1] = limitGreen(g>>8, &image[at])
			}
		}
	}
}

// refineGreen calculates green again from the calculated values of nearer pixels.
//
// Parameters:
//   - planes: the pictures of the four directions.
func (t *xtransTile) refineGreen(planes []*xtransPlane) {
	for y := 2; y < t.rows-2; y++ {
		swap := b2i(t.alone(y))
		for x := 2; x < t.cols-2; x++ {
			f := t.color(y, x)
			if f == 1 {
				continue
			}
			pixel := &t.lr.image[(t.top+y)*t.lr.sizes.width+t.left+x]
			hex := &t.layout.hexInTile[(t.top+y)%3][(t.left+x)%3]
			at := y*tileSize + x
			for d := 3; d < 6; d++ {
				plane := planes[(d-2)^swap]
				far, near := &plane[at-2*hex[d]], &plane[at+hex[d]]
				v := int(far[1]) + 2*int(near[1]) - int(far[f]) - 2*int(near[f]) + 3*int(plane[at][f])
				plane[at][1] = limitGreen(v/3, pixel)
			}
		}
	}
}

// solitaryGreen calculates red and blue for the green pixels without green neighbors at the sides.
//
// Parameters:
//   - planes: the pictures of the four directions.
func (t *xtransTile) solitaryGreen(planes []*xtransPlane) {
	for y := (t.top-t.layout.row+4)/3*3 + t.layout.row - t.top; y < t.rows-2; y += 3 {
		for x := (t.left-t.layout.col+4)/3*3 + t.layout.col - t.left; x < t.cols-2; x += 3 {
			at := y*tileSize + x
			h := t.color(y, x+1)
			if h == 1 {
				break // The pattern is not correct.
			}
			var diff [6]float32
			var color [3][6]int
			d := 0
			for i, step := 0, 1; i < 6; i++ {
				plane := planes[d]
				green := int(plane[at][1])
				var sum float32
				for c := range 2 {
					p, q := &plane[at+step<<c], &plane[at-step<<c]
					g := 2*green - int(p[1]) - int(q[1])
					color[h][i] = g + int(p[h]) + int(q[h])
					if i > 1 {
						sum += square(float32(int(p[1])-int(q[1])-int(p[h])+int(q[h]))) + square(float32(g))
					}
					h ^= 2
				}
				diff[i] = sum
				if i > 1 && i&1 != 0 && diff[i-1] < diff[i] {
					color[0][i], color[2][i] = color[0][i-1], color[2][i-1]
				}
				if i < 2 || i&1 != 0 {
					plane[at][0], plane[at][2] = uint16(clip(color[0][i]/2)), uint16(clip(color[2][i]/2))
					d++
				}
				step ^= tileSize ^ 1
				h ^= 2
			}
		}
	}
}

// redForBlue calculates red for the blue pixels, and blue for the red pixels.
//
// Parameters:
//   - planes: the pictures of the four directions.
func (t *xtransTile) redForBlue(planes []*xtransPlane) {
	for y := 3; y < t.rows-3; y++ {
		near := tileSize
		if t.alone(y) {
			near = 1
		}
		far := 3 * (near ^ tileSize ^ 1)
		for x := 3; x < t.cols-3; x++ {
			f := 2 - t.color(y, x)
			if f == 1 {
				continue
			}
			at := y*tileSize + x
			for d, plane := range planes[:4] {
				g := int(plane[at][1])
				change := func(step int) int { return abs(g-int(plane[at+step][1])) + abs(g-int(plane[at-step][1])) }
				step := far
				if d > 1 || (d^near)&1 != 0 || change(near) < 2*change(far) {
					step = near
				}
				p, q := &plane[at+step], &plane[at-step]
				plane[at][f] = uint16(clip((int(p[f]) + int(q[f]) + 2*g - int(p[1]) - int(q[1])) / 2))
			}
		}
	}
}

// greenBlocks calculates red and blue for the blocks of 2×2 green pixels.
//
// Parameters:
//   - planes: the pictures of the directions.
func (t *xtransTile) greenBlocks(planes []*xtransPlane) {
	for y := 2; y < t.rows-2; y++ {
		if t.alone(y) {
			continue
		}
		for x := 2; x < t.cols-2; x++ {
			if (t.left+x-t.layout.col)%3 == 0 {
				continue
			}
			at := y*tileSize + x
			hex := &t.layout.hexInTile[(t.top+y)%3][(t.left+x)%3]
			for d, plane := range planes[:4] {
				p, q := &plane[at+hex[2*d]], &plane[at+hex[2*d+1]]
				// If the two pixels are not opposite, the first one is nearer and has a double weight.
				weight := 1
				if hex[2*d]+hex[2*d+1] != 0 {
					weight = 2
				}
				g := (weight+1)*int(plane[at][1]) - weight*int(p[1]) - int(q[1])
				for c := 0; c < 3; c += 2 {
					plane[at][c] = uint16(clip((g + weight*int(p[c]) + int(q[c])) / (weight + 1)))
				}
			}
		}
	}
}

// compare counts for each pixel and direction the neighbors with a smooth change of the color.
//
// Parameters:
//   - lab: the color converter.
func (t *xtransTile) compare(lab *labConverter) {
	steps := [4]int{1, tileSize, tileSize + 1, tileSize - 1}
	for d, plane := range t.planes {
		for y := 2; y < t.rows-2; y++ {
			for at := y*tileSize + 2; at < y*tileSize+t.cols-2; at++ {
				t.lab[at] = lab.convert(&plane[at])
			}
		}
		step := steps[d&3]
		for y := 3; y < t.rows-3; y++ {
			for at := y*tileSize + 3; at < y*tileSize+t.cols-3; at++ {
				l, p, q := &t.lab[at], &t.lab[at+step], &t.lab[at-step]
				g := 2*int(l[0]) - int(p[0]) - int(q[0])
				// The sum can overflow, as in LibRaw.
				t.slopes[d][at] = float32(int32(square(g) + square(2*int(l[1])-int(p[1])-int(q[1])+g*500/232) +
					square(2*int(l[2])-int(p[2])-int(q[2])-g*500/580)))
			}
		}
		clear(t.same[d][:])
	}
	for y := 4; y < t.rows-4; y++ {
		for at := y*tileSize + 4; at < y*tileSize+t.cols-4; at++ {
			limit := float32(math.MaxFloat32)
			for _, s := range t.slopes {
				limit = min(limit, s[at])
			}
			limit *= 8
			for d, s := range t.slopes {
				a, b, c := s[at-tileSize-1:][:3], s[at-1:][:3], s[at+tileSize-1:][:3]
				t.same[d][at] = uint8(b2i(a[0] <= limit) + b2i(a[1] <= limit) + b2i(a[2] <= limit) +
					b2i(b[0] <= limit) + b2i(b[1] <= limit) + b2i(b[2] <= limit) +
					b2i(c[0] <= limit) + b2i(c[1] <= limit) + b2i(c[2] <= limit))
			}
		}
	}
}

// scoreRow adds the numbers of similar neighbors in the area of 5×5 pixels around each pixel of a row.
//
// Parameters:
//   - d: the direction.
//   - y: the row in the part.
//   - to: the place for the sums. The first two and the last two are not set.
func (t *xtransTile) scoreRow(d, y int, to *[tileSize]int) {
	var columns [tileSize]int
	for row := y - 2; row <= y+2; row++ {
		for x, n := range t.same[d][row*tileSize:][:tileSize] {
			columns[x] += int(n)
		}
	}
	sum := columns[0] + columns[1] + columns[2] + columns[3]
	for x := 2; x < tileSize-2; x++ {
		sum += columns[x+2]
		to[x] = sum
		sum -= columns[x-2]
	}
}

// combine writes the average of the best directions to the picture.
//
// Parameters:
//   - out: the picture.
func (t *xtransTile) combine(out [][4]uint16) {
	width, height := t.lr.sizes.width, t.lr.sizes.height
	rows, cols := t.rows, t.cols
	if height-t.top < tileSize+4 {
		rows = height - t.top + 2
	}
	if width-t.left < tileSize+4 {
		cols = width - t.left + 2
	}
	var scores [8][tileSize]int
	for y := min(t.top, 8); y < rows-8; y++ {
		for d := range t.same {
			t.scoreRow(d, y, &scores[d])
		}
		for x := min(t.left, 8); x < cols-8; x++ {
			at := y*tileSize + x
			var score [8]int
			for d := range t.same {
				score[d] = scores[d][x]
			}
			for d := range len(t.same) - 4 {
				if score[d] < score[d+4] {
					score[d] = 0
				} else if score[d] > score[d+4] {
					score[d+4] = 0
				}
			}
			limit := slices.Max(score[:])
			limit -= limit >> 3
			var sum [3]int
			count := 0
			for d, plane := range t.planes {
				if score[d] < limit {
					continue
				}
				for c, v := range plane[at] {
					sum[c] += int(v)
				}
				count++
			}
			pixel := &out[(t.top+y)*width+t.left+x]
			for c, v := range sum {
				pixel[c] = uint16(v / count)
			}
		}
	}
}

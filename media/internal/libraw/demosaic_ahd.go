// Copyright 2019-2025 LibRaw LLC (info@libraw.org)
// Copyright (dcraw.c) 1997-2018 by Dave Coffin
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from ahd_demosaic.cpp in LibRaw 0.22.3.

package libraw

// labConverter changes pixels of the camera to the CIELab color space.
type labConverter struct {
	cubeRoot [0x10000]float32
	xyzCam   [3][4]float32
	colors   int
}

// newLabConverter makes the converter for the colors of the camera.
func (lr *libRaw) newLabConverter() *labConverter {
	t := &labConverter{colors: lr.id.colors}
	for i := range t.cubeRoot {
		r := float32(i) / 65535
		if r > 0.008856 {
			t.cubeRoot[i] = pow32(r, 1.0/3)
		} else {
			t.cubeRoot[i] = float32(7.787*r) + 16.0/116
		}
	}
	for i := range 3 {
		for j := range t.colors {
			for k := range 3 {
				t.xyzCam[i][j] += float32(xyzRgb[i][k] * float64(lr.color.rgbCam[k][j]) / float64(d65White[i]))
			}
		}
	}
	return t
}

// convert gives the color of a pixel in units of 1/64.
//
// Parameters:
//   - rgb: the pixel.
func (t *labConverter) convert(rgb *[3]uint16) [3]int16 {
	x, y, z := float32(0.5), float32(0.5), float32(0.5)
	for c := range min(t.colors, 3) {
		v := float32(rgb[c])
		x += float32(t.xyzCam[0][c] * v)
		y += float32(t.xyzCam[1][c] * v)
		z += float32(t.xyzCam[2][c] * v)
	}
	x, y, z = t.cubeRoot[clip(int(x))], t.cubeRoot[clip(int(y))], t.cubeRoot[clip(int(z))]
	return [3]int16{
		int16(int(64 * (float32(116*y) - 16))),
		int16(int(64 * 500 * (x - y))),
		int16(int(64 * 200 * (y - z))),
	}
}

// tileSize is the width and the height of the parts in which AHD and the X-Trans method work.
const tileSize = 512

// ahdTile is the memory for one part of the picture. The first index is the direction: 0 for
// horizontal and 1 for vertical.
type ahdTile struct {
	rgb  [2][tileSize][tileSize][3]uint16
	lab  [2][tileSize][tileSize][3]int16
	same [tileSize][tileSize][2]uint8 // The number of similar neighbors.
}

// ahdInterpolate calculates the missing colors in the horizontal and in the vertical direction.
// For each pixel it uses the direction in which more neighbors have a similar color.
func (lr *libRaw) ahdInterpolate() {
	lab := lr.newLabConverter()
	lr.borderInterpolate(5)
	const step = tileSize - 6
	each(max(lr.sizes.height-7+step-1, 0)/step, func(i int) {
		tile := new(ahdTile)
		top := 2 + i*step
		for left := 2; left < lr.sizes.width-5; left += step {
			lr.ahdGreen(tile, top, left)
			for d := range 2 {
				lr.ahdRedBlue(&tile.rgb[d], &tile.lab[d], lab, top, left)
			}
			tile.compare(min(tileSize-2, lr.sizes.height-4-top), min(tileSize-2, lr.sizes.width-4-left))
			lr.ahdCombine(tile, top, left)
		}
	})
}

// ahdGreen calculates green for the red and the blue pixels, in both directions.
//
// Parameters:
//   - tile: the memory for the result.
//   - top, left: the position of the part.
func (lr *libRaw) ahdGreen(tile *ahdTile, top, left int) {
	width := lr.sizes.width
	for row := top; row < min(top+tileSize, lr.sizes.height-2); row++ {
		col := left + lr.fc(row, left)&1
		c := lr.fc(row, col)
		for ; col < min(left+tileSize, width-2); col += 2 {
			at := row*width + col
			for d, step := range [2]int{1, width} {
				before, after := lr.image[at-step][1], lr.image[at+step][1]
				v := ((int(before)+int(lr.image[at][c])+int(after))*2 -
					int(lr.image[at-2*step][c]) - int(lr.image[at+2*step][c])) >> 2
				tile.rgb[d][row-top][col-left][1] = uint16(ulim(v, int(before), int(after)))
			}
		}
	}
}

// ahdRedBlue calculates red and blue for one direction, and the CIELab colors.
//
// Parameters:
//   - rgb: the part of the picture. It has the calculated green.
//   - out: the memory for the CIELab colors.
//   - lab: the color converter.
//   - top, left: the position of the part.
func (lr *libRaw) ahdRedBlue(rgb *[tileSize][tileSize][3]uint16, out *[tileSize][tileSize][3]int16, lab *labConverter, top, left int) {
	width := lr.sizes.width
	for row := top + 1; row < min(top+tileSize-1, lr.sizes.height-3); row++ {
		y := row - top
		above, line, below := &rgb[y-1], &rgb[y], &rgb[y+1]
		for col := left + 1; col < min(left+tileSize-1, width-3); col++ {
			x := col - left
			at := row*width + col
			pix := &line[x]
			c := 2 - lr.fc(row, col)
			if c == 1 {
				c = lr.fc(row+1, col)
				green := int(lr.image[at][1])
				t := 2 - c
				pix[t] = uint16(clip(green + (int(lr.image[at-1][t])+int(lr.image[at+1][t])-int(line[x-1][1])-int(line[x+1][1]))>>1))
				pix[c] = uint16(clip(green + (int(lr.image[at-width][c])+int(lr.image[at+width][c])-int(above[x][1])-int(below[x][1]))>>1))
			} else {
				pix[c] = uint16(clip(int(pix[1]) + (int(lr.image[at-width-1][c])+int(lr.image[at-width+1][c])+
					int(lr.image[at+width-1][c])+int(lr.image[at+width+1][c])-
					int(above[x-1][1])-int(above[x+1][1])-int(below[x-1][1])-int(below[x+1][1])+1)>>2))
			}
			c = lr.fc(row, col)
			pix[c] = lr.image[at][c]
			out[y][x] = lab.convert(pix)
		}
	}
}

// compare counts the neighbors of each pixel that have a similar color.
//
// Parameters:
//   - rows, cols: the end of the area to compare.
func (t *ahdTile) compare(rows, cols int) {
	clear(t.same[:])
	for y := 2; y < rows; y++ {
		for x := 2; x < cols; x++ {
			// The neighbors are left, right, above and below.
			var light [2][4]int
			var color [2][4]uint32 // The squares can overflow, as in LibRaw.
			for d := range 2 {
				lab := &t.lab[d]
				p := &lab[y][x]
				for i, n := range [4]*[3]int16{&lab[y][x-1], &lab[y][x+1], &lab[y-1][x], &lab[y+1][x]} {
					light[d][i] = abs(int(p[0]) - int(n[0]))
					color[d][i] = uint32(square(int(p[1])-int(n[1])) + square(int(p[2])-int(n[2])))
				}
			}
			lightLimit := min(max(light[0][0], light[0][1]), max(light[1][2], light[1][3]))
			colorLimit := min(max(color[0][0], color[0][1]), max(color[1][2], color[1][3]))
			for d := range 2 {
				for i := range 4 {
					if light[d][i] <= lightLimit && color[d][i] <= colorLimit {
						t.same[y][x][d]++
					}
				}
			}
		}
	}
}

// ahdCombine writes the pixels of the better direction to the picture.
//
// Parameters:
//   - tile: the pixels of both directions.
//   - top, left: the position of the part.
func (lr *libRaw) ahdCombine(tile *ahdTile, top, left int) {
	for y := 3; y < min(tileSize-3, lr.sizes.height-5-top); y++ {
		for x := 3; x < min(tileSize-3, lr.sizes.width-5-left); x++ {
			var sum [2]int
			for i := y - 1; i <= y+1; i++ {
				for j := x - 1; j <= x+1; j++ {
					sum[0] += int(tile.same[i][j][0])
					sum[1] += int(tile.same[i][j][1])
				}
			}
			pix := &lr.image[(top+y)*lr.sizes.width+left+x]
			if sum[0] != sum[1] {
				copy(pix[:3], tile.rgb[b2i(sum[1] > sum[0])][y][x][:])
				continue
			}
			for c := range 3 {
				pix[c] = uint16((int(tile.rgb[0][y][x][c]) + int(tile.rgb[1][y][x][c])) >> 1)
			}
		}
	}
}

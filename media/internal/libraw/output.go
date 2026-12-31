// Copyright 2019-2025 LibRaw LLC (info@libraw.org)
// Copyright (dcraw.c) 1997-2018 by Dave Coffin
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from aspect_ratio.cpp, mem_image.cpp and postprocessing_aux.cpp in LibRaw 0.22.3.

package libraw

import (
	"math"
	"sync"
)

// Picture is a decoded picture.
type Picture struct {
	Width, Height int
	// Colors is the number of samples in each pixel.
	Colors int
	// Samples are the pixels, row after row, with 16 bits for each sample.
	Samples []uint16
	// Damage is the first position with wrong data in the file, or 0.
	Damage int64
}

// histogramShift is the number of low bits of a sample that a histogram ignores.
const histogramShift = 3

// histogram counts the samples of each color.
type histogram [4][0x10000 >> histogramShift]int

// fujiRotate turns the picture of a Fuji sensor with diagonal rows by 45 degrees.
func (lr *libRaw) fujiRotate() {
	if lr.out.fujiWidth == 0 {
		return
	}
	corner := float64(lr.out.fujiWidth - 1)
	step := math.Sqrt(0.5)
	from, stride, rows := lr.image, lr.sizes.width, lr.sizes.height
	width := int(uint16(corner / step))
	height := int(uint16((float64(rows) - corner) / step))
	lr.checkMemory(int64(width) * int64(height) * 8)
	to := make([][4]uint16, height*width)
	each(height, func(row int) {
		for col := range width {
			y := float32(corner + float64(float64(row-col)*step))
			x := float32(float64(row+col) * step)
			top, left := int(y), int(x)
			if top < 0 || top > rows-2 || left > stride-2 {
				continue
			}
			dy, dx := y-float32(top), x-float32(left)
			at := top*stride + left
			for c := range min(lr.id.colors, 4) {
				upper := float32(float32(from[at][c])*(1-dx)) + float32(float32(from[at+1][c])*dx)
				lower := float32(float32(from[at+stride][c])*(1-dx)) + float32(float32(from[at+stride+1][c])*dx)
				to[row*width+col][c] = uint16(int(float32(upper*(1-dy)) + float32(lower*dy)))
			}
		}
	})
	lr.image, lr.sizes.width, lr.sizes.height = to, width, height
	lr.out.fujiWidth = 0
}

// stretch repeats rows or columns of a picture with pixels that are not square.
func (lr *libRaw) stretch() {
	aspect, from, width, height := lr.sizes.pixelAspect, lr.image, lr.sizes.width, lr.sizes.height
	if aspect == 1 {
		return
	}
	if aspect < 1 {
		lr.sizes.height = int(uint16(float64(height)/aspect + 0.5))
		lr.image = make([][4]uint16, lr.sizes.height*width)
		at := 0.0
		for row := range lr.sizes.height {
			copy(lr.image[row*width:], from[int(at)*width:][:width])
			at += aspect
		}
		return
	}
	lr.sizes.width = int(uint16(float64(float64(width)*aspect) + 0.5))
	lr.image = make([][4]uint16, lr.sizes.width*height)
	at := 0.0
	for col := range lr.sizes.width {
		for row := range height {
			lr.image[row*lr.sizes.width+col] = from[row*width+int(at)]
		}
		at += 1 / aspect
	}
}

// outputMatrices are the matrices from sRGB to the output color spaces.
var outputMatrices = [...]*[3][3]float64{
	&rgbRgb, &adobeRgb, &wideRgb, &prophotoRgb, &xyzRgb, &acesRgb, &dcip3d65Rgb, &rec2020Rgb,
}

// convertToRgb changes the colors of the camera to the output color space, and counts the samples.
func (lr *libRaw) convertToRgb() {
	space := lr.options.OutputColor
	if lr.id.colors == 1 || space < 1 || space > len(outputMatrices) {
		lr.out.rawColor = true
	}
	convert := !lr.out.rawColor
	matrix := lr.color.rgbCam
	if convert {
		out := outputMatrices[space-1]
		for i := range matrix {
			for j := range min(lr.id.colors, 4) {
				matrix[i][j] = 0
				for k := range 3 {
					matrix[i][j] += float32(out[i][k] * float64(lr.color.rgbCam[k][j]))
				}
			}
		}
		if lr.id.colors == 3 {
			for i := range matrix {
				matrix[i][3] = 0
			}
		}
	}
	colors := min(lr.id.colors, 4)
	if convert && colors < 3 {
		colors = 0 // LibRaw does not change or count a picture with two colors.
	}
	lr.countRows(colors, func(line [][4]uint16) {
		if !convert || colors == 0 {
			return
		}
		for i := range line {
			p := &line[i]
			c0, c1, c2, c3 := float32(p[0]), float32(p[1]), float32(p[2]), float32(p[3])
			for c := range matrix {
				m := &matrix[c]
				p[c] = uint16(clip(int(float32(m[0]*c0) + float32(m[1]*c1) + float32(m[2]*c2) + float32(m[3]*c3))))
			}
		}
	})
	if lr.id.colors == 4 && space != 0 {
		lr.id.colors = 3
	}
}

// countRows calls a function for the rows of the picture, in parallel, and then makes the histogram.
//
// Parameters:
//   - colors: the number of colors to count.
//   - change: the function that changes the pixels of some rows.
func (lr *libRaw) countRows(colors int, change func(line [][4]uint16)) {
	const rows = 128
	width, height := lr.sizes.width, lr.sizes.height
	var lock sync.Mutex
	lr.histogram = histogram{}
	each((height+rows-1)/rows, func(part int) {
		var count histogram
		pixels := lr.image[part*rows*width : min((part+1)*rows, height)*width]
		change(pixels)
		for i := range pixels {
			for c := range colors {
				count[c][pixels[i][c]>>histogramShift]++
			}
		}
		lock.Lock()
		defer lock.Unlock()
		for c := range colors {
			for i, n := range count[c] {
				lr.histogram[c][i] += n
			}
		}
	})
}

// whiteLevel gives the sample that becomes white. One percent of the pixels can be brighter.
func (lr *libRaw) whiteLevel() int {
	limit := int(float32(lr.sizes.width*lr.sizes.height) * 0.01)
	white := 0
	for c := range min(lr.id.colors, 4) {
		level, total := len(lr.histogram[c])-1, 0
		for ; level > 32; level-- {
			total += lr.histogram[c][level]
			if total > limit {
				break
			}
		}
		white = max(white, level)
	}
	return white << histogramShift
}

// picture applies the tone curve of the output, and gives the picture.
func (lr *libRaw) picture() *Picture {
	white := 0x10000
	if !lr.options.NoAutoBright {
		white = lr.whiteLevel()
	}
	lr.gammaCurve(0.45, 4.5, encodeGamma, white)
	width, colors := lr.sizes.width, lr.id.colors
	p := &Picture{Width: width, Height: lr.sizes.height, Colors: colors}
	p.Samples = make([]uint16, width*p.Height*colors)
	each(p.Height, func(row int) {
		to := p.Samples[row*width*colors:]
		for i := range width {
			for c, v := range lr.image[row*width+i][:colors] {
				to[i*colors+c] = lr.color.curve[v]
			}
		}
	})
	return p
}

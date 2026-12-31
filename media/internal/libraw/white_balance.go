// Copyright 2019-2025 LibRaw LLC (info@libraw.org)
// Copyright (dcraw.c) 1997-2018 by Dave Coffin
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from postprocessing_utils_dcrdefs.cpp and preprocessing_ph.cpp in LibRaw 0.22.3.

package libraw

import "slices"

// autoWhiteBalance calculates the factor of each color from the average color of the picture.
func (lr *libRaw) autoWhiteBalance() {
	const blockSize = 8
	width, height, colors := lr.sizes.width, lr.sizes.height, lr.colorPattern()
	limit := int(int32(lr.color.maximum)) - 25
	var sum, count [4]float64
	// addBlock adds the samples of a square. It ignores a square that has a sample near white.
	addBlock := func(top, left int) {
		var blockSum, blockCount [4]int
		for row := top; row < min(top+blockSize, height); row++ {
			for col := left; col < min(left+blockSize, width); col++ {
				first, last := 0, 3
				if lr.id.filters != 0 {
					first = int(colors[row%patternSize][col%patternSize])
					last = first
				}
				for c := first; c <= last; c++ {
					v := int(lr.image[row*width+col][c])
					if v > limit {
						return
					}
					blockSum[c] += max(v-int(int32(lr.color.cblack[c])), 0)
					blockCount[c]++
				}
			}
		}
		for c := range 4 {
			sum[c] += float64(blockSum[c])
			count[c] += float64(blockCount[c])
		}
	}
	for row := 0; row < height; row += blockSize {
		for col := 0; col < width; col += blockSize {
			addBlock(row, col)
		}
	}
	for c := range 4 {
		if sum[c] != 0 {
			lr.color.preMul[c] = float32(count[c] / sum[c])
		}
	}
}

// cameraWhiteBalance uses the factors that the camera stored, or a white area of the sensor.
func (lr *libRaw) cameraWhiteBalance() {
	var sum, count [4]int
	for row := range 8 {
		for col := range 8 {
			c := lr.fc(row, col)
			sum[c] += max(int(int32(uint32(lr.color.white[row][col])-lr.color.cblack[c])), 0)
			count[c]++
		}
	}
	switch {
	case lr.color.whiteBalanced:
		lr.color.preMul = [4]float32{1, 1, 1, 1}
	case !slices.Contains(sum[:], 0):
		for c := range 4 {
			lr.color.preMul[c] = float32(count[c]) / float32(sum[c])
		}
	case lr.color.camMul[2] > 0.00001:
		lr.color.preMul = lr.color.camMul
	}
}

// scaleColors applies the white balance, and scales the samples to 16 bits.
func (lr *libRaw) scaleColors() {
	color, options := &lr.color, &lr.options
	stored := color.camMul[0] > 0.00001
	if options.AutoWhiteBalance || options.CameraWhiteBalance && !stored {
		lr.autoWhiteBalance()
	}
	if options.CameraWhiteBalance && stored {
		lr.cameraWhiteBalance()
	}
	if color.whiteBalanced && !options.CameraWhiteBalance && !options.AutoWhiteBalance &&
		stored && color.camMul[1] > 0.00001 && color.camMul[2] > 0.00001 {
		for c := range 3 {
			color.preMul[c] /= color.camMul[c]
		}
	}
	if color.preMul[1] == 0 {
		color.preMul[1] = 1
	}
	if color.preMul[3] == 0 {
		color.preMul[3] = pick(lr.id.colors < 4, color.preMul[1], 1)
	}
	color.maximum -= color.black
	scale := [4]float32{1, 1, 1, 1}
	if smallest := slices.Min(color.preMul[:]); smallest > 0.00001 && color.maximum > 0 {
		for c := range scale {
			color.preMul[c] /= smallest
			scale[c] = color.preMul[c] * 65535 / float32(color.maximum)
		}
	}
	if lr.id.filters > 1000 && lr.smallPattern() {
		lr.addSmallPattern([4]int{lr.fc(0, 0), lr.fc(0, 1), lr.fc(1, 0), lr.fc(1, 1)})
	}
	lr.scaleSamples(&scale)
}

// scaleSamples subtracts the black levels that remain, and multiplies the samples.
//
// Parameters:
//   - scale: the factor of each color.
func (lr *libRaw) scaleSamples(scale *[4]float32) {
	width := lr.sizes.width
	each(lr.sizes.height, func(row int) {
		pattern, line := lr.blackAt(row), lr.image[row*width:][:width]
		for col := range line {
			for c, sample := range line[col] {
				if sample == 0 {
					continue
				}
				v := int(sample) - int(int32(lr.color.cblack[c]))
				if pattern != nil {
					v -= int(int32(pattern[col%len(pattern)]))
				}
				line[col][c] = uint16(clip(int(float32(v) * scale[c])))
			}
		}
	})
}

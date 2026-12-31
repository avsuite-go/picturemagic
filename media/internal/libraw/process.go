// Copyright 2019-2025 LibRaw LLC (info@libraw.org)
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from dcraw_process.cpp, raw2image.cpp and subtract_black.cpp in LibRaw 0.22.3.

package libraw

import (
	"slices"
	"sync/atomic"
)

// Options are the settings for the decoding of a picture.
type Options struct {
	// MaxMemory is the largest permitted size of the raw samples, in megabytes.
	MaxMemory int
	// CameraWhiteBalance selects the white balance that the camera stored.
	CameraWhiteBalance bool
	// AutoWhiteBalance calculates the white balance from the full picture.
	AutoWhiteBalance bool
	// NoAutoBright keeps the brightness. Without it, a small part of the pixels becomes white.
	NoAutoBright bool
	// OutputColor is the color space: 0 for the colors of the camera, 1 for sRGB, 2 for Adobe RGB,
	// 3 for Wide Gamut, 4 for ProPhoto, 5 for XYZ, 6 for ACES, 7 for DCI-P3 and 8 for Rec. 2020.
	OutputColor int
	// Quality is the method to calculate the missing colors, or -1 for the usual one.
	Quality int
	// NoInterpolation keeps only the sample of the color filter in each pixel.
	NoInterpolation bool
}

// DefaultOptions gives the usual settings.
func DefaultOptions() Options {
	return Options{MaxMemory: 2048, OutputColor: 1, Quality: -1}
}

// checkMemory stops the decoder if some data is larger than the permitted size.
//
// Parameters:
//   - size: the size of the data in bytes.
func (lr *libRaw) checkMemory(size int64) {
	if size > int64(lr.options.MaxMemory)<<20 {
		panic(errTooBig)
	}
}

// mosaic tells if each pixel has only one sample.
func (lr *libRaw) mosaic() bool { return lr.id.filters != 0 || lr.id.colors == 1 }

// process makes the final picture from the raw samples.
func (lr *libRaw) process() {
	switch lr.loadRaw {
	case loadPhaseOne, loadPhaseOneC, loadPhaseOneS:
		lr.phaseOneSubtractBlack()
		lr.phaseOneCorrect()
	}
	early := lr.mosaic() && !lr.out.zeroIsBad
	lr.makeImage(early)
	if lr.out.zeroIsBad {
		lr.removeZeroes()
	}
	if !early || lr.color.dataMaximum == 0 {
		lr.adjustBl()
		lr.subtractBlack()
	}
	if !lr.loadRaw.has(fixedMaximum) {
		lr.adjustMaximum()
	}
	lr.scaleColors()
	lr.joinGreen()
	if lr.id.filters != 0 && !lr.options.NoInterpolation {
		quality := lr.options.Quality
		if quality < 0 {
			quality = pick(lr.out.fujiWidth == 0, demosaicAHD, demosaicPPG)
		}
		lr.demosaic(quality)
	}
	if lr.out.mixGreen {
		lr.mixGreen()
	}
	lr.fujiRotate()
	lr.convertToRgb()
	lr.stretch()
}

// maxOfRows calls a function for each row, in parallel, and gives the largest result.
//
// Parameters:
//   - rows: the number of rows.
//   - f: the function. The calls must not write to the same memory.
func maxOfRows(rows int, f func(row int) int) int {
	var largest atomic.Int64
	each(rows, func(row int) {
		v := int64(f(row))
		for old := largest.Load(); v > old && !largest.CompareAndSwap(old, v); old = largest.Load() {
		}
	})
	return int(largest.Load())
}

// makeImage copies the visible part of the raw samples to the picture.
//
// Parameters:
//   - subtract: true to subtract the black levels.
func (lr *libRaw) makeImage(subtract bool) {
	var black [4]uint16
	if subtract {
		lr.adjustBl()
		for c := range black {
			black[c] = uint16(lr.color.cblack[c])
		}
	}
	s := &lr.sizes
	lr.image = make([][4]uint16, s.height*s.width)
	largest := 0
	switch {
	case lr.mosaic() && lr.rawData.rawImage != nil:
		if lr.out.fujiWidth != 0 {
			largest = lr.copyRotated(&black)
		} else {
			largest = lr.copyMosaic(&black)
		}
	case lr.rawData.color4Image != nil:
		copyColors(lr, lr.rawData.color4Image, int(s.rawPitch/8))
	case lr.rawData.color3Image != nil:
		copyColors(lr, lr.rawData.color3Image, int(s.rawPitch/6))
	default:
		panic(errData)
	}
	if lr.loadRaw == loadCanon600 && s.width < s.rawWidth {
		lr.canon600Correct()
	}
	if subtract {
		lr.color.dataMaximum = uint32(largest)
		lr.color.maximum -= lr.color.black
		lr.color.black = 0
		clear(lr.color.cblack[:4])
	}
}

// copyColors copies the visible part of a picture that has all colors.
//
// Parameters:
//   - lr: the picture.
//   - from: the raw samples.
//   - stride: the number of pixels in one row of the raw samples.
func copyColors[T [3]uint16 | [4]uint16](lr *libRaw, from []T, stride int) {
	s := &lr.sizes
	width := min(s.width, s.rawWidth-s.leftMargin)
	for row := range min(s.height, s.rawHeight-s.topMargin) {
		line := from[(row+s.topMargin)*stride+s.leftMargin:]
		for col := range width {
			p := &lr.image[row*s.width+col]
			for c := range len(line[col]) {
				p[c] = line[col][c]
			}
		}
	}
}

// copyMosaic copies the visible part of a picture with one sample in each pixel, and subtracts
// the black levels. It gives the largest sample.
//
// Parameters:
//   - black: the black level of each color.
func (lr *libRaw) copyMosaic(black *[4]uint16) int {
	s, colors := &lr.sizes, lr.colorPattern()
	width := min(s.width, s.rawWidth-s.leftMargin)
	return maxOfRows(min(s.height, s.rawHeight-s.topMargin), func(row int) int {
		from := lr.rawData.rawImage[(row+s.topMargin)*int(s.rawPitch/2)+s.leftMargin:]
		line, pattern, largest := lr.image[row*s.width:], &colors[row%patternSize], uint16(0)
		for col := range width {
			c := pattern[col%patternSize]
			v := from[col]
			v -= min(v, black[c])
			line[col][c] = v
			largest = max(largest, v)
		}
		return int(largest)
	})
}

// rotated gives the position of a sample of a Fuji sensor with diagonal rows.
//
// Parameters:
//   - row, col: the position in the raw picture.
func (lr *libRaw) rotated(row, col int) (r, c int) {
	if lr.unpacker.fujiLayout != 0 {
		return int(lr.out.fujiWidth) - 1 - col + row>>1, col + (row+1)>>1
	}
	return int(lr.out.fujiWidth) - 1 + row - col>>1, row + (col+1)>>1
}

// copyRotated is copyMosaic for a Fuji sensor with diagonal rows.
//
// Parameters:
//   - black: the black level of each color.
func (lr *libRaw) copyRotated(black *[4]uint16) int {
	s := &lr.sizes
	width := min(int(lr.out.fujiWidth)<<b2i(lr.unpacker.fujiLayout == 0), s.rawWidth-s.leftMargin)
	return maxOfRows(s.rawHeight-s.topMargin*2, func(row int) int {
		from, largest := lr.rawData.rawImage[(row+s.topMargin)*int(s.rawPitch/2)+s.leftMargin:], uint16(0)
		for col := range width {
			if r, c := lr.rotated(row, col); r >= 0 && r < s.height && c < s.width {
				color := lr.fc(r, c)
				v := from[col]
				v -= min(v, black[color])
				lr.image[r*s.width+c][color] = v
				largest = max(largest, v)
			}
		}
		return int(largest)
	})
}

// removeZeroes replaces each sample that is zero with the average of the samples around it.
func (lr *libRaw) removeZeroes() {
	width, height := lr.sizes.width, lr.sizes.height
	for row := range height {
		for col := range width {
			color := lr.fc(row, col)
			sample := &lr.image[row*width+col][color]
			if *sample != 0 {
				continue
			}
			sum, count := 0, 0
			for r := max(row-2, 0); r <= min(row+2, height-1); r++ {
				for c := max(col-2, 0); c <= min(col+2, width-1); c++ {
					if v := lr.image[r*width+c][color]; v != 0 && lr.fc(r, c) == color {
						sum += int(v)
						count++
					}
				}
			}
			if count != 0 {
				*sample = uint16(sum / count)
			}
		}
	}
}

// adjustMaximum uses the largest sample as the white level, if it is near to it.
func (lr *libRaw) adjustMaximum() {
	if v := lr.color.dataMaximum & 0xffff; v < lr.color.maximum && float32(v) > float32(lr.color.maximum)*0.75 {
		lr.color.maximum = v
	}
}

// joinGreen gives all green samples of a mosaic with three colors the same number.
func (lr *libRaw) joinGreen() {
	if lr.id.filters <= 1000 || lr.id.colors != 3 {
		return
	}
	width := lr.sizes.width
	for row := lr.fc(1, 0) >> 1; row < lr.sizes.height; row += 2 {
		for col := lr.fc(row, 1) & 1; col < width; col += 2 {
			lr.image[row*width+col][1] = lr.image[row*width+col][3]
		}
	}
	lr.id.filters &^= lr.id.filters & 0x55555555 << 1
	lr.out.mixGreen = false
}

// mixGreen calculates the green color from the two green samples of each pixel.
func (lr *libRaw) mixGreen() {
	lr.id.colors = 3
	each(lr.sizes.height, func(row int) {
		line := lr.image[row*lr.sizes.width:][:lr.sizes.width]
		for i := range line {
			line[i][1] = uint16((uint32(line[i][1]) + uint32(line[i][3])) >> 1)
		}
	})
}

// The next functions work with the black levels. The first four values of cblack are the levels
// of the colors. The next two values are the number of rows and columns of a pattern, and the
// levels of the pattern follow them.
// takeSmallest subtracts the smallest value from all values, and gives it.
//
// Parameters:
//   - levels: the values.
func takeSmallest(levels []uint32) uint32 {
	smallest := uint32(slices.MinFunc(levels, func(a, b uint32) int { return int(int32(a)) - int(int32(b)) }))
	for i := range levels {
		levels[i] -= smallest
	}
	return smallest
}

// addSmallPattern adds a black pattern with a maximum of two rows and two columns to the levels
// of the colors, and deletes the pattern.
//
// Parameters:
//   - colors: the color for each of the four pixels.
func (lr *libRaw) addSmallPattern(colors [4]int) {
	black := &lr.color.cblack
	for i, c := range colors {
		black[c] += black[6+uint32(i/2)%black[4]*black[5]+uint32(i%2)%black[5]]
	}
	black[4], black[5] = 0, 0
}

// smallPattern tells if the black pattern has one or two rows, and one or two columns.
func (lr *libRaw) smallPattern() bool {
	rows, columns := lr.color.cblack[4], lr.color.cblack[5]
	return rows > 0 && rows <= 2 && columns > 0 && columns <= 2
}

// adjustBl puts all black levels that do not change with the position in the levels of the colors.
func (lr *libRaw) adjustBl() {
	black := &lr.color.cblack
	if lr.id.filters > 1000 && lr.smallPattern() {
		colors := [4]int{lr.fc(0, 0), lr.fc(0, 1), lr.fc(1, 0), lr.fc(1, 1)}
		greens, last := 0, 0
		for i, c := range colors {
			if c == 1 {
				greens, last = greens+1, i
			}
		}
		if greens > 1 {
			colors[last] = 3
		}
		lr.addSmallPattern(colors)
	} else if lr.id.filters <= 1000 && black[4] == 1 && black[5] == 1 {
		for c := range 4 {
			black[c] += black[6]
		}
		black[4], black[5] = 0, 0
	}
	lr.color.black += takeSmallest(black[:4])
	if size := black[4] * black[5]; size != 0 {
		pattern := black[6:][:size]
		lr.color.black += takeSmallest(pattern)
		if slices.Max(pattern) == 0 {
			black[4], black[5] = 0, 0
		}
	}
	for c := range 4 {
		black[c] += lr.color.black
	}
}

// blackAt gives the black pattern for one row, or nil without a pattern.
//
// Parameters:
//   - row: the row.
func (lr *libRaw) blackAt(row int) []uint32 {
	rows, columns := int(lr.color.cblack[4]), int(lr.color.cblack[5])
	if rows == 0 || columns == 0 {
		return nil
	}
	return lr.color.cblack[6+row%rows*columns:][:columns]
}

// subtractBlack subtracts the black levels from the picture, and finds the largest sample.
func (lr *libRaw) subtractBlack() {
	width, black := lr.sizes.width, &lr.color.cblack
	phaseOne := lr.loadRaw == loadPhaseOne || lr.loadRaw == loadPhaseOneC || lr.loadRaw == loadPhaseOneS
	subtract := !phaseOne && (black[0]|black[1]|black[2]|black[3] != 0 || black[4] != 0 && black[5] != 0)
	largest := maxOfRows(lr.sizes.height, func(row int) int {
		pattern, largest := lr.blackAt(row), 0
		for col := range width {
			p := &lr.image[row*width+col]
			for c, sample := range p {
				v := int(sample)
				if subtract {
					v -= int(int32(black[c]))
					if pattern != nil {
						v -= int(int32(pattern[col%len(pattern)]))
					}
					p[c] = uint16(clip(v))
				}
				largest = max(largest, v)
			}
		}
		return largest
	})
	lr.color.dataMaximum = uint32(largest & 0xffff)
	if subtract {
		lr.color.maximum -= lr.color.black
		lr.color.black = 0
		clear(black[:])
	}
}

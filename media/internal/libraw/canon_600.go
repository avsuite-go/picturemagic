// Copyright 2019-2025 LibRaw LLC (info@libraw.org)
// Copyright (dcraw.c) 1997-2018 by Dave Coffin
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from canon_600.cpp in LibRaw 0.22.3.

package libraw

// canon600FixedWbMul has the color temperatures and the multipliers for them.
var canon600FixedWbMul = [4][5]int16{{667, 358, 397, 565, 452}, {731, 390, 367, 499, 517}, {1119, 396, 348, 448, 537}, {1399, 485, 431, 508, 688}}

// canon600CoeffTable has the color matrices for different types of light. The last one is for the flash.
var canon600CoeffTable = [6][12]int16{
	{-190, 702, -1878, 2390, 1861, -1349, 905, -393, -432, 944, 2617, -2105},
	{-1203, 1715, -1136, 1648, 1388, -876, 267, 245, -1641, 2153, 3921, -3409},
	{-615, 1127, -1563, 2075, 1437, -925, 509, 3, -756, 1268, 2519, -2007},
	{-190, 702, -1886, 2398, 2153, -1641, 763, -251, -452, 964, 3040, -2528},
	{-190, 702, -1878, 2390, 1861, -1349, 905, -393, -432, 944, 2617, -2105},
	{-807, 1319, -1785, 2297, 1388, -876, 769, -257, -230, 742, 2067, -1555},
}

// canon600CorrectMul makes the brightness of all rows and columns the same.
var canon600CorrectMul = [4][2]int{{1141, 1145}, {1128, 1109}, {1178, 1149}, {1128, 1109}}

// canon600FixedWb sets the color multipliers for a color temperature.
//
// Parameters:
//   - temp: the temperature, in the units of the table.
func (lr *libRaw) canon600FixedWb(temp int) {
	table := &canon600FixedWbMul
	low, high := len(table)-1, 0
	for low > 0 && int(table[low][0]) > temp {
		low--
	}
	for high < len(table)-1 && int(table[high][0]) < temp {
		high++
	}
	part := float32(0)
	if low != high {
		part = float32(temp-int(table[low][0])) / float32(int(table[high][0])-int(table[low][0]))
	}
	for c := range lr.color.preMul {
		lr.color.preMul[c] = 1 / (float32(part*float32(table[high][c+1])) + float32((1-part)*float32(table[low][c+1])))
	}
}

// The results of canon600Color.
const (
	canon600Gray    = iota // The color is gray.
	canon600Changed        // The color is almost gray. The function changed it to gray.
	canon600Other          // The color is not gray.
)

// canon600Color tells if a color can be gray under a usual light.
//
// Parameters:
//   - ratio: the relative differences of the two pairs of colors. The function can change them.
//   - margin: the permitted difference from gray.
func (lr *libRaw) canon600Color(ratio *[2]int, margin int) int {
	flash := lr.color.flashUsed != 0
	low, high := -104, 12
	if !flash {
		if ratio[1] < -264 || ratio[1] > 461 {
			return canon600Other
		}
		low, high = -50, 307
	}
	limited := max(low, min(ratio[1], high))
	changed := limited != ratio[1]
	ratio[1] = limited
	target := -123 + 48*limited>>10
	if flash || limited < 197 {
		target = -38 - 398*limited>>10
	}
	if target-margin <= ratio[0] && target+20 >= ratio[0] && !changed {
		return canon600Gray
	}
	miss := target - ratio[0]
	if abs(miss) >= margin*4 {
		return canon600Other
	}
	ratio[0] = target - min(max(miss, -20), margin)
	return canon600Changed
}

// canon600Block gives the samples of two groups of four colors, if the groups are almost the same.
//
// Parameters:
//   - row, col: the position of the samples.
func (lr *libRaw) canon600Block(row, col int) (block [2][4]int, ok bool) {
	for i := range 8 {
		r, c := row+i>>1, col+i&1
		color := lr.fc(r, c)
		block[i>>2][color] = int(lr.image[r*lr.sizes.width+c][color])
	}
	for c, v := range block[0] {
		if min(v, block[1][c]) < 150 || max(v, block[1][c]) > 1500 || abs(v-block[1][c]) > 50 {
			return block, false
		}
	}
	return block, true
}

// canon600AutoWb calculates the color multipliers from the gray parts of the picture.
func (lr *libRaw) canon600AutoWb() {
	margin := 0
	switch exposure := int(float64(lr.color.canonEv) + 0.5); {
	case lr.color.flashUsed != 0:
		margin = 80
	case exposure < 10:
		margin = 150
	case exposure > 12:
		margin = 20
	default:
		margin = 280 - 20*exposure
	}
	// The first index tells if the program changed one of the colors.
	var count [2]int
	var total [2][4]int
	for row := 14; row < lr.sizes.height-14; row += 4 {
		for col := 10; col < lr.sizes.width; col += 2 {
			block, ok := lr.canon600Block(row, col)
			if !ok {
				continue
			}
			result := 0
			for i := range block {
				b := &block[i]
				ratio := [2]int{(b[1] - b[0]) << 10 / b[0], (b[3] - b[2]) << 10 / b[2]}
				state := lr.canon600Color(&ratio, margin)
				if state == canon600Changed {
					b[1], b[3] = b[0]*(0x400+ratio[0])>>10, b[2]*(0x400+ratio[1])>>10
				}
				result |= state
			}
			if result >= canon600Other {
				continue
			}
			for c := range 4 {
				total[result][c] += block[0][c] + block[1][c]
			}
			count[result]++
		}
	}
	if count[0]|count[1] == 0 {
		return
	}
	for c, sum := range total[b2i(count[0]*200 < count[1])] {
		if sum != 0 {
			lr.color.preMul[c] = 1 / float32(sum)
		}
	}
}

// canon600Coeff selects the color matrix from the color multipliers.
func (lr *libRaw) canon600Coeff() {
	magenta := float64(lr.color.preMul[1] / lr.color.preMul[2])
	yellow := float64(lr.color.preMul[3] / lr.color.preMul[2])
	table := 0
	switch {
	case lr.color.flashUsed != 0:
		table = 5
	case magenta > 1 && magenta <= 1.28 && yellow < 0.8789:
		table = 1
	case magenta > 1.28 && magenta <= 2 && yellow < 0.8789:
		table = 3
	case magenta > 1.28 && magenta <= 2 && yellow <= 2:
		table = 4
	}
	lr.out.rawColor = false
	for i := range 3 {
		for c := range min(lr.id.colors, 4) {
			lr.color.rgbCam[i][c] = float32(canon600CoeffTable[table][i*4+c]) / 1024
		}
	}
}

// canon600LoadRaw reads the samples of a PowerShot 600. The file has first the even rows, then the odd rows.
func (lr *libRaw) canon600LoadRaw() {
	data := make([]byte, 1120)
	row := 0
	for range lr.sizes.height {
		if lr.source.input.read(data) < len(data) {
			lr.derror()
		}
		line := lr.rawData.rawImage[row*lr.sizes.rawWidth:]
		for at := 0; at < len(data); at, line = at+10, line[8:] {
			// The bytes 1 and 9 have the low bits of the other bytes.
			d := data[at:][:10]
			for i := range 4 {
				line[i] = uint16(d[[4]int{0, 2, 3, 4}[i]])<<2 | uint16(d[1]>>(6-2*i)&3)
				line[i+4] = uint16(d[5+i])<<2 | uint16(d[9]>>(2*i)&3)
			}
		}
		if row += 2; row > lr.sizes.height {
			row = 1
		}
	}
}

// canon600Correct makes the brightness of the rows and columns the same, and sets the colors.
func (lr *libRaw) canon600Correct() {
	width, black := lr.sizes.width, int(lr.color.black)
	for row := range lr.sizes.height {
		for col := range width {
			v := &lr.image[row*width+col][lr.fc(row, col)]
			*v = uint16(max(int(*v)-black, 0) * canon600CorrectMul[row&3][col&1] >> 9)
		}
	}
	lr.canon600FixedWb(1311)
	lr.canon600AutoWb()
	lr.canon600Coeff()
	lr.color.maximum = (0x3ff - lr.color.black) * 1109 >> 9
	lr.color.black = 0
}

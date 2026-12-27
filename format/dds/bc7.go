// Copyright 2026 The PictureMagic authors
//
// Licensed under the ImageMagick License (the "License"); you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	https://imagemagick.org/license/
//
// Unless required by applicable law or agreed to in writing, software distributed under the License is distributed on an
// "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied. See the License for the specific
// language governing permissions and limitations under the License.

// Changed: ported to Go from coders/dds.c in ImageMagick 7.1.2-39.

package dds

import "math/bits"

// modeBC7 tells how a block of the method BC7 uses its bits.
type modeBC7 struct {
	partitionBits uint8 // The bits for the number of the pattern that divides the block.
	subsets       uint8 // The number of parts of the block. Each part has two colors.
	colorBits     uint8
	alphaBits     uint8
	shared        uint8 // 1 for one more low bit for each color, or 2 if the two colors of a part have the same bit.
	rotationBits  uint8 // The bits for the component that exchanges its position with alpha.
	swapBit       uint8 // 1 if a bit exchanges the numbers for the colors and for alpha.
	numberBits    uint8 // The bits for the number of the color.
	secondBits    uint8 // The bits for the number of the alpha value. The value 0 tells that the first number is for both.
}

// modesBC7 has the modes. The position of the first bit that is not 0 selects one.
var modesBC7 = [8]modeBC7{
	{partitionBits: 4, subsets: 3, colorBits: 4, shared: 1, numberBits: 3},
	{partitionBits: 6, subsets: 2, colorBits: 6, shared: 2, numberBits: 3},
	{partitionBits: 6, subsets: 3, colorBits: 5, numberBits: 2},
	{partitionBits: 6, subsets: 2, colorBits: 7, shared: 1, numberBits: 2},
	{subsets: 1, colorBits: 5, alphaBits: 6, rotationBits: 2, swapBit: 1, numberBits: 2, secondBits: 3},
	{subsets: 1, colorBits: 7, alphaBits: 8, rotationBits: 2, numberBits: 2, secondBits: 2},
	{subsets: 1, colorBits: 7, alphaBits: 7, shared: 1, numberBits: 4},
	{partitionBits: 6, subsets: 2, colorBits: 5, alphaBits: 5, shared: 1, numberBits: 2},
}

// weightsBC7 has the weights of the second color for each number, in units of 1/64. The index is the number of bits.
var weightsBC7 = [5][]uint8{
	2: {0, 21, 43, 64},
	3: {0, 9, 18, 27, 37, 46, 55, 64},
	4: {0, 4, 9, 13, 17, 21, 26, 30, 34, 38, 43, 47, 51, 55, 60, 64},
}

// bitReader reads bits. The first bit is the lowest one of the first byte.
type bitReader struct{ low, high uint64 }

// read returns the next bits as a number.
func (r *bitReader) read(n uint8) uint8 {
	v := uint8(r.low & (1<<n - 1))
	r.low = r.low>>n | r.high<<(64-n)
	r.high >>= n
	return v
}

// decodeBC7 decodes a block of the method BC7.
func decodeBC7(pixels *[16]pixel, block []byte) {
	mode := bits.TrailingZeros8(block[0])
	if mode > 7 {
		*pixels = [16]pixel{} // The value is reserved.
		return
	}
	info, r := &modesBC7[mode], &bitReader{order.Uint64(block), order.Uint64(block[8:])}
	r.read(uint8(mode) + 1)
	partition := r.read(info.partitionBits)
	rotation, swap := r.read(info.rotationBits), r.read(info.swapBit) != 0
	colors := readColors(info, r)
	// The first pixel of each part has one bit less, because its highest bit is always 0.
	first := func(i int, n uint8) uint8 {
		if i == 0 {
			return n - 1
		}
		return n
	}
	var parts, numbers, second [16]uint8
	for i := range numbers {
		n, part := info.numberBits, uint8(0)
		anchor := uint8(0)
		if info.subsets > 1 {
			part = partitions[info.subsets-2][16*int(partition)+i] - '0'
			if part > 0 {
				anchor = anchors[info.subsets-2+part-1][partition]
			}
		}
		if int(anchor) == i {
			n--
		}
		parts[i], numbers[i] = part, r.read(n)
	}
	numberBits, secondBits := info.numberBits, info.secondBits
	if secondBits != 0 {
		for i := range second {
			second[i] = r.read(first(i, secondBits))
		}
	}
	if swap {
		numbers, second, numberBits, secondBits = second, numbers, secondBits, numberBits
	}
	for i := range pixels {
		low, high := &colors[2*parts[i]], &colors[2*parts[i]+1]
		weight := int(weightsBC7[numberBits][numbers[i]])
		alphaWeight := weight
		if secondBits != 0 {
			alphaWeight = int(weightsBC7[secondBits][second[i]])
		}
		var c [4]uint8
		for j := range c {
			w := weight
			if j == 3 {
				w = alphaWeight
			}
			c[j] = uint8(((64-w)*int(low[j]) + w*int(high[j]) + 32) >> 6)
		}
		if rotation != 0 {
			c[3], c[rotation-1] = c[rotation-1], c[3]
		}
		pixels[i] = bytePixel(c[0], c[1], c[2], c[3])
	}
}

// readColors reads the two colors of each part of a block, and makes numbers with 8 bits.
func readColors(info *modeBC7, r *bitReader) (colors [6][4]uint8) {
	list := colors[:2*info.subsets]
	widths := [4]uint8{info.colorBits, info.colorBits, info.colorBits, info.alphaBits}
	for j, n := range widths {
		if n == 0 {
			continue
		}
		for i := range list {
			list[i][j] = r.read(n)
		}
	}
	if info.shared != 0 {
		var low uint8
		for i := range list {
			if i%int(info.shared) == 0 {
				low = r.read(1)
			}
			for j := range list[i] {
				list[i][j] = list[i][j]<<1 | low
			}
		}
	}
	for i := range list {
		for j, n := range widths {
			if n == 0 {
				list[i][j] = 255
				continue
			}
			if info.shared != 0 {
				n++
			}
			v := list[i][j] << (8 - n)
			list[i][j] = v | v>>n
		}
	}
	return colors
}

// partitions has the patterns that divide a block into two or three parts. Each pattern has 16 digits, one for each pixel.
var partitions = [2]string{
	"" +
		"0011001100110011000100010001000101110111011101110001001100110111000000010001001100110111011111110001001101111111" +
		"0000000100110111000000000001001100110111111111110000000101111111000000000001011100010111111111110000000011111111" +
		"0000111111111111000000000000111100001000111011110111000100000000000000001000111001110011000100000011000100000000" +
		"0000100011001110000000001000110001110011001100010011000100010000000010001000110001100110011001100011011001101100" +
		"0001011111101000000011111111000001110001100011100011100110011100010101010101010100001111000011110101101001011010" +
		"0011001111001100001111000011110001010101101010100110100101101001010110101010010101110011110011100001001111001000" +
		"0011001001001100001110111101110001101001100101100011110011000011011001101001100100000110011000000100111001000000" +
		"0010011100100000000000100111001000000100111001000110110010010011001101101100100101100011100111000011100111000110" +
		"0110110011001001011000110011100101111110100000010001100011100111000011110011001100110011111100000010001011101110" +
		"0100010001110111",
	"" +
		"0011001102212222000100112211222100002001221122110222002200110111000000001122112200110011002200220022002211111111" +
		"0011001122112211000000001111222200001111111122220000111122222222001200120012001201120112011201120122012201220122" +
		"0011011211221222001120012200222000010011011211220111001120012200000011221122112200220022002211110111011102220222" +
		"0001000122212221000000110122012200001100221022100122012200110000001200121122222201101221122101100000011012211221" +
		"0022110211020022011001102002222200110122012200110000200022112221000000021122122202220022001200110011001200220222" +
		"0120012001200120000011112222000001201201201201200120201212010120001122001122001100111122220000110101010122222222" +
		"0000000021212121002211220022112200220011002200110220122102201221010122222222010100002121212121210101010101012222" +
		"0222011102220111000211120002111200002112211221120222011101110222000211121112000201100110011022220000000021122112" +
		"0110011022222222002200110011002200221122112200220000000000002112000200010002000102221222022212220101222222222222" +
		"0111201122012220",
}

// anchors has the pixels whose number has one bit less, for each pattern: in the second of two parts, and in the second and the third of
// three parts. In the first part, it is always the pixel 0.
var anchors = [3][64]uint8{
	{
		15, 15, 15, 15, 15, 15, 15, 15, 15, 15, 15, 15, 15, 15, 15, 15, 15, 2, 8, 2, 2, 8, 8, 15, 2, 8, 2, 2, 8, 8, 2, 2, 15,
		15, 6, 8, 2, 8, 15, 15, 2, 8, 2, 2, 2, 15, 15, 6, 6, 2, 6, 8, 15, 15, 2, 2, 15, 15, 15, 15, 15, 2, 2, 15,
	},
	{
		3, 3, 15, 15, 8, 3, 15, 15, 8, 8, 6, 6, 6, 5, 3, 3, 3, 3, 8, 15, 3, 3, 6, 10, 5, 8, 8, 6, 8, 5, 15, 15, 8, 15, 3, 5, 6,
		10, 8, 15, 15, 3, 15, 5, 15, 15, 15, 15, 3, 15, 5, 5, 5, 8, 5, 10, 5, 10, 8, 13, 15, 12, 3, 3,
	},
	{
		15, 8, 8, 3, 15, 15, 3, 8, 15, 15, 15, 15, 15, 15, 15, 8, 15, 8, 15, 3, 15, 8, 15, 8, 3, 15, 6, 10, 15, 15, 10, 8, 15,
		3, 15, 10, 10, 8, 9, 10, 6, 15, 8, 15, 3, 6, 6, 8, 15, 3, 15, 15, 15, 15, 15, 15, 15, 15, 15, 15, 3, 15, 15, 8,
	},
}

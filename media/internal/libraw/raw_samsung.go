// Copyright 2019-2025 LibRaw LLC (info@libraw.org)
// Copyright (dcraw.c) 1997-2018 by Dave Coffin
// Copyright 2019-2022 LibRaw LLC (info@libraw.org)
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from decoders_dcraw.cpp and decoders_libraw.cpp in LibRaw 0.22.3.

package libraw

// samsung2Codes has the Huffman codes: the length of the code and the length of the difference.
var samsung2Codes = [14]uint16{0x304, 0x307, 0x206, 0x205, 0x403, 0x600, 0x709, 0x80a, 0x90b, 0xa0c, 0xa0d, 0x501, 0x408, 0x402}

// samsungLoadRaw decodes the files of the first Samsung cameras.
func (lr *libRaw) samsungLoadRaw() {
	width, height := lr.sizes.rawWidth, lr.sizes.rawHeight
	if width > 32768 || height > 32768 {
		panic(errCorrupt)
	}
	raw := lr.rawData.rawImage
	limit := width * (height + 7)
	lr.unpacker.order = littleEndian
	for row := range height {
		lr.source.input.seek(lr.unpacker.stripOffset+int64(row*4), 0)
		lr.source.input.seek(lr.unpacker.dataOffset+int64(lr.get4()), 0)
		lr.resetPhaseOneBits()
		length := [4]int{4, 4, 4, 4}
		if row < 2 {
			length = [4]int{7, 7, 7, 7}
		}
		for col := 0; col < width; col += 16 {
			vertical := lr.phaseOneBits(1) != 0
			var op [4]uint32
			for c := range op {
				op[c] = lr.phaseOneBits(2)
			}
			for c := range op {
				switch op[c] {
				case 3:
					length[c] = int(lr.phaseOneBits(4))
				case 2:
					length[c]--
				case 1:
					length[c]++
				}
			}
			// The samples with an even column come first.
			for i := range 16 {
				c := i << 1 & 15
				if i > 7 {
					c++
				}
				n := length[c&1<<1|c>>3]
				to := row*width + col + c
				from := 0
				switch {
				case vertical:
					from = (row+(^c|-2))*width + col + c
				case col != 0:
					from = to - c + (c | -2)
				}
				if to >= limit || from < 0 || from >= limit {
					lr.derror()
					continue
				}
				v := 128
				if vertical || col != 0 {
					v = int(raw[from])
				}
				if n > 0 {
					v += int(int32(lr.phaseOneBits(n)) << (32 - n) >> (32 - n))
				}
				raw[to] = uint16(v)
			}
		}
	}
	for row := 0; row < height-1; row += 2 {
		line, below := raw[row*width:], raw[(row+1)*width:]
		for col := 0; col < width-1; col += 2 {
			line[col+1], below[col] = below[col], line[col+1]
		}
	}
}

// samsung2LoadRaw decodes the files of the second generation of Samsung cameras.
func (lr *libRaw) samsung2LoadRaw() { lr.loadDifferences(repeatDecoder(10, samsung2Codes[:])) }

// samsung3LoadRaw decodes the files of the third generation of Samsung cameras.
func (lr *libRaw) samsung3LoadRaw() {
	width, height := lr.sizes.rawWidth, lr.sizes.rawHeight
	if height < 436 || width < 646 {
		panic(errCorrupt)
	}
	lr.unpacker.order = littleEndian
	bits := func(n int) int { return int(lr.phaseOneBits(n)) }
	lr.resetPhaseOneBits()
	bits(20)
	depth := bits(4) + 1
	largest := 1<<depth - 1
	bits(8)
	bits(16)
	bits(16)
	bits(16)
	bits(4)
	options := bits(4)
	bits(16)
	bits(8)
	bits(2)
	first := uint16(bits(14))
	for row := range height {
		lr.source.input.seek((lr.unpacker.dataOffset-lr.source.input.tell())&15, 1)
		lr.resetPhaseOneBits()
		line := lr.rawData.rawImage[row*width:][:width]
		motion, scale := 7, 0
		var modes [3][2]int // For each color, the numbers of bits of the last two differences.
		for c := range modes {
			modes[c][0] = pick(row < 2, 7, 4)
			modes[c][1] = modes[c][0]
		}
		for col := 0; col < width-15; col += 16 {
			if options&4 == 0 && col&63 == 0 {
				if i := bits(2); i < 3 {
					scale += [3]int{0, -2, 2}[i]
				} else {
					scale = bits(12)
				}
			}
			if options&2 != 0 {
				motion = pick(bits(1) != 0, 3, 7)
			} else if bits(1) == 0 {
				motion = bits(3)
			}
			lr.samsung3Block(row, col, motion, first)
			var lengths [4]int
			if options&1 != 0 || bits(1) == 0 {
				var flags [4]int
				for i := range flags {
					flags[i] = bits(2)
				}
				for i, flag := range flags {
					mode := &modes[pick(row&1 != 0, i>>1, (i>>1+2)%3)]
					n := mode[0]
					switch flag {
					case 1:
						n++
					case 2:
						n--
					case 3:
						n = bits(4)
					}
					if n < 0 || n > depth+1 {
						panic(errCorrupt)
					}
					mode[0], mode[1] = mode[1], n
					lengths[i] = n
				}
			}
			for i := range 16 {
				n, diff := lengths[i>>2], 0
				if n > 0 {
					sign := 1 << (n - 1)
					diff = bits(n) ^ sign - sign
				}
				at := col + i&7<<1 + (i>>3 ^ row&1)
				line[at] = uint16(max(0, min(int(line[at])+diff*(scale*2+1)+scale, largest)))
			}
		}
	}
}

// samsung3Block predicts the 16 samples of a block from samples before or above it.
//
// Parameters:
//   - row: the row.
//   - col: the first column.
//   - motion: the number of the prediction; 7 selects the samples to the left.
//   - first: the prediction for the first block of a row.
func (lr *libRaw) samsung3Block(row, col, motion int, first uint16) {
	raw, width := lr.rawData.rawImage, lr.sizes.rawWidth
	at := row*width + col
	if motion == 7 {
		for i := range 16 {
			if col == 0 {
				raw[at+i] = first
			} else {
				raw[at+i] = raw[at+i-2]
			}
		}
		return
	}
	if row < 2 {
		panic(errCorrupt)
	}
	offset := [7]int{-4, -2, -2, 0, 0, 2, 4}[motion]
	for i := range 16 {
		from := at + i + offset - width
		if (row+i)&1 != 0 {
			from -= width
		} else {
			from += 1 - 2*(i&1)
		}
		if from < 0 {
			panic(errCorrupt)
		}
		raw[at+i] = raw[from]
		if motion == 2 || motion == 4 {
			raw[at+i] = uint16((int(raw[from]) + int(raw[from+2]) + 1) >> 1)
		}
	}
}

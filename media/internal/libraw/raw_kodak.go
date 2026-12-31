// Copyright 2019-2025 LibRaw LLC (info@libraw.org)
// Copyright (dcraw.c) 1997-2018 by Dave Coffin
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from kodak_decoders.cpp in LibRaw 0.22.3.

package libraw

import (
	"math"
	"slices"
)

// radcCodes has the Huffman codes of the "RADC" compression: pairs of the code length and the value.
var radcCodes = [260]int8{
	1, 1, 2, 3, 3, 4, 4, 2, 5, 7, 6, 5, 7, 6, 7, 8,
	1, 0, 2, 1, 3, 3, 4, 4, 5, 2, 6, 7, 7, 6, 8, 5,
	8, 8, 2, 1, 2, 3, 3, 0, 3, 2, 3, 4, 4, 6, 5, 5,
	6, 7, 6, 8, 2, 0, 2, 1, 2, 3, 3, 2, 4, 4, 5, 6,
	6, 7, 7, 5, 7, 8, 2, 1, 2, 4, 3, 0, 3, 2, 3, 3,
	4, 7, 5, 5, 6, 6, 6, 8, 2, 3, 3, 1, 3, 2, 3, 4,
	3, 5, 3, 6, 4, 7, 5, 0, 5, 8, 2, 3, 2, 6, 3, 0,
	3, 1, 4, 4, 4, 5, 4, 7, 5, 2, 5, 8, 2, 4, 2, 7,
	3, 3, 3, 6, 4, 1, 4, 2, 4, 5, 5, 0, 5, 8, 2, 6,
	3, 1, 3, 3, 3, 5, 3, 7, 3, 8, 4, 0, 5, 2, 5, 4,
	2, 0, 2, 1, 3, 2, 3, 3, 4, 4, 4, 5, 5, 6, 5, 7,
	4, 8, 1, 0, 2, 2, 2, -2, 1, -3, 1, 3, 2, -17, 2, -5,
	2, 5, 2, 17, 2, -7, 2, 2, 2, 9, 2, 18, 2, -18, 2, -9,
	2, -2, 2, 7, 2, -28, 2, 28, 3, -49, 3, -9, 3, 9, 4, 49,
	5, -79, 5, 79, 2, -1, 2, 13, 2, 26, 3, 39, 4, -16, 5, 55,
	6, -37, 6, 76, 2, -26, 2, -13, 2, 1, 3, -39, 4, 16, 5, -55,
	6, -76, 6, 37,
}

// radcCurve has the points of the tone curve: pairs of the input and the output.
var radcCurve = [12]uint16{0, 0, 1280, 1344, 2320, 3616, 3328, 8000, 4095, 16383, 65535, 16383}

// dc120Steps and dc120Starts give the position of the first sample in a row of a DC120 file.
var dc120Steps = [4]int{162, 192, 187, 92}
var dc120Starts = [4]int{0, 636, 424, 212}

// kodak262Trees has the Huffman tables of the "262" compression.
var kodak262Trees = [2][26]byte{
	{
		0, 1, 5, 1, 1, 2, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
		0, 1, 2, 3, 4, 5, 6, 7, 8, 9,
	}, {
		0, 3, 1, 1, 1, 1, 1, 2, 0, 0, 0, 0, 0, 0, 0, 0,
		0, 1, 2, 3, 4, 5, 6, 7, 8, 9,
	},
}

// kodakRadcLoadRaw decodes the "RADC" compression of the Kodak DC40 and DC50 and the Apple QuickTake 150.
func (lr *libRaw) kodakRadcLoadRaw() {
	width, stride := lr.sizes.width, lr.sizes.rawWidth
	if width > 768 || stride > 768 || lr.sizes.height > 512 || lr.sizes.rawHeight > 512 {
		panic(errCorrupt)
	}
	points := radcCurve[:]
	for i := 2; i < len(points); i += 2 {
		x0, y0, x1, y1 := int(points[i-2]), int(points[i-1]), int(points[i]), int(points[i+1])
		for c := x0; c <= x1; c++ {
			lr.color.curve[c] = uint16(float32(float32(c-x0)/float32(x1-x0)*float32(y1-y0)) + float32(y0) + 0.5)
		}
	}
	k := &kodakTable{lr: lr, huff: make([]uint16, 0, 19*256)}
	for i := 0; i < len(radcCodes); i += 2 {
		length, value := radcCodes[i], radcCodes[i+1]
		for range 256 >> length {
			k.huff = append(k.huff, uint16(length)<<8|uint16(byte(value)))
		}
	}
	k.huff = k.huff[:19*256]
	s := pick(lr.unpacker.kodakCbpp == 243, 2, 3)
	for c := range 256 {
		k.huff[18*256+c] = uint16((8-s)<<8 | c>>s<<s | 1<<(s-1))
	}
	lr.resetBits()
	for c := range k.buf {
		for y := range k.buf[c] {
			for x := range k.buf[c][y] {
				k.buf[c][y][x] = 2048
			}
		}
	}
	raw := lr.rawData.rawImage
	last := [3]int{16, 16, 16}
	for row := 0; row < lr.sizes.height; row += 4 {
		var scale [3]int
		for c := range scale {
			scale[c] = int(lr.getbits(6))
		}
		if scale[0] == 0 || scale[1] == 0 || scale[2] == 0 {
			panic(errCorrupt)
		}
		for c, m := range scale {
			// Change the scale of the samples of the previous rows.
			factor := (0x1000000/last[c] + 0x7ff) >> 12 * m
			shift := pick(factor > 65564, 10, 12)
			factor <<= 12 - shift
			last[c] = m
			for y := range k.buf[c] {
				for x, v := range k.buf[c][y] {
					k.buf[c][y][x] = int16(min(math.MaxInt32, int(v)*factor+1<<(shift-1)-1) >> shift)
				}
			}
			green := b2i(c == 0)
			for r := range 1 + green {
				k.rows(c, width/2, int16(m))
				for y := range 2 {
					for x := range width / 2 {
						v := uint16(max(0, int(k.buf[c][y+1][x])<<4/m))
						if c != 0 {
							raw[(row+y*2+c-1)*stride+x*2+2-c] = v
						} else {
							raw[(row+r*2+y)*stride+x*2+y] = v
						}
					}
				}
				copy(k.buf[c][0][green:], k.buf[c][2][:])
			}
		}
		for y := row; y < row+4; y++ {
			line := raw[y*stride:][:width]
			for x := 1 - y&1; x < width; x += 2 {
				left, right := pick(x != 0, x-1, x+1), pick(x+1 < width, x+1, x-1)
				line[x] = uint16(max(0, (int(line[x])-2048)*2+(int(line[left])+int(line[right]))/2))
			}
		}
	}
	for i, v := range raw[:lr.sizes.height*width] {
		raw[i] = lr.color.curve[v]
	}
	lr.color.maximum = 0x3fff
}

// kodakJpegLoadRaw decodes files that have the raw data as a JPEG picture with half of the rows.
func (lr *libRaw) kodakJpegLoadRaw() {
	if lr.unpacker.dataSize < 1 {
		panic(errData)
	}
	lr.checkMemory(lr.unpacker.dataSize)
	data := slices.Clone(lr.source.input.next(int(lr.unpacker.dataSize)))
	swapBytes(data)
	width := lr.sizes.width
	p := decodeJPEG(data, width*lr.sizes.height)
	if p.width != width || p.height*2 != lr.sizes.height || p.colors != 3 {
		panic(errData)
	}
	for row := range p.height {
		line, below := lr.rawData.rawImage[row*2*lr.sizes.rawWidth:], lr.rawData.rawImage[(row*2+1)*lr.sizes.rawWidth:]
		pixel := p.pix[row*width*3:][:width*3]
		for col := 0; col+1 < width; col += 2 {
			a, b := pixel[col*3:][:3], pixel[col*3+3:][:3]
			line[col], line[col+1] = uint16(a[1])<<1, uint16(a[0])+uint16(b[0])
			below[col], below[col+1] = uint16(a[2])+uint16(b[2]), uint16(b[1])<<1
		}
	}
	lr.color.maximum = 0xff << 1
}

// kodakDc120LoadRaw reads the files of the Kodak DC120. The start of the rows depends on the row number.
func (lr *libRaw) kodakDc120LoadRaw() {
	var pixel [848]byte
	for row := range lr.sizes.height {
		if lr.source.input.read(pixel[:]) < len(pixel) {
			lr.derror()
		}
		shift := row*dc120Steps[row&3] + dc120Starts[row&3]
		for col := range lr.sizes.width {
			lr.rawData.rawImage[row*lr.sizes.rawWidth+col] = uint16(pixel[(col+shift)%len(pixel)])
		}
	}
	lr.color.maximum = 0xff
}

// setYcc sets a pixel from brightness and color differences.
//
// Parameters:
//   - pixel: the pixel.
//   - y: the brightness.
//   - cb, cr: the color differences.
//   - limit: the largest index of the tone curve.
func (lr *libRaw) setYcc(pixel *[4]uint16, y, cb, cr, limit int) {
	green := y - (cb+cr+2)>>2
	for c, v := range [3]int{green + cr, green, green + cb} {
		pixel[c] = lr.color.curve[max(0, min(v, limit))]
	}
}

// kodakC330LoadRaw reads files that have one pair of color differences for two pixels.
func (lr *libRaw) kodakC330LoadRaw() {
	if lr.image == nil {
		panic(errCorrupt)
	}
	pixel := make([]byte, lr.sizes.rawWidth*2+4)
	for row := range lr.sizes.height {
		if lr.source.input.read(pixel[:lr.sizes.rawWidth*2]) < 2 {
			lr.derror()
		}
		if lr.unpacker.loadFlags != 0 && row&31 == 31 {
			lr.source.input.seek(int64(lr.sizes.rawWidth*32), 1)
		}
		for col := range lr.sizes.width {
			b := pixel[col*2&-4:][:4]
			lr.setYcc(&lr.image[row*lr.sizes.width+col], int(pixel[col*2]), int(b[1])-128, int(b[3])-128, 255)
		}
	}
	lr.color.maximum = uint32(lr.color.curve[0xff])
}

// kodakC603LoadRaw reads files that have one pair of color differences for four pixels.
func (lr *libRaw) kodakC603LoadRaw() {
	if lr.image == nil {
		panic(errCorrupt)
	}
	width := lr.sizes.width
	pixel := make([]byte, max(lr.sizes.rawWidth, width+1)*3)
	for row := range lr.sizes.height {
		if row&1 == 0 && lr.source.input.read(pixel[:lr.sizes.rawWidth*3]) < 3 {
			lr.derror()
		}
		for col := range width {
			b := pixel[width+col&-2:][:2]
			lr.setYcc(&lr.image[row*width+col], int(pixel[width*2*(row&1)+col]), int(b[0])-128, int(b[1])-128, 255)
		}
	}
	lr.color.maximum = uint32(lr.color.curve[0xff])
}

// kodak262LoadRaw decodes files that consist of strips with 32 rows.
func (lr *libRaw) kodak262LoadRaw() {
	huff := [2][]uint16{makeDecoder(kodak262Trees[0][:]), makeDecoder(kodak262Trees[1][:])}
	width := lr.sizes.rawWidth
	lr.unpacker.order = bigEndian
	strips := make([]int64, (lr.sizes.rawHeight+63)>>5)
	for i := range strips {
		strips[i] = int64(int32(lr.get4()))
	}
	pixel := make([]byte, width*32)
	at := 0
	for row := range lr.sizes.rawHeight {
		if row&31 == 0 {
			lr.source.input.seek(strips[row>>5], 0)
			lr.resetBits()
			at = 0
		}
		for col := range width {
			// The neighbors with the same color are on the diagonals for one half of the samples.
			chess := (row + col) & 1
			a, b := at-width-1, at-width+1
			if chess != 0 {
				a, b = at-2, at-2*width
			}
			if col <= chess {
				a = -1
			}
			if a < 0 {
				a = b
			}
			if b < 0 {
				b = a
			}
			if a < 0 && col > 1 {
				a, b = at-2, at-2
			}
			v := lr.ljpegDiff(huff[chess])
			if a >= 0 {
				v += (int(pixel[a]) + int(pixel[b])) >> 1
			}
			if v>>8 != 0 {
				lr.derror()
			}
			pixel[at] = byte(v)
			lr.rawData.rawImage[row*width+col] = lr.color.curve[byte(v)]
			at++
		}
	}
}

// kodak65000Decode decodes a block of samples, and tells if the samples are complete values and not differences.
//
// Parameters:
//   - out: the place for the samples.
//   - size: the number of samples.
func (lr *libRaw) kodak65000Decode(out []int16, size int) bool {
	in := lr.source.input
	save := in.tell()
	size = (size + 3) &^ 3
	var lengths [772]byte
	for i := 0; i < size; i += 2 {
		c := in.getChar()
		lengths[i], lengths[i+1] = byte(c&15), byte(c>>4&15)
		if lengths[i] <= 12 && lengths[i+1] <= 12 {
			continue
		}
		// The block has 12-bit samples; eight of them are in six 16-bit words.
		in.seek(save, 0)
		for i := 0; i < size; i += 8 {
			var raw [6]uint16
			lr.readShorts(raw[:])
			out[i] = int16(raw[0]>>12<<8 | raw[2]>>12<<4 | raw[4]>>12)
			out[i+1] = int16(raw[1]>>12<<8 | raw[3]>>12<<4 | raw[5]>>12)
			for j, v := range raw {
				out[i+2+j] = int16(v & 0xfff)
			}
		}
		return true
	}
	buffer, bits := int64(0), 0
	if size&7 == 4 {
		buffer = int64(in.getChar() << 8)
		buffer += int64(in.getChar())
		bits = 16
	}
	for i := range size {
		length := int(lengths[i])
		if bits < length {
			for j := 0; j < 32; j += 8 {
				buffer += int64(in.getChar()) << (bits + (j ^ 8))
			}
			bits += 32
		}
		out[i] = int16(signExtend(int(buffer&(1<<length-1)), length))
		buffer >>= length
		bits -= length
	}
	return false
}

// kodak65000LoadRaw decodes compressed Kodak files with one color for each pixel.
func (lr *libRaw) kodak65000LoadRaw() {
	var buf [264]int16
	for row := range lr.sizes.height {
		line := lr.rawData.rawImage[row*lr.sizes.rawWidth:][:lr.sizes.width]
		for col := 0; col < len(line); col += 256 {
			var pred [2]int
			part := line[col:min(col+256, len(line))]
			samples := lr.kodak65000Decode(buf[:], len(part))
			for i := range part {
				v := int(buf[i])
				if !samples {
					pred[i&1] += v
					v = pred[i&1]
				}
				if v < 0 || v >= 0xffff {
					lr.derror()
					continue
				}
				part[i] = lr.color.curve[v]
				if part[i]>>12 != 0 {
					lr.derror()
				}
			}
		}
	}
}

// kodakYcbcrLoadRaw decodes compressed Kodak files with brightness, and color differences for each four pixels.
func (lr *libRaw) kodakYcbcrLoadRaw() {
	if lr.image == nil {
		panic(errCorrupt)
	}
	bits := lr.unpacker.loadFlags
	if bits <= 9 || bits >= 17 {
		bits = 10
	}
	var buf [392]int16
	width := lr.sizes.width
	for row := 0; row < lr.sizes.height; row += 2 {
		for col := 0; col < width; col += 128 {
			length := min(128, width-col)
			lr.kodak65000Decode(buf[:], length*3)
			var light [2]int
			cb, cr := 0, 0
			for i, b := 0, buf[:]; i < length; i, b = i+2, b[6:] {
				cb += int(b[4])
				cr += int(b[5])
				for j := range 4 {
					y := &light[j>>1]
					*y += int(b[j])
					if *y>>bits != 0 {
						lr.derror()
					}
					if at := (row+j>>1)*width + col + i + j&1; at < width*lr.sizes.height {
						lr.setYcc(&lr.image[at], *y, cb, cr, 4095)
					}
				}
			}
		}
	}
}

// kodakRgbLoadRaw decodes compressed Kodak files with three colors for each pixel.
func (lr *libRaw) kodakRgbLoadRaw() {
	if lr.image == nil {
		panic(errCorrupt)
	}
	var buf [776]int16
	at := 0
	for range lr.sizes.height {
		for col := 0; col < lr.sizes.width; col += 256 {
			length := min(256, lr.sizes.width-col)
			samples := lr.kodak65000Decode(buf[:], length*3)
			var rgb [3]int
			for i := range length {
				for c := range rgb {
					v := int(buf[i*3+c])
					if !samples {
						rgb[c] += v
						v = rgb[c]
					}
					lr.image[at][c] = uint16(v)
					if lr.unpacker.loadFlags != 12 && uint16(v)>>12 != 0 {
						lr.derror()
					}
				}
				at++
			}
		}
	}
}

// kodakThumbLoadRaw reads a small picture that is not compressed.
func (lr *libRaw) kodakThumbLoadRaw() {
	if lr.image == nil {
		panic(errCorrupt)
	}
	lr.id.colors = int(lr.unpacker.thumbMisc >> 5)
	for at := range lr.sizes.height * lr.sizes.width {
		lr.readShorts(lr.image[at][:lr.id.colors])
	}
	lr.color.maximum = 1<<(lr.unpacker.thumbMisc&31) - 1
}

// kodakTable is the state of the decoder for the RADC compression of Kodak.
type kodakTable struct {
	lr   *libRaw
	huff []uint16
	buf  [3][3][386]int16 // For each color, the last row and the two rows of the current pass.
}

// next reads a code.
//
// Parameters:
//   - table: the number of the Huffman table.
func (k *kodakTable) next(table int) int {
	return int(int8(k.lr.gethuffN(8, k.huff[table*256:][:256])))
}

// block calculates the four samples of a block.
//
// Parameters:
//   - c: the color.
//   - col: the first column.
//   - table: the Huffman table of the differences, or 0 for no differences.
func (k *kodakTable) block(c, col, table int) {
	b := &k.buf[c]
	for y := 1; y < 3; y++ {
		for x := col + 1; x >= col; x-- {
			v := 0
			if c != 0 {
				v = (int(b[y-1][x]) + int(b[y][x+1])) / 2
			} else {
				v = (int(b[y-1][x+1]) + 2*int(b[y-1][x]) + int(b[y][x+1])) / 4
			}
			if table != 0 {
				v += k.next(table) * 16
			}
			b[y][x] = int16(v)
		}
	}
}

// rows decodes two rows of one color.
//
// Parameters:
//   - c: the color.
//   - width: the number of samples in a row.
//   - scale: the factor of the color.
func (k *kodakTable) rows(c, width int, scale int16) {
	b := &k.buf[c]
	b[1][width], b[2][width] = scale<<7, scale<<7
	for tree, col := 1, width; col > 0; {
		if tree = k.next(tree); tree != 0 {
			col -= 2
			if col < 0 {
				continue
			}
			if tree != 8 {
				k.block(c, col, tree+10)
				continue
			}
			for y := 1; y < 3; y++ {
				for x := col + 1; x >= col; x-- {
					b[y][x] = int16(k.next(18)&0xff) * scale
				}
			}
			continue
		}
		for repeat := 9; repeat == 9; {
			repeat = 1
			if col > 2 {
				repeat = k.next(9) + 1
			}
			for rep := 0; rep < 8 && rep < repeat && col > 0; rep++ {
				if col -= 2; col >= 0 {
					k.block(c, col, 0)
				}
				if rep&1 == 0 {
					continue
				}
				step := int16(k.next(10) << 4)
				for y := 1; y < 3; y++ {
					for x := max(col, 0); x <= col+1; x++ {
						b[y][x] += step
					}
				}
			}
		}
	}
}

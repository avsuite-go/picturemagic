// Copyright 2019-2025 LibRaw LLC (info@libraw.org)
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from fp_dng.cpp in LibRaw 0.22.3.

package libraw

import (
	"bytes"
	"compress/zlib"
	"io"
	"math"
)

// smallFloat changes a floating point number with few bits to one with 32 bits. A NaN gives zero.
//
// Parameters:
//   - v: the bits of the number.
//   - expBits: the number of bits of the exponent.
//   - mantBits: the number of bits of the mantissa.
func smallFloat(v uint32, expBits, mantBits int) float32 {
	sign := v >> (expBits + mantBits) << 31
	last := 1<<expBits - 1
	exponent, mantissa := int(v>>mantBits)&last, int(v)&(1<<mantBits-1)
	switch exponent {
	case 0:
		if mantissa == 0 {
			return math.Float32frombits(sign)
		}
		exponent = 1
		for mantissa>>mantBits == 0 {
			mantissa <<= 1
			exponent--
		}
		mantissa &= 1<<mantBits - 1
	case last:
		if mantissa != 0 {
			return 0
		}
		exponent, mantissa = last-1, 1<<mantBits-1 // The largest number replaces the infinite value.
	}
	exponent += 128 - 1<<(expBits-1)
	return math.Float32frombits(sign | uint32(exponent)<<23 | uint32(mantissa)<<(23-mantBits))
}

// floatFromBits gives the value of a number with 16, 24 or 32 bits.
//
// Parameters:
//   - v: the bits of the number.
//   - size: the number of bytes.
func floatFromBits(v uint32, size int) float32 {
	switch size {
	case 2:
		return smallFloat(v, 5, 10)
	case 3:
		return smallFloat(v, 7, 16)
	}
	return math.Float32frombits(v)
}

// decodeFPDelta reverses the floating point predictor of the TIFF format for one row.
//
// The row has the first bytes of all numbers, then their second bytes. Each byte is a difference.
//
// Parameters:
//   - input: the row; the function changes it.
//   - output: the place for the numbers.
//   - step: the distance of two numbers in the predictor.
//   - size: the number of bytes of a number.
func decodeFPDelta(input []byte, output []float32, step, size int) {
	for i := step; i < len(input); i++ {
		input[i] += input[i-step]
	}
	for i := range output {
		var v uint32
		for plane := range size {
			v = v<<8 | uint32(input[plane*len(output)+i])
		}
		output[i] = floatFromBits(v, size)
	}
}

// tileStripeData has the positions of the tiles or strips of raw data.
type tileStripeData struct {
	width, height int
	columns       int // The number of tiles in a row.
	offsets       []int64
	sizes         []int64
}

// newTileStripeData reads the positions of the tiles or strips.
//
// Parameters:
//   - ifd: the directory of the picture.
func (lr *libRaw) newTileStripeData(ifd *tiffIfd) *tileStripeData {
	rawWidth, rawHeight := lr.sizes.rawWidth, lr.sizes.rawHeight
	t := &tileStripeData{width: int(lr.unpacker.tileWidth), height: int(lr.unpacker.tileLength), columns: 1}
	tiled := t.width <= rawWidth && t.height <= rawHeight
	striped := !tiled && ifd.rowsPerStrip > 0 && ifd.rowsPerStrip < rawHeight && len(ifd.stripByteCounts) > 0
	if !tiled {
		t.width, t.height = rawWidth, rawHeight
		if striped {
			t.height = ifd.rowsPerStrip
		}
	}
	if t.width < 1 || t.height < 1 {
		panic(errData)
	}
	t.columns = (rawWidth + t.width - 1) / t.width
	count := t.columns * ((rawHeight + t.height - 1) / t.height)
	if count < 1 || count > 1000000 {
		panic(errData)
	}
	t.offsets, t.sizes = make([]int64, count), make([]int64, count)
	t.offsets[0] = ifd.offset
	if tiled {
		for i := range t.offsets {
			t.offsets[i] = int64(lr.get4())
		}
	} else if striped {
		copy(t.offsets, ifd.stripOffsets)
	}
	if count == 1 {
		t.sizes[0] = ifd.bytes
	} else if tiled {
		lr.source.input.seek(ifd.bytes, 0) // With many tiles, this is the position of a table.
		for i := range t.sizes {
			t.sizes[i] = int64(lr.get4())
		}
	} else {
		copy(t.sizes, ifd.stripByteCounts)
	}
	return t
}

// floatTiles calls a function for each row of a tile, and changes the result to integer samples.
//
// Parameters:
//   - minBytes: the smallest permitted number of bytes of a sample.
//   - open: gets the position and size of a tile, and gives the function that decodes the next row.
func (lr *libRaw) floatTiles(minBytes int, open func(t *tileStripeData, ifd *tiffIfd, size, tile int) func(row []float32)) {
	ifd := lr.findIfd(lr.unpacker.dataOffset)
	if ifd == nil {
		panic(errData)
	}
	samples, size := ifd.samples, (ifd.bps+7)>>3
	if samples != 1 && samples != 3 && samples != 4 || lr.id.filters != 0 && samples > 1 {
		panic(errData)
	}
	if int(lr.unpacker.tiffSamples) != samples || size < minBytes || size > 4 || ifd.sampleFormat != 3 {
		panic(errData)
	}
	t := lr.newTileStripeData(ifd)
	if max(t.width, lr.sizes.rawWidth)*4*samples > 1<<22 {
		panic(errTooBig)
	}
	lr.checkMemory(int64(len(t.offsets)) * int64(t.width) * int64(t.height) * int64(samples) * 4)
	pixels := make([]float32, lr.sizes.rawWidth*lr.sizes.rawHeight*samples)
	line := make([]float32, t.width*samples)
	var hi float32
	for i := range t.offsets {
		x, y := i%t.columns*t.width, i/t.columns*t.height
		next := open(t, ifd, size, i)
		for row := y; row < min(y+t.height, lr.sizes.rawHeight); row++ {
			next(line)
			for _, v := range line {
				if v > hi {
					hi = v
				}
			}
			copy(pixels[(row*lr.sizes.rawWidth+x)*samples:][:min(t.width, lr.sizes.rawWidth-x)*samples], line)
		}
	}
	lr.color.fmaximum = hi
	lr.convertFloatToInt(pixels, samples)
}

// deflateDngLoadRaw decodes DNG files with compressed floating point samples.
func (lr *libRaw) deflateDngLoadRaw() {
	lr.floatTiles(2, func(t *tileStripeData, ifd *tiffIfd, size, tile int) func(row []float32) {
		factor := 1
		switch ifd.predictor {
		case 34894:
			factor = 2
		case 34895:
			factor = 4
		}
		lr.source.input.seek(t.offsets[tile], 0)
		packed := lr.source.input.next(int(t.sizes[tile]))
		if int64(len(packed)) < t.sizes[tile] {
			lr.derror()
		}
		stride := t.width * ifd.samples * size
		data := inflate(packed, stride*t.height)
		return func(row []float32) {
			decodeFPDelta(data[:stride], row, ifd.samples*factor, size)
			data = data[stride:]
		}
	})
}

// inflate decodes data with the compression of zlib. The result can end with zero bytes.
//
// Parameters:
//   - packed: the compressed data.
//   - size: the size of the result.
func inflate(packed []byte, size int) []byte {
	r, err := zlib.NewReader(bytes.NewReader(packed))
	if err != nil {
		panic(errData)
	}
	data := make([]byte, size+1)
	for n := 0; n <= size; {
		k, err := r.Read(data[n:])
		n += k
		if err == io.EOF {
			break
		}
		if err != nil || n > size {
			panic(errData)
		}
	}
	return data[:size]
}

// uncompressedFpDngLoadRaw reads DNG files with floating point samples that are not compressed.
func (lr *libRaw) uncompressedFpDngLoadRaw() {
	order := byteOrder(lr.unpacker.order)
	lr.floatTiles(2, func(t *tileStripeData, ifd *tiffIfd, size, tile int) func(row []float32) {
		lr.source.input.seek(t.offsets[tile], 0)
		buf := make([]byte, t.width*ifd.samples*size)
		return func(row []float32) {
			if lr.source.input.read(buf) < len(buf) {
				lr.derror()
			}
			for i := range row {
				b := buf[i*size:][:size]
				switch size {
				case 2:
					row[i] = floatFromBits(uint32(order.Uint16(b)), size)
				case 3:
					if lr.unpacker.order == littleEndian {
						b[0], b[2] = b[2], b[0]
					}
					row[i] = floatFromBits(uint32(b[0])<<16|uint32(b[1])<<8|uint32(b[2]), size)
				default:
					row[i] = floatFromBits(order.Uint32(b), size)
				}
			}
		}
	})
}

// convertFloatToInt changes floating point samples to integer samples.
//
// If the largest value is less than 4096 or more than 32767, the samples and the black levels get a factor.
//
// Parameters:
//   - data: the samples.
//   - samples: the number of samples for each pixel.
func (lr *libRaw) convertFloatToInt(data []float32, samples int) {
	const low, high, target = 4096, 32767, 16383
	largest := max(float32(max(lr.color.maximum, 1)), lr.color.fmaximum, 1)
	factor := float32(1)
	if largest < low || largest > high {
		factor = target / largest
		lr.color.maximum = target
		lr.color.black = uint32(float32(lr.color.black) * factor)
		for i := range lr.color.cblack {
			if i != 4 && i != 5 {
				lr.color.cblack[i] = uint32(float32(lr.color.cblack[i]) * factor)
			}
		}
	}
	pixels := lr.sizes.rawWidth * lr.sizes.rawHeight
	switch samples {
	case 1:
		lr.rawData.rawImage = make([]uint16, pixels)
	case 3:
		lr.rawData.color3Image = make([][3]uint16, pixels)
	case 4:
		lr.rawData.color4Image = make([][4]uint16, pixels)
	}
	lr.sizes.rawPitch = uint32(lr.sizes.rawWidth * 2 * samples)
	for i, v := range data {
		n := uint16(int(max(v, 0) * factor))
		switch samples {
		case 1:
			lr.rawData.rawImage[i] = n
		case 3:
			lr.rawData.color3Image[i/3][i%3] = n
		case 4:
			lr.rawData.color4Image[i/4][i%4] = n
		}
	}
}

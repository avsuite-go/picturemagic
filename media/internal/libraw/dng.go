// Copyright 2019-2025 LibRaw LLC (info@libraw.org)
// Copyright (dcraw.c) 1997-2018 by Dave Coffin
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from dng.cpp in LibRaw 0.22.3.

package libraw

import "math"

// losslessDngLoadRaw decodes DNG files that have JPEG tiles without loss, or with 12-bit samples.
func (lr *libRaw) losslessDngLoadRaw() {
	out := lr.newDngPixels()
	tileWidth := int(lr.unpacker.tileWidth)
	lr.eachTile(func(trow, tcol int) bool {
		var jh jhead
		if !lr.ljpegStart(&jh, false) {
			return false
		}
		switch jh.algo {
		case 0xc1:
			if out.samples > 1 {
				panic(errCorrupt)
			}
			jh.vpred[0] = 16384
			lr.resetBits()
			for jrow := 0; jrow+7 < jh.high; jrow += 8 {
				for jcol := 0; jcol+7 < jh.wide; jcol += 8 {
					lr.ljpegIdct(&jh)
					row, col := trow+jcol/tileWidth+jrow*2, tcol+jcol%tileWidth
					from := jh.idct[:]
					for i := range 8 {
						for j := range 8 {
							from = out.put(row+i*2, col+j, from)
						}
					}
				}
			}
		case 0xc3:
			wide := jh.wide
			if lr.id.filters != 0 || lr.id.colors == 1 {
				wide *= jh.clrs
			}
			if lr.id.filters != 0 && out.samples == 2 { // The Super CCD sensors of Fujifilm.
				wide /= 2
			}
			if out.samples == 1 && jh.clrs > 1 && jh.clrs*wide == lr.sizes.rawWidth {
				wide *= jh.clrs
			}
			row, col := 0, 0
			for jrow := range jh.high {
				from := lr.ljpegRow(jrow, &jh)
				for range wide {
					if len(from) < out.samples {
						panic(errCorrupt)
					}
					from = out.put(trow+row, tcol+col, from)
					if col++; col >= tileWidth || col >= lr.sizes.rawWidth {
						col = 0
						row++
					}
				}
			}
		}
		return true
	})
}

// readPacked reads samples with any number of bits.
//
// Parameters:
//   - pixel: the place for the samples.
func (lr *libRaw) readPacked(pixel []uint16) {
	if lr.unpacker.tiffBps == 16 {
		lr.readShorts(pixel)
		return
	}
	lr.resetBits()
	for i := range pixel {
		pixel[i] = uint16(lr.getbits(int(lr.unpacker.tiffBps)))
	}
}

// packedDngLoadRaw reads DNG files that are not compressed.
func (lr *libRaw) packedDngLoadRaw() {
	out := lr.newDngPixels()
	if lr.unpacker.tileLength >= math.MaxInt32 {
		pixel := make([]uint16, lr.sizes.rawWidth*out.samples)
		for row := range lr.sizes.rawHeight {
			lr.readPacked(pixel)
			from := pixel
			for col := range lr.sizes.rawWidth {
				from = out.put(row, col, from)
			}
		}
		return
	}
	width := int(lr.unpacker.tileWidth)
	if width*(1+lr.sizes.rawWidth/width) > lr.sizes.rawWidth*2 {
		panic(errTooBig)
	}
	pixel := make([]uint16, width*out.samples)
	lr.eachTile(func(trow, tcol int) bool {
		for row := trow; row < min(trow+int(lr.unpacker.tileLength), lr.sizes.rawHeight); row++ {
			lr.readPacked(pixel)
			from := pixel
			for col := range width {
				from = out.put(row, tcol+col, from)
			}
		}
		return true
	})
}

// dngPolynomials gives the tone curves for the data of a DNG file that has JPEG tiles with loss.
//
// The curves come from the polynomials in the tag OpcodeList2. The default is the curve of sRGB.
func (lr *libRaw) dngPolynomials() (curves [4][256]uint16) {
	lr.gammaCurve(1/2.4, 12.92, decodeGamma, 255)
	for c := range curves {
		copy(curves[c][:], lr.color.curve[:])
	}
	if lr.unpacker.metaOffset == 0 {
		return curves
	}
	defer func(order int16) { lr.unpacker.order = order }(lr.unpacker.order)
	in := lr.source.input
	in.seek(lr.unpacker.metaOffset, 0)
	lr.unpacker.order = bigEndian
	for tags := lr.get4(); tags > 0 && in.eof() == 0; tags-- {
		opcode := lr.get4()
		in.seek(8, 1)
		if opcode != 8 {
			in.seek(int64(lr.get4()), 1)
			continue
		}
		in.seek(20, 1)
		plane := lr.get4()
		if plane > 3 {
			break
		}
		in.seek(12, 1)
		degree := lr.get4()
		if degree > 8 {
			break
		}
		coeff := make([]float64, degree+1)
		for i := range coeff {
			coeff[i] = lr.getreal(exiftagTypeDouble)
		}
		for i := range 256 {
			sum := 0.0
			for j, k := range coeff {
				sum += float64(k * math.Pow(float64(i)/255, float64(j)))
			}
			curves[plane][i] = uint16(int(sum * 0xffff))
		}
	}
	return curves
}

// lossyDngLoadRaw decodes DNG files that have JPEG tiles with loss and three colors for each pixel.
func (lr *libRaw) lossyDngLoadRaw() {
	if lr.image == nil {
		panic(errCorrupt)
	}
	start := lr.unpacker.dataOffset
	curves := lr.dngPolynomials()
	in := lr.source.input
	in.seek(start, 0)
	limit := lr.sizes.rawWidth * lr.sizes.rawHeight * 4
	lr.eachTile(func(trow, tcol int) bool {
		p := decodeJPEG(in.data[min(in.tell(), in.size()):], limit)
		if p.colors != lr.id.colors {
			panic(errData)
		}
		for row := range min(p.height, lr.sizes.height-trow) {
			from := p.pix[row*p.width*p.colors:]
			for col := range min(p.width, lr.sizes.width-tcol) {
				to := &lr.image[(trow+row)*lr.sizes.width+tcol+col]
				for c, v := range from[col*p.colors:][:p.colors] {
					to[c] = curves[c][v]
				}
			}
		}
		return true
	})
	lr.color.maximum = 0xffff
}

// eachTile calls a function for each tile of the raw data, with the file position at the data of the tile.
//
// Parameters:
//   - f: the function; it gets the position of the tile in the picture, and gives false to stop.
func (lr *libRaw) eachTile(f func(row, col int) bool) {
	in := lr.source.input
	if lr.unpacker.tileWidth == 0 || lr.unpacker.tileLength == 0 {
		panic(errCorrupt)
	}
	for row, col := 0, 0; row < lr.sizes.rawHeight; {
		save := in.tell()
		if lr.unpacker.tileLength < math.MaxInt32 {
			in.seek(int64(lr.get4()), 0)
		}
		if !f(row, col) {
			return
		}
		in.seek(save+4, 0)
		if col += int(lr.unpacker.tileWidth); col >= lr.sizes.rawWidth {
			col = 0
			row += int(lr.unpacker.tileLength)
		}
	}
}

// dngPixels writes the pixels of a DNG file.
type dngPixels struct {
	lr      *libRaw
	samples int
}

// newDngPixels prepares the output of the pixels of a DNG file.
func (lr *libRaw) newDngPixels() *dngPixels {
	return &dngPixels{lr: lr, samples: int(lr.unpacker.tiffSamples)}
}

// put writes one pixel, and gives the samples that follow it. Pixels that are not in the picture have no effect.
//
// Parameters:
//   - row: the row of the pixel.
//   - col: the column of the pixel.
//   - from: the samples.
func (p *dngPixels) put(row, col int, from []uint16) []uint16 {
	lr := p.lr
	if row < lr.sizes.rawHeight && col < lr.sizes.rawWidth {
		at := row*lr.sizes.rawWidth + col
		if lr.rawData.rawImage != nil {
			lr.rawData.rawImage[at] = lr.color.curve[from[0]]
		} else {
			to := &lr.image[at]
			for c := range min(p.samples, 4) {
				to[c] = lr.color.curve[from[c]]
			}
		}
	}
	return from[p.samples:]
}

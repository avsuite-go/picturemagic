// Copyright 2019-2025 LibRaw LLC (info@libraw.org)
// Copyright (dcraw.c) 1997-2018 by Dave Coffin
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from smal.cpp in LibRaw 0.22.3.

package libraw

import "slices"

// smalHistogram is the adaptive model of one part of a difference.
type smalHistogram struct {
	mask   int // the number of values, minus one
	next   int
	count  int
	limit  int
	levels [9]int
}

// update changes the model after a value.
//
// Parameters:
//   - bin: the value.
func (h *smalHistogram) update(bin int) {
	old, next := h.next, h.next
	if h.count++; h.count > h.limit {
		next = (next + 1) & h.mask
		h.limit = (h.levels[next] - h.levels[next+1]) >> 2 & 0xff
		h.count = 1
	}
	if h.levels[old]-h.levels[old+1] > 1 {
		if bin < old {
			for i := bin; i < old; i++ {
				h.levels[i+1]--
			}
		} else if next <= bin {
			for i := old; i < bin; i++ {
				h.levels[i+1]++
			}
		}
	}
	h.next = next
}

// smalSegment is a part of the data of a SMaL file.
type smalSegment struct{ pixel, offset int }

// smalDecodeSegment decodes one segment with an arithmetic decoder.
//
// Parameters:
//   - from: the segment.
//   - to: the next segment.
//   - holes: a bit for each row with missing samples, in groups of eight rows.
func (lr *libRaw) smalDecodeSegment(from, to smalSegment, holes int) {
	levels := [9]int{63, 55, 47, 39, 31, 23, 15, 7}
	hist := [3]smalHistogram{{mask: 7, next: 7, levels: levels}, {mask: 7, next: 7, levels: levels},
		{mask: 3, next: 3, levels: [9]int{63, 47, 31, 15}}}
	in, width, pixels := lr.source.input, lr.sizes.rawWidth, lr.sizes.rawWidth*lr.sizes.rawHeight
	in.seek(int64(from.offset+1), 0)
	lr.resetBits()
	high, carry, nbits := 0xff, 0, 8
	var data, low uint16
	var pred [2]byte
	for pixel := from.pixel; pixel < min(to.pixel, pixels); pixel++ {
		var symbols [3]int
		for s := range hist {
			data = data<<nbits | uint16(lr.getbits(nbits))
			if carry < 0 {
				nbits += carry + 1
				carry = pick(nbits < 1, nbits-1, 0)
			}
			for nbits--; nbits >= 0 && data>>nbits&0xff != 0xff; nbits-- {
			}
			if nbits > 0 {
				top := uint16(1) << (nbits - 1)
				data = data&(top-1)<<1 | (data+data&top<<1)&(^uint16(0)<<nbits)
			}
			if nbits >= 0 {
				data += uint16(lr.getbits(1))
				carry = nbits - 8
			}
			h, scale := &hist[s], high>>4
			count := (int(data-low+1)<<2 - 1) / scale
			bin := 0
			for h.levels[bin+1] > count {
				bin++
			}
			start := h.levels[bin+1] * scale >> 2
			if bin != 0 {
				high = h.levels[bin] * scale >> 2
			}
			if high -= start; high <= 0 {
				panic(errCorrupt)
			}
			for nbits = 0; high<<nbits < 128; nbits++ {
			}
			low = (low + uint16(start)) << nbits
			high <<= nbits
			h.update(bin)
			symbols[s] = bin
		}
		diff := byte(symbols[2]<<5 | symbols[1]<<2 | symbols[0]&3)
		if symbols[0]&4 != 0 {
			if diff = -diff; diff == 0 {
				diff = 0x80
			}
		}
		if in.tell()+12 >= int64(to.offset) {
			diff = 0
		}
		pred[pixel&1] += diff
		lr.rawData.rawImage[pixel] = uint16(pred[pixel&1])
		if pixel&1 == 0 && lr.hasHole(holes, pixel/width) {
			pixel += 2
		}
	}
	lr.color.maximum = 0xff
}

// hasHole tells if a row has missing samples.
//
// Parameters:
//   - holes: a bit for each row with missing samples, in groups of eight rows.
//   - row: the row.
func (lr *libRaw) hasHole(holes, row int) bool { return holes>>((row-lr.sizes.rawHeight)&7)&1 != 0 }

// smalV6LoadRaw decodes the files of cameras with a SMaL sensor, version 6.
func (lr *libRaw) smalV6LoadRaw() {
	lr.source.input.seek(16, 0)
	lr.smalDecodeSegment(smalSegment{0, int(lr.get2())}, smalSegment{lr.sizes.rawWidth * lr.sizes.rawHeight, 0x7fffffff}, 0)
}

// median4 gives the mean value of the two middle numbers of four numbers.
//
// Parameters:
//   - p: the numbers.
func median4(p ...int) uint16 {
	return uint16((p[0] + p[1] + p[2] + p[3] - slices.Min(p) - slices.Max(p)) >> 1)
}

// fillHoles calculates the samples that the camera did not store.
//
// Parameters:
//   - holes: a bit for each row with missing samples, in groups of eight rows.
func (lr *libRaw) fillHoles(holes int) {
	width := lr.sizes.rawWidth
	for row := 2; row < lr.sizes.height-2; row++ {
		if !lr.hasHole(holes, row) {
			continue
		}
		raw := func(dy, col int) int { return int(lr.rawData.rawImage[(row+dy)*width+col]) }
		for col := 1; col < lr.sizes.width-1; col += 4 {
			lr.rawData.rawImage[row*width+col] = median4(raw(-1, col-1), raw(-1, col+1), raw(1, col-1), raw(1, col+1))
		}
		near := lr.hasHole(holes, row-2) || lr.hasHole(holes, row+2)
		for col := 2; col < lr.sizes.width-2; col += 4 {
			if near {
				lr.rawData.rawImage[row*width+col] = uint16((raw(0, col-2) + raw(0, col+2)) >> 1)
			} else {
				lr.rawData.rawImage[row*width+col] = median4(raw(0, col-2), raw(0, col+2), raw(-2, col), raw(2, col))
			}
		}
	}
}

// smalV9LoadRaw decodes the files of cameras with a SMaL sensor, version 9. The file has many segments.
func (lr *libRaw) smalV9LoadRaw() {
	in, base := lr.source.input, int(lr.unpacker.dataOffset)
	in.seek(67, 0)
	table := int64(lr.get4())
	segments := make([]smalSegment, in.getChar()&0xff+1)
	last := len(segments) - 1
	in.seek(table, 0)
	for i := range last {
		segments[i] = smalSegment{int(lr.get4()), int(lr.get4()) + base}
	}
	in.seek(78, 0)
	holes := in.getChar()
	in.seek(88, 0)
	segments[last] = smalSegment{lr.sizes.rawWidth * lr.sizes.rawHeight, int(lr.get4()) + base}
	for i := range last {
		lr.smalDecodeSegment(segments[i], segments[i+1], holes)
	}
	if holes != 0 {
		lr.fillHoles(holes)
	}
}

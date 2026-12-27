// Copyright (c) 2017-2023, The rav1e contributors. All rights reserved
// Copyright 2026 The PictureMagic authors
//
// This source code is subject to the terms of the BSD 2 Clause License. It is in the file LICENSE of this directory.

// Changed: ported to Go from api/config/mod.rs and encoder.rs in rav1e 0.8.0.

package rav1e

import (
	"errors"
	"math"
	"math/bits"
	"sync"
)

// Color tells the meaning of the samples. The numbers are those of the standard ITU-T H.273.
type Color struct {
	Primaries, Transfer, Matrix uint8
}

// Settings has the settings of the encoder.
type Settings struct {
	Quantizer             int // The quantizer from 1 to 255. A small one gives a good quality.
	Speed                 int // The speed from 8 to 10. The encoder uses the nearest one of these for other values.
	Depth                 int // The number of bits in a sample: 8, 10 or 12.
	Sampling              Sampling
	TileColumns, TileRows int    // The necessary numbers of tiles. The encoder can use other numbers.
	FullRange             bool   // The samples use all values.
	Color                 *Color // The meaning of the samples, or nil if it is not known.
}

// Picture is an image. The planes are the luma, and the two planes of the chroma.
type Picture struct {
	Width, Height int
	Planes        [3][]uint16
	Strides       [3]int // The distances between the rows of the planes.
}

// largestSide is the largest width or height.
const largestSide = 65535

// Encode codes an image. The result starts with a delimiter.
//
// Parameters:
//   - p: the image.
//   - s: the settings.
func Encode(p *Picture, s Settings) ([]byte, error) {
	if p.Width < 1 || p.Height < 1 || p.Width > largestSide || p.Height > largestSide {
		return nil, errors.New("rav1e: the size of the image is not correct")
	}
	if s.Depth != 8 && s.Depth != 10 && s.Depth != 12 {
		return nil, errors.New("rav1e: the bit depth is not correct")
	}
	s.Quantizer = max(min(s.Quantizer, 255), 1)
	f := newFrame(p, &s)
	division := newTiling(f)
	tiles := f.codeTiles(division)

	largest := 0
	for _, t := range tiles {
		largest = max(largest, len(t))
	}
	sizeBytes := (bits.Len(uint(largest)) + 7) / 8
	var data []byte
	if len(tiles) > 1 {
		data = append(data, 0) // The unit has all tiles.
	}
	for i, t := range tiles {
		if i < len(tiles)-1 {
			for b := range sizeBytes {
				data = append(data, byte((len(t)-1)>>(8*b)))
			}
		}
		data = append(data, t...)
	}
	out := appendUnit(nil, unitDelimiter)
	out = appendUnit(out, unitSequence, f.sequenceHeader())
	return appendUnit(out, unitFrame, f.frameHeader(division, sizeBytes), data), nil
}

// codeTiles codes all tiles at the same time.
//
// Parameters:
//   - d: the division into tiles.
func (f *frame) codeTiles(d *tiling) [][]byte {
	list := make([][]byte, d.columns.count*d.rows.count)
	var group sync.WaitGroup
	for i := range list {
		group.Go(func() {
			left, top := i%d.columns.count*d.columns.step, i/d.columns.count*d.rows.step
			list[i] = newTile(f, left, top, d.columns.step, d.rows.step).codeAll()
		})
	}
	group.Wait()
	return list
}

// codeAll codes all superblocks of a tile.
func (t *tile) codeAll() []byte {
	out := newCoder()
	for y := 0; y < t.rows; y += unitsWide {
		for x := 0; x < t.columns; x += unitsWide {
			t.start(x / unitsWide)
			t.before.reset()
			t.after.reset()
			b := block{x, y, shape{superBits, superBits}}
			if x+unitsWide > t.columns || y+unitsWide > t.rows {
				t.join(b, math.MaxFloat64)
			} else {
				t.divide(b, nil)
			}
			t.finish(x / unitsWide)
			for _, list := range [][]interval{t.before.list, t.after.list} {
				for _, v := range list {
					out.add(v)
				}
			}
		}
	}
	return out.finish()
}

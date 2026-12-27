// Copyright (c) 2017-2023, The rav1e contributors. All rights reserved
// Copyright 2026 The PictureMagic authors
//
// This source code is subject to the terms of the BSD 2 Clause License. It is in the file LICENSE of this directory.

// Changed: ported to Go from encoder.rs and tiling/tiler.rs in rav1e 0.8.0.

package rav1e

import "math/bits"

// Sampling is the number of the chroma samples.
type Sampling uint8

// These are the samplings.
const (
	Sampling420 Sampling = iota // Half of the width and half of the height.
	Sampling422                 // Half of the width.
	Sampling444                 // As many samples as the luma.
)

// shifts returns the numbers of bits that make a position in the luma a position in the chroma.
func (s Sampling) shifts() (x, y uint8) {
	switch s {
	case Sampling420:
		return 1, 1
	case Sampling422:
		return 1, 0
	}
	return 0, 0
}

// frame has the data that all tiles of an image use.
type frame struct {
	*Settings
	width, height int
	source, coded [3]*plane // The image, and the image that a decoder gets.
	shapes        [3]shape  // The numbers of bits that make a position in the luma a position in the plane.
	activity      *activity
	quality       *quality
	segments      *segments
	quantizers    [][3]quantizer // The indexes are the segment and the plane.
	limits        divisionLimits
	hasFilter     bool // The image uses a filter for directions.
}

// divisionLimits has the logarithms of the smallest and the largest side of a block. A block at the end of a tile can be smaller.
type divisionLimits struct {
	least, most uint8
}

// limitsOf returns the limits for a speed.
//
// Parameters:
//   - speed: the speed.
func limitsOf(speed int) divisionLimits {
	switch {
	case speed >= 10:
		return divisionLimits{5, 5}
	case speed == 9:
		return divisionLimits{4, 5}
	}
	return divisionLimits{3, 6}
}

// newFrame prepares an image.
//
// Parameters:
//   - p: the image.
//   - s: the settings.
func newFrame(p *Picture, s *Settings) *frame {
	f := &frame{Settings: s, width: p.Width, height: p.Height, limits: limitsOf(s.Speed)}
	f.hasFilter = p.Width >= 32 && p.Height >= 32
	dx, dy := s.Sampling.shifts()
	f.shapes[1], f.shapes[2] = shape{dx, dy}, shape{dx, dy}
	for i, d := range f.shapes {
		width, height := roundUp(p.Width, unitBits)>>d.w, roundUp(p.Height, unitBits)>>d.h
		f.source[i] = newPlane(width, height, superSide>>d.w, superSide>>d.h)
		f.coded[i] = newPlane(width, height, superSide>>d.w, superSide>>d.h)
		f.source[i].fill(p.Planes[i], p.Strides[i], (p.Width+1<<d.w-1)>>d.w, (p.Height+1<<d.h-1)>>d.h)
	}
	f.activity = newActivity(f.source[0], s.Depth)
	f.quality = newQuality(s.Quantizer, s.Depth, s.Sampling, (logarithm(int64(f.activity.mean))-fixedOf(weightBits))>>1)
	f.segments = newSegments(f.activity, f.quality.base, s.Depth)
	for _, change := range f.segments.changes {
		base := max(min(f.quality.base+change, 255), 0)
		var set [3]quantizer
		for i := range set {
			set[i] = newQuantizer(base+f.quality.first[i], base+f.quality.other[i], s.Depth)
		}
		f.quantizers = append(f.quantizers, set)
	}
	return f
}

// roundUp returns the next multiple of a power of two.
//
// Parameters:
//   - v: the number.
//   - count: the logarithm of the power of two.
func roundUp(v, count int) int { return (v + 1<<count - 1) >> count << count }

// logarithmUp returns the logarithm of the next power of two.
//
// Parameters:
//   - v: the number. It is not 0.
func logarithmUp(v int) int { return bits.Len(uint(v - 1)) }

// These are the limits for the tiles.
const (
	tileWidthLimit = 4096
	tileAreaLimit  = 4096 * 2304
	tileCountLimit = 64 // The largest number of columns or rows.
)

// axis has the division of an image into tiles in one direction. The unit of the sizes is one superblock.
type axis struct {
	size        int // The size of the image.
	step        int // The size of a tile. The last tile can be smaller.
	count       int // The number of tiles.
	bits        int // The logarithm of the number of tiles.
	least, most int // The smallest and the largest value for bits.
}

// newAxis divides one direction.
//
// Parameters:
//   - size: the size of the image, in superblocks.
//   - least: the logarithm of the smallest number of tiles.
//   - wanted: the logarithm of the number of tiles that the program must make, if it is possible.
//   - even: the size of a tile must be even.
func newAxis(size, least, wanted int, even bool) axis {
	a := axis{size: size, least: least, most: logarithmUp(min(size, tileCountLimit))}
	a.step = roundUp(size, max(min(wanted, a.most), least)) >> max(min(wanted, a.most), least)
	if even {
		a.step = roundUp(a.step, 1)
	}
	a.count = (size + a.step - 1) / a.step
	a.bits = logarithmUp(a.count)
	return a
}

// tiling is the division of an image into tiles.
type tiling struct {
	columns, rows axis
	least         int // The logarithm of the smallest number of tiles.
}

// newTiling divides an image into tiles.
//
// Parameters:
//   - f: the image.
func newTiling(f *frame) *tiling {
	width, height := roundUp(f.width, superBits)>>superBits, roundUp(f.height, superBits)>>superBits
	t := &tiling{}
	least := logarithmUp((width + tileWidthLimit/superSide - 1) / (tileWidthLimit / superSide))
	const areaLimit = tileAreaLimit / (superSide * superSide)
	t.least = max(least, logarithmUp((width*height+areaLimit-1)/areaLimit))
	t.columns = newAxis(width, least, logarithmUp(max(f.TileColumns, 1)), f.Sampling == Sampling422)
	t.rows = newAxis(height, max(t.least-t.columns.bits, 0), logarithmUp(max(f.TileRows, 1)), false)
	return t
}

// Copyright 2026 The PictureMagic authors
//
// This source code is subject to the terms of the BSD 2 Clause License. It is in the file LICENSE of this directory.

package rav1e

// plane has the samples of one color component. The memory has space for full superblocks.
type plane struct {
	samples       []uint16
	stride        int
	width, height int // The size without the space for the superblocks. It is a multiple of 8 luma samples.
}

// newPlane makes a plane without values.
//
// Parameters:
//   - width, height: the size.
//   - side, rows: the size of a superblock in this plane.
func newPlane(width, height, side, rows int) *plane {
	stride := (width + side - 1) / side * side
	return &plane{
		samples: make([]uint16, stride*((height+rows-1)/rows*rows)),
		stride:  stride, width: width, height: height,
	}
}

// at returns the index of a sample.
//
// Parameters:
//   - x, y: the position.
func (p *plane) at(x, y int) int { return y*p.stride + x }

// from returns the samples from a position to the end.
//
// Parameters:
//   - x, y: the position.
func (p *plane) from(x, y int) []uint16 { return p.samples[y*p.stride+x:] }

// area is the part of a plane that belongs to a tile. The positions in it start at the tile.
type area struct {
	*plane
	left, top     int // The position of the tile.
	right, bottom int // The size of the tile. It stops at the end of the plane.
}

// fill copies samples to a plane. It repeats the last column and the last row in the space after them.
//
// Parameters:
//   - from: the samples.
//   - stride: the distance between two rows of the samples.
//   - width, height: the number of samples.
func (p *plane) fill(from []uint16, stride, width, height int) {
	for y := range len(p.samples) / p.stride {
		row := p.samples[y*p.stride:][:p.stride]
		copy(row, from[min(y, height-1)*stride:][:width])
		fill(row[width:], row[width-1])
	}
}

// Copyright 2019-2025 LibRaw LLC (info@libraw.org)
// Copyright (dcraw.c) 1997-2018 by Dave Coffin
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from utils_dcraw.cpp in LibRaw 0.22.3.

package libraw

// The number for the color filters of the sensor has two bits for each of 8 rows and 2 columns. The low numbers
// select larger patterns.
const (
	leafFilters   = 1 // a pattern with 16 rows and 16 columns
	xtransFilters = 9 // the X-Trans pattern with 6 rows and 6 columns
)

// fcolFilter is the pattern with 16 rows and 16 columns of the Leaf CatchLight.
var fcolFilter = [16][16]byte{
	{2, 1, 1, 3, 2, 3, 2, 0, 3, 2, 3, 0, 1, 2, 1},
	{0, 3, 0, 2, 0, 1, 3, 1, 0, 1, 1, 2, 0, 3, 3, 2},
	{2, 3, 3, 2, 3, 1, 1, 3, 3, 1, 2, 1, 2, 0, 0, 3},
	{0, 1, 0, 1, 0, 2, 0, 2, 2, 0, 3, 0, 1, 3, 2, 1},
	{3, 1, 1, 2, 0, 1, 0, 2, 1, 3, 1, 3, 0, 1, 3},
	{2, 0, 0, 3, 3, 2, 3, 1, 2, 0, 2, 0, 3, 2, 2, 1},
	{2, 3, 3, 1, 2, 1, 2, 1, 2, 1, 1, 2, 3, 0, 0, 1},
	{1, 0, 0, 2, 3, 0, 0, 3, 0, 3, 0, 3, 2, 1, 2, 3},
	{2, 3, 3, 1, 1, 2, 1, 0, 3, 2, 3, 0, 2, 3, 1, 3},
	{1, 0, 2, 0, 3, 0, 3, 2, 0, 1, 1, 2, 0, 1, 0, 2},
	{0, 1, 1, 3, 3, 2, 2, 1, 1, 3, 3, 0, 2, 1, 3, 2},
	{2, 3, 2, 0, 0, 1, 3, 0, 2, 0, 1, 2, 3, 0, 1},
	{1, 3, 1, 2, 3, 2, 3, 2, 0, 2, 0, 1, 1, 0, 3},
	{0, 2, 0, 3, 1, 0, 0, 1, 1, 3, 3, 2, 3, 2, 2, 1},
	{2, 1, 3, 2, 3, 1, 2, 1, 0, 3, 0, 2, 0, 2, 0, 2},
	{0, 3, 1, 0, 0, 2, 0, 3, 2, 1, 3, 1, 1, 3, 1, 3},
}

// fc gives the color of a pixel, for sensors whose pattern has 8 rows and 2 columns or less.
//
// Parameters:
//   - row, col: the position of the pixel.
func (lr *libRaw) fc(row, col int) int {
	return int(lr.id.filters >> ((row<<1&14 | col&1) << 1) & 3)
}

// fcol gives the color of a pixel for all patterns.
//
// Parameters:
//   - row, col: the position of the pixel.
func (lr *libRaw) fcol(row, col int) int {
	switch lr.id.filters {
	case leafFilters:
		return int(fcolFilter[(row+lr.sizes.topMargin)&15][(col+lr.sizes.leftMargin)&15])
	case xtransFilters:
		return int(lr.id.xtrans[(row+6)%6][(col+6)%6])
	}
	return lr.fc(row, col)
}

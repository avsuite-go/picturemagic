// Copyright 2019-2025 LibRaw LLC (info@libraw.org)
// Copyright (dcraw.c) 1997-2018 by Dave Coffin
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from tiff.cpp in LibRaw 0.22.3.

package libraw

import "iter"

// maxTags is the largest number of entries in a directory. A larger number shows a file with errors.
const maxTags = 1000

// tiffTag is an entry of a TIFF directory.
type tiffTag struct {
	id     int   // the number of the entry. The upper 16 bits have the number of the parent.
	typ    int   // the TIFF type
	length int   // the number of values
	next   int64 // the position of the next entry in the file
}

// nextTag reads an entry of a TIFF directory, and moves to its values.
//
// Parameters:
//   - base: the position that the offsets count from.
func (lr *libRaw) nextTag(base int64) tiffTag {
	in := lr.source.input
	if in.size()-in.tell() < 12 {
		panic(errEnd)
	}
	t := tiffTag{id: int(lr.get2()), typ: int(lr.get2()), length: int(lr.get4())}
	t.next = in.tell() + 4
	if uint32(t.length*unitSize(t.typ)) > 4 {
		in.seek(int64(lr.get4())+base, 0)
	}
	return t
}

// tags reads the number of entries of a TIFF directory at the current position of the file, and
// then gives the entries.
//
// Parameters:
//   - base: the position that the offsets count from.
//   - parent: the number of the entry that has this directory, or 0.
func (lr *libRaw) tags(base int64, parent int) iter.Seq[tiffTag] {
	return func(yield func(tiffTag) bool) {
		if count := int(lr.get2()); count <= maxTags {
			lr.entries(base, parent, count)(yield)
		}
	}
}

// entries gives the entries of a TIFF directory at the current position of the file. During each
// step, the position is at the values. The byte order is the same at each step.
//
// Parameters:
//   - base: the position that the offsets count from.
//   - parent: the number of the entry that has this directory, or 0.
//   - count: the number of entries.
func (lr *libRaw) entries(base int64, parent, count int) iter.Seq[tiffTag] {
	return func(yield func(tiffTag) bool) {
		in, order := lr.source.input, lr.unpacker.order
		for range count {
			lr.unpacker.order = order
			t := lr.nextTag(base)
			t.id |= parent << 16 & 0xffffffff
			outside := t.length > 8 && in.tell()+int64(t.length) > 2*in.size()
			if !outside && !yield(t) {
				return
			}
			in.seek(t.next, 0)
		}
	}
}

// text reads the text of an entry.
//
// Parameters:
//   - t: the entry.
//   - limit: the largest number of bytes.
func (lr *libRaw) text(t tiffTag, limit int) string {
	return stread(min(t.length, limit), lr.source.input)
}

// readBlackLevels reads the black levels of the four filters.
func (lr *libRaw) readBlackLevels() {
	for c := range 4 {
		lr.color.cblack[c^c>>1] = uint32(lr.get2())
	}
}

// readMatrix reads a color matrix with 16-bit numbers.
//
// Parameters:
//   - scale: the value of the number 1 in the file.
func (lr *libRaw) readMatrix(scale float32) {
	for i := range 3 {
		for c := range 3 {
			lr.color.cmatrix[i][c] = float32(int16(lr.get2())) / scale
		}
	}
}

// setAperture sets the aperture from the notes of the camera maker, if the file has no other one.
//
// Parameters:
//   - v: the aperture.
func (lr *libRaw) setAperture(v float32) {
	if abs32(lr.other.aperture) < 0.17 && float64(v) <= 126.3 {
		lr.other.aperture = v
	}
}

// tagtypeDataunitBytes has the size of one value of each TIFF type.
var tagtypeDataunitBytes = [20]int{
	1, 1, 1, 2, 4, 8, 1, 1, 2, 4, 8, 4, 8, 4, 2, 8,
	8, 8, 8, 8,
}

// unitSize gives the size of one value of a TIFF type.
//
// Parameters:
//   - typ: the TIFF type.
func unitSize(typ int) int {
	if typ < 0 || typ >= len(tagtypeDataunitBytes) {
		return tagtypeDataunitBytes[0]
	}
	return tagtypeDataunitBytes[typ]
}

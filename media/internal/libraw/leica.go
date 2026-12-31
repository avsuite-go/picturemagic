// Copyright 2019-2025 LibRaw LLC (info@libraw.org)
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from leica.cpp in LibRaw 0.22.3.

package libraw

import (
	"slices"
	"strings"
)

// These are the kinds of Leica notes that have no number of their own.
const (
	leicaM9Part = 0x3400 // a part of the notes of the M9
	leicaDMR    = -2     // the digital back of the R9
	leicaM8     = -3
)

// parseLeicaMakernote reads the notes of a Leica camera.
//
// Parameters:
//   - base: the position that the offsets count from.
//   - parent: the number of the entry that has the notes.
func (lr *libRaw) parseLeicaMakernote(base int64, parent int) {
	in, order := lr.source.input, lr.unpacker.order
	var head [10]byte
	in.read(head[:])
	kind := 0
	switch {
	case strings.HasPrefix(string(head[:]), "LEICA"):
		in.seek(-2, 1)
		kind = int(head[6])<<8 | int(head[7])
		if kind == 0 && (strings.HasPrefix(lr.id.model, "M8") || strings.HasPrefix(tail(lr.id.model, 6), "M8")) {
			kind = leicaM8
		}
		if !slices.Contains([]int{0, 0x0200, 0x0800, 0x0900, 0x0a00, 0x02ff}, kind) {
			base = in.tell() - 8
		}
	default:
		in.seek(-10, 1)
		kind = pick(parent == leicaM9Part, leicaM9Part, leicaDMR)
	}
	for t := range lr.tags(base, parent) {
		switch {
		case kind == leicaDMR && t.id == 0x000d:
			for c := range 3 {
				lr.color.camMul[c] = float32(lr.get2())
			}
			lr.color.camMul[3] = lr.color.camMul[1]
		case kind == leicaM8 && t.id == 0x0313 || kind == leicaM9Part && t.id == leicaM9Part<<16|0x3406:
			lr.setAperture(lr.getrealf(t.typ))
		case kind == 0x0200 && t.id == 0x035a:
			lr.setAperture(float32(lr.get4()) / 1000)
		case kind == 0x0300 && t.id == leicaM9Part: // M9, M Monochrom and M-E
			lr.parseLeicaMakernote(base, leicaM9Part)
		}
	}
	lr.unpacker.order = order
}

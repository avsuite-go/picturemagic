// Copyright (C) 2018-2019 Alexey Danilchenko
// Copyright (C) 2019 Alex Tutubalin, LibRaw LLC
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from crx.cpp in LibRaw 0.22.3.

package libraw

// crxLevel is a level of the inverse wavelet transform of a plane. It makes the rows of the next
// level from the rows of four bands.
type crxLevel struct {
	width, height int
	low           []int32    // the row of the level below, or of band 0
	horizontal    [3][]int32 // rows after the horizontal transform
	rows          [5][]int32 // rows after the vertical transform
	next          int        // the row of rows that the next step uses
	ready         int        // the number of rows that take can give
	line          int        // the number of rows of this level up to now
}

// row gives a row after the vertical transform.
//
// Parameters:
//   - i: the distance from the current row.
func (l *crxLevel) row(i int) []int32 { return l.rows[(l.next+i+5)%5] }

// take gives the next complete row.
func (l *crxLevel) take() []int32 {
	row := l.row(-l.ready)
	l.ready--
	return row
}

// add makes new rows available.
//
// Parameters:
//   - n: the number of rows.
func (l *crxLevel) add(n int) {
	l.ready += n
	l.line += n
	l.next = (l.next + n) % 5
}

// prepare makes the buffers of a plane.
//
// Parameters:
//   - width, height: the size of the tile.
func (p *crxPlane) prepare(width, height int) {
	for i := range p.bands {
		p.bands[i].prepare()
	}
	p.levels = make([]crxLevel, len(p.bands)/3)
	for i := range p.levels {
		l := &p.levels[i]
		if l.width, l.height = width, height; i < len(p.levels)-1 {
			l.width, l.height = p.bands[3*i+5].width, p.bands[3*i+4].height
		}
		buffer := make([]int32, 8*l.width)
		cut := func() (row []int32) {
			row, buffer = buffer[:l.width], buffer[l.width:]
			return row
		}
		for j := range l.horizontal {
			l.horizontal[j] = cut()
		}
		for j := range l.rows {
			l.rows[j] = cut()
		}
	}
}

// release deletes the buffers of a plane.
func (p *crxPlane) release() { p.bands, p.levels = nil, nil }

// levelTable gives the quantization steps of a level, or nil.
//
// Parameters:
//   - tables: the steps of the tile.
//   - level: the number of the level.
func levelTable(tables []crxStepTable, level int) *crxStepTable {
	if tables == nil {
		return nil
	}
	return &tables[level]
}

// widen does the horizontal transform.
//
// Parameters:
//   - out: the new row.
//   - low, high: the coefficients of the low and the high frequencies.
func (e crxEdges) widen(out, low, high []int32) {
	n := len(out)
	if n <= 1 {
		out[0] = low[0]
		return
	}
	left := low[0] - (high[0]+1)>>1
	if e.left {
		left = low[0] - (high[0]+high[1]+2)>>2
		high = high[1:]
	}
	out[0] = left
	pairs := (n - 2) / 2
	low, out = low[1:], out[1:]
	inner, h, o := low[:pairs], high[:pairs+1], out[:2*pairs]
	for i, v := range inner {
		next := v - (h[i]+h[i+1]+2)>>2
		o[2*i] = h[i] + (next+left)>>1
		o[2*i+1] = next
		left = next
	}
	out, last := out[2*pairs:], high[pairs]
	if !e.right && n&1 == 0 {
		out[0] = left + last
		return
	}
	next := int32(0)
	if e.right {
		next = low[pairs] - (last+high[pairs+1]+2)>>2
	} else {
		next = low[pairs] - (last+1)>>1
	}
	out[0] = last + (next+left)>>1
	if n&1 != 0 {
		out[1] = next
	}
}

// start decodes the first rows of all levels.
//
// Parameters:
//   - tables: the quantization steps of the tile, or nil.
func (p *crxPlane) start(tables []crxStepTable) {
	for level := range p.levels {
		l, bands, table := &p.levels[level], p.bands[3*level:], levelTable(tables, level)
		if level > 0 {
			l.low = p.levels[level-1].take()
		} else {
			bands[0].decode(table)
			l.low = bands[0].out
		}
		bands[1].decode(table)
		first := l.row(0)
		if l.height <= 1 {
			p.widen(first, l.low, bands[1].out)
			l.add(1)
			continue
		}
		bands[2].decode(table)
		bands[3].decode(table)
		l0, l1, l2 := l.horizontal[0], l.horizontal[1], l.horizontal[2]
		p.widen(l0, l.low, bands[1].out)
		if p.top {
			p.widen(l1, bands[2].out, bands[3].out)
			bands[2].decode(table)
			bands[3].decode(table)
			p.widen(l2, bands[2].out, bands[3].out)
			for i := range first {
				first[i] = l0[i] - (l1[i]+l2[i]+2)>>2
			}
		} else {
			p.widen(l2, bands[2].out, bands[3].out)
			for i := range first {
				first[i] = l0[i] - (l2[i]+1)>>1
			}
		}
		p.decodeLevel(level, tables)
		p.transform(level)
	}
}

// decodeLevel decodes the rows of the bands that the next step of a level needs.
//
// Parameters:
//   - level: the number of the level.
//   - tables: the quantization steps of the tile, or nil.
func (p *crxPlane) decodeLevel(level int, tables []crxStepTable) {
	l, bands, table := &p.levels[level], p.bands[3*level:], levelTable(tables, level)
	if l.ready != 0 {
		return
	}
	last := l.line >= l.height-3 && !p.bottom
	if last && l.height&1 == 0 {
		return
	}
	if level > 0 {
		p.decodeLevel(level-1, tables)
	} else {
		bands[0].decode(table)
	}
	bands[1].decode(table)
	if !last {
		bands[2].decode(table)
		bands[3].decode(table)
	}
}

// transform makes the next rows of a level from the rows of the bands.
//
// Parameters:
//   - level: the number of the level.
func (p *crxPlane) transform(level int) {
	l, bands := &p.levels[level], p.bands[3*level:]
	last := l.line >= l.height-3
	if l.ready != 0 || last && p.bottom {
		return
	}
	r0, r1, r2 := l.row(0), l.row(1), l.row(2)
	if last && l.height&1 == 0 {
		for i, v := range l.horizontal[2] {
			r1[i] = r0[i] + v
		}
		l.add(2)
		return
	}
	if level > 0 {
		p.transform(level - 1)
		l.low = p.levels[level-1].take()
	}
	even := l.horizontal[0]
	p.widen(even, l.low, bands[1].out)
	odd, next := l.horizontal[2], l.horizontal[1] // The two rows of high frequencies around it.
	l.horizontal[1], l.horizontal[2] = odd, next
	if last {
		for i, v := range odd {
			d := even[i] - (v+1)>>1
			r1[i] = v + (d+r0[i])>>1
			r2[i] = d
		}
		l.add(3)
		return
	}
	p.widen(next, bands[2].out, bands[3].out)
	odd, next, r0, r1, r2 = odd[:len(even)], next[:len(even)], r0[:len(even)], r1[:len(even)], r2[:len(even)]
	for i, v := range even {
		d := v - (next[i]+odd[i]+2)>>2
		r1[i] = odd[i] + (d+r0[i])>>1
		r2[i] = d
	}
	l.add(2)
}

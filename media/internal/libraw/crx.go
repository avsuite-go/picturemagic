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

import "encoding/binary"

// crxHeader describes the pictures of a track of a CR3 file.
type crxHeader struct {
	version               int // 0x100 or 0x200
	width, height         int
	tileWidth, tileHeight int
	bits                  int // the number of bits of a sample
	planes                int // 1, or 4 for the four filters of a sensor
	layout                int // the turn of the filter pattern
	encoding              int // 0, 1 or 3
	levels                int // the number of levels of the wavelet transform
	headerSize            int // the length of the headers at the start of the data
	medianBits            int
}

// crxEdges tells at which sides a tile has neighbors.
type crxEdges struct {
	left, right, top, bottom bool
}

// crxTile is a part of the picture.
type crxTile struct {
	crxEdges
	width, height int
	planes        []crxPlane
	tables        []crxStepTable // the quantization of each level, or nil
}

// crxPlane has the data of one color filter in a tile.
type crxPlane struct {
	crxEdges
	bands  []crxBand
	levels []crxLevel
}

// crxStepTable has the quantization steps of a level.
type crxStepTable struct {
	width int
	steps []uint32
}

// crxImage decodes a picture of a CR3 file.
type crxImage struct {
	crxHeader
	tiles []crxTile // the tiles by rows
	cols  int       // the number of tiles in a row
	data  []byte    // the file from the start of the picture data
	out   []uint16  // the sensor values
}

// crxExtraSizes has the number of additional coefficients of bands that have a neighbor to the
// right or below. The index is the number of levels, the size of the tile modulo 8, and two
// numbers for each level.
var crxExtraSizes = [3]string{
	"110000100000110000100000110000100000110000100000",
	"111100101000122100111100111100101000122100111100",
	"111111101010122221111221111221101111122111111111",
}

// crxSteps has the quantization steps of the first six parameters.
var crxSteps = [6]uint32{0x28, 0x2d, 0x33, 0x39, 0x40, 0x48}

// crxStep gives the quantization step of a parameter.
//
// Parameters:
//   - q: the parameter.
func crxStep(q int32) uint32 {
	if q/6 >= 6 {
		return crxSteps[q%6] << ((q/6 - 6) & 31)
	}
	return crxSteps[max(0, q%6)] >> (6 - q/6)
}

// parseCRXHeader reads the description of the picture in a track.
//
// Parameters:
//   - b: the data of the CMP1 box.
func parseCRXHeader(b []byte) (crxHeader, bool) {
	long := func(at int) int { return int(int32(binary.BigEndian.Uint32(b[at:]))) }
	h := crxHeader{
		version: int(binary.BigEndian.Uint16(b[4:])),
		width:   long(8), height: long(12), tileWidth: long(16), tileHeight: long(20),
		bits: int(b[24]), planes: int(b[25] >> 4), layout: int(b[25] & 15),
		encoding: int(b[26] >> 4), levels: int(b[26] & 15), headerSize: long(28), medianBits: int(b[24]),
	}
	if b[32]>>7 != 0 && len(b) >= 85 && h.planes == 4 && b[56]>>6&1 != 0 {
		h.medianBits = int(b[84])
	}
	maxBits := 14
	switch h.encoding {
	case 0, 3:
	case 1:
		maxBits = 15
	default:
		return h, false
	}
	switch h.planes {
	case 1:
		if h.layout != 0 || h.encoding != 0 || h.bits != 8 {
			return h, false
		}
	case 4:
		if (h.width|h.height|h.tileWidth|h.tileHeight)&1 != 0 || h.layout > 3 || h.bits == 8 {
			return h, false
		}
	default:
		return h, false
	}
	ok := (h.version == 0x100 || h.version == 0x200) && h.headerSize > 0 && h.bits > 0 && h.bits <= maxBits &&
		h.medianBits > 0 && h.medianBits <= 16 && h.tileWidth <= h.width && h.tileHeight <= h.height && h.levels <= 3
	return h, ok
}

// loadCRX decodes the compressed data of a CR3 file.
func (lr *libRaw) loadCRX() {
	h := lr.unpacker.crx
	if lr.unpacker.dataSize < int64(h.headerSize) {
		lr.derror()
	}
	if h.planes == 4 {
		h.width, h.height, h.tileWidth, h.tileHeight = h.width/2, h.height/2, h.tileWidth/2, h.tileHeight/2
	}
	lr.color.maximum = 1<<h.bits - 1
	lr.source.input.seek(lr.unpacker.dataOffset, 0)
	data := lr.source.input.next(int(lr.source.input.size()))
	if len(data) < h.headerSize {
		panic(errEnd)
	}
	img := &crxImage{crxHeader: h, data: data, out: lr.rawData.rawImage}
	if !img.divide() || !img.readHeaders() {
		panic(errCorrupt)
	}
	var failed [4]bool
	each(h.planes, func(plane int) { failed[plane] = !img.decodePlane(plane) })
	for _, f := range failed {
		if f {
			lr.derror()
		}
	}
	if h.encoding == 3 {
		each(h.height, img.convertRow)
	}
}

// divide finds the sizes and the neighbors of the tiles.
func (m *crxImage) divide() bool {
	const minSize, maxSize = 0x16, 0x7fff
	if m.tileWidth < minSize || m.tileHeight < minSize || m.width > maxSize || m.height > maxSize {
		return false
	}
	m.cols = (m.width + m.tileWidth - 1) / m.tileWidth
	rows := (m.height + m.tileHeight - 1) / m.tileHeight
	lastWidth, lastHeight := m.width-m.tileWidth*(m.cols-1), m.height-m.tileHeight*(rows-1)
	if m.cols > 255 || rows > 255 || lastWidth < minSize || lastHeight < minSize {
		return false
	}
	m.tiles = make([]crxTile, rows*m.cols)
	for i := range m.tiles {
		row, col := i/m.cols, i%m.cols
		t := &m.tiles[i]
		t.crxEdges = crxEdges{left: col > 0, right: col < m.cols-1, top: row > 0, bottom: row < rows-1}
		t.width = pick(t.right, m.tileWidth, lastWidth)
		t.height = pick(t.bottom, m.tileHeight, lastHeight)
	}
	return true
}

// crxReader reads the headers at the start of the picture data.
type crxReader struct {
	data []byte
}

// next gives the next header, and its two numbers: the type, and the length of its data.
func (r *crxReader) next() (b []byte, kind, size int) {
	if len(r.data) < 12 {
		return nil, 0, 0
	}
	kind, size = int(binary.BigEndian.Uint16(r.data)), int(binary.BigEndian.Uint16(r.data[2:]))
	if size != 8 && size != 16 || len(r.data) < size+4 {
		return nil, 0, 0
	}
	b, r.data = r.data[:size+4], r.data[size+4:]
	return b, kind, size
}

// readHeaders reads the headers of the tiles, the planes and the bands.
func (m *crxImage) readHeaders() bool {
	r := &crxReader{m.data[:m.headerSize]}
	start := m.headerSize // The position of the data of the tile.
	for i := range m.tiles {
		b, kind, size := r.next()
		if kind != 0xff01 && kind != 0xff11 || kind == 0xff01 && size != 8 || int(binary.BigEndian.Uint16(b[8:])) != i {
			return false
		}
		tail := binary.BigEndian.Uint16(b[10:])
		tables, extra := 0, 0 // The lengths of the parts before the planes.
		if size == 16 {
			if tail != 0x4000 || binary.BigEndian.Uint16(b[18:]) != 0 {
				return false
			}
			tables, extra = int(binary.BigEndian.Uint32(b[12:])), int(binary.BigEndian.Uint16(b[16:]))
		} else if tail != 0 {
			return false
		}
		t := &m.tiles[i]
		t.planes = make([]crxPlane, m.planes)
		at := start + tables + extra
		for p := range t.planes {
			length, ok := m.readPlane(r, t, p, at)
			if !ok {
				return false
			}
			at += length
		}
		if size == 16 && m.version == 0x200 {
			if m.levels < 1 {
				return false
			}
			t.readTables(m.part(start, tables), m.levels)
		}
		start += int(binary.BigEndian.Uint32(b[4:]))
	}
	return true
}

// part gives a part of the picture data.
//
// Parameters:
//   - at: the position.
//   - size: the length.
func (m *crxImage) part(at, size int) []byte {
	at = min(at, len(m.data))
	return m.data[at:min(at+max(0, size), len(m.data))]
}

// readPlane reads the headers of a plane and its bands. It gives the length of the data.
//
// Parameters:
//   - r: the headers.
//   - t: the tile.
//   - number: the number of the plane.
//   - at: the position of the data.
func (m *crxImage) readPlane(r *crxReader, t *crxTile, number, at int) (length int, ok bool) {
	b, kind, size := r.next()
	if kind != 0xff02 && kind != 0xff12 || size != 8 || int(b[8]>>4) != number || b[9]|b[10]|b[11] != 0 {
		return 0, false
	}
	rounding, predicted := b[8]>>1&3, b[8]&8 != 0
	if rounding != 0 && (m.levels != 0 || !predicted) {
		return 0, false
	}
	p := &t.planes[number]
	p.crxEdges = t.crxEdges
	p.bands = make([]crxBand, 3*m.levels+1)
	for i := range p.bands {
		size, ok := p.bands[i].readHeader(r, i, m.part(at, len(m.data)))
		if !ok {
			return 0, false
		}
		at += size
	}
	p.bands[0].predicted = predicted
	if rounding != 0 {
		p.bands[0].rounding = 1 << (rounding - 1)
	}
	m.setBandSizes(t, p)
	return int(binary.BigEndian.Uint32(b[4:])), true
}

// readHeader reads the header of a band. It gives the length of its data.
//
// Parameters:
//   - r: the headers.
//   - number: the number of the band.
//   - data: the picture data from the start of the band.
func (d *crxBand) readHeader(r *crxReader, number int, data []byte) (length int, ok bool) {
	b, kind, size := r.next()
	if (kind != 0xff03 || size != 8) && (kind != 0xff13 || size != 16) || int(b[8]>>4) != number {
		return 0, false
	}
	length = int(binary.BigEndian.Uint32(b[4:]))
	unused := 0 // The number of bytes at the end that have no data.
	if kind == 0xff03 {
		v := binary.BigEndian.Uint32(b[8:])
		unused, d.adaptive, d.param = int(v&0x7ffff), v&0x8000000 != 0, int32(v>>19&0xff)
	} else {
		if binary.BigEndian.Uint16(b[8:])&0xfff != 0 || binary.BigEndian.Uint16(b[18:]) != 0 {
			return 0, false
		}
		unused = int(binary.BigEndian.Uint16(b[16:]))
		d.stepBase, d.stepFactor = int32(binary.BigEndian.Uint32(b[12:])), uint32(binary.BigEndian.Uint16(b[10:]))
	}
	d.bits.data = data[:max(0, min(length-unused, len(data)))]
	return length, true
}

// setBandSizes calculates the sizes of the bands of a plane.
//
// Parameters:
//   - t: the tile.
//   - p: the plane.
func (m *crxImage) setBandSizes(t *crxTile, p *crxPlane) {
	width, height := t.width, t.height
	if m.levels == 0 {
		p.bands[0].width, p.bands[0].height = width, height
		return
	}
	// extra gives the number of additional coefficients of the two halves of a level.
	extra := func(size, level int, neighbor bool) (low, high int) {
		if !neighbor {
			return 0, 0
		}
		row := crxExtraSizes[m.levels-1][6*(size&7)+2*level:]
		return int(row[0] - '0'), int(row[1] - '0')
	}
	// set stores the size of a band, and the parts of it that belong to the neighbors.
	set := func(d *crxBand, level, width, height, left, right, top, bottom int) {
		d.width, d.height = width, height
		if m.version == 0x200 {
			d.left, d.right, d.top, d.bottom, d.shift = left, right, top, bottom, 3-level
		}
	}
	lowWidth, lowHeight := 0, 0
	for level := range m.levels {
		oddWidth, oddHeight := width&1, height&1
		width, height = (width+1)>>1, (height+1)>>1
		w0, w1 := extra(t.width, level, t.right)
		h0, h1 := extra(t.height, level, t.bottom)
		left, top := b2i(t.left), b2i(t.top)
		highWidth, highHeight := width+w0+left-oddWidth, height+h0+top-oddHeight
		last := 3 * (m.levels - level)
		set(&p.bands[last], level+1, highWidth, highHeight, left, w0, top, h0)
		set(&p.bands[last-1], level+1, width+w1, highHeight, 0, w1, top, h0)
		set(&p.bands[last-2], level+1, highWidth, height+h1, left, w0, 0, h1)
		lowWidth, lowHeight = w1, h1
	}
	set(&p.bands[0], m.levels, width+lowWidth, height+lowHeight, 0, lowWidth, 0, lowHeight)
}

// readTables reads the quantization parameters of a tile, and makes the steps of all levels.
//
// Parameters:
//   - data: the compressed parameters.
//   - levels: the number of levels.
func (t *crxTile) readTables(data []byte, levels int) {
	r := crxBits{data: data}
	width, height := (t.width+7)>>3, (t.height+1)>>1
	params := make([]int32, 0, width*height)
	lines := [2][]int32{make([]int32, width+2), make([]int32, width+2)}
	k := int32(0)
	for row := range height {
		top, line := lines[row&1], lines[1-row&1]
		if row == 0 {
			line[0] = 0
		} else {
			line[0] = top[1]
		}
		for i := range width {
			v := line[i]
			if row > 0 {
				v = crxPredict(line[i], top[i+1], top[i])
			}
			code := r.code(k, 23, 8)
			line[i+1] = v + crxSigned(code)
			if row > 0 && i < width-1 {
				code = (code + 2*uint32(abs(top[i+2]-top[i+1]))) >> 1
			}
			k = crxNextK(k, code, 7)
			params = append(params, line[i+1]+4)
		}
		line[width+1] = line[width] + 1
	}
	for level := range levels {
		rows := 1 << (levels - 1 - level) // The number of rows of parameters for a row of the level.
		table := crxStepTable{width: width}
		for row := 0; row < height; row += rows {
			for col := range width {
				sum := int32(0)
				for i := range rows {
					sum += params[min(row+i, height-1)*width+col]
				}
				table.steps = append(table.steps, crxStep(sum/int32(rows)))
			}
		}
		t.tables = append(t.tables, table)
	}
}

// decodePlane decodes all tiles of a plane. It gives false if the data has errors.
//
// Parameters:
//   - number: the number of the plane.
func (m *crxImage) decodePlane(number int) (ok bool) {
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	row, col := 0, 0
	for i := range m.tiles {
		t := &m.tiles[i]
		p := &t.planes[number]
		p.prepare(t.width, t.height)
		if len(p.levels) == 0 && len(p.bands[0].bits.data) == 0 {
			return true
		}
		if len(p.levels) > 0 {
			p.start(t.tables)
		}
		for y := range t.height {
			var line []int32
			if last := len(p.levels) - 1; last >= 0 {
				p.decodeLevel(last, t.tables)
				p.transform(last)
				line = p.levels[last].take()
			} else {
				p.bands[0].decodeLine()
				line = p.bands[0].out
			}
			m.store(number, row+y, col, line)
		}
		p.release()
		if col += t.width; col == m.width {
			col, row = 0, row+t.height
		}
	}
	return true
}

// position gives the index of the first sample of a plane in the picture.
//
// Parameters:
//   - plane: the number of the plane.
func (m *crxImage) position(plane int) int {
	turned := plane ^ m.layout
	return turned&1 + turned>>1*2*m.width
}

// store writes a part of a row of a plane.
//
// Parameters:
//   - plane: the number of the plane.
//   - row, col: the position in the plane.
//   - line: the values.
func (m *crxImage) store(plane, row, col int, line []int32) {
	median, low, high := int32(1)<<(m.bits-1), int32(0), int32(1)<<m.bits-1
	switch {
	case m.encoding == 1:
		median, low, high = 0, -median, median-1
	case m.encoding == 3: // convertRow changes these values later.
		median, low, high = 0, -1<<31, 1<<31-1
	case m.planes == 1:
		out := m.out[m.width*row+col:][:len(line)]
		for i, v := range line {
			out[i] = uint16(max(low, min(median+v, high)))
		}
		return
	}
	out := m.out[m.position(plane)+4*m.width*row+2*col:]
	for i, v := range line {
		out[2*i] = uint16(max(low, min(median+v, high)))
	}
}

// convertRow changes the brightness and the color differences of two rows to sensor values.
//
// Parameters:
//   - row: the row of the planes.
func (m *crxImage) convertRow(row int) {
	var out [4][]uint16
	for p := range out {
		out[p] = m.out[m.position(p)+4*m.width*row:]
	}
	median, high := int32(1)<<(m.medianBits-1)<<10, int32(1)<<m.medianBits-1
	for i := 0; i < 2*m.width; i += 2 {
		y, cb := int32(int16(out[0][i])), int32(int16(out[1][i]))
		d, cr := int32(int16(out[2][i])), int32(int16(out[3][i]))
		y = median + y<<10
		green := y - 168*cb - 585*cr
		if green < 0 {
			green = -((-green + 512) >> 9 &^ 1)
		} else {
			green = (green + 512) >> 9 &^ 1
		}
		out[0][i] = uint16(max(0, min((y+1510*cr+512)>>10, high)))
		out[1][i] = uint16(max(0, min((d+green+1)>>1, high)))
		out[2][i] = uint16(max(0, min((green-d+1)>>1, high)))
		out[3][i] = uint16(max(0, min((y+1927*cb+512)>>10, high)))
	}
}

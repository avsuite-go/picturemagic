// Copyright (c) 2021, Tampere University, ITU/ISO/IEC, project contributors
// Copyright 2026 The PictureMagic authors
// All rights reserved.
//
// Use of this source code is governed by the 3-clause BSD license in the file LICENSE of this directory.

// Changed: ported to Go from encoder.c, encoderstate.c and encode_coding_tree.c in Kvazaar 2.3.2.

// Package kvazaar writes one image as HEVC data. It is a port of the encoder Kvazaar with the settings that libheif uses for images.
package kvazaar

import (
	"math"

	"github.com/avsuite-go/picturemagic/internal/parallel"
)

// Settings has the settings for an image.
type Settings struct {
	Quantizer int  // The strength of the quantization from 0 to 51. The value 0 gives the best quality.
	Lossless  bool // Keep all the values of the samples.

	FullRange bool  // The samples use all the values from 0 to 255.
	Primaries uint8 // The code of the color primaries. The value 2 tells that they are not known.
	Transfer  uint8 // The code of the transfer function.
	Matrix    uint8 // The code of the matrix for the colors.
}

// Plane has the samples of one component.
type Plane struct {
	Samples []uint8
	Stride  int // The distance between two lines.
}

// settings has the settings, and the values that the encoder calculates from them.
type settings struct {
	Settings
	level      int     // The strength of the quantization for the blocks.
	lambda     float64 // The price of one bit, as a distortion.
	lambdaRoot float64
	quantizers [2]quantizer // The quantizers for the luma and for the chroma.
}

// plane has the samples of one component. Its size is a multiple of the size of the smallest block.
type plane struct {
	samples               []uint8
	stride, width, height int
}

// image has the data of an image during the coding.
type image struct {
	width, height   int // The size of the luma. It is a multiple of 8.
	columns, rows   int // The number of squares.
	source, decoded []plane
	units           []unit // The decisions for each 4 × 4 samples.
	unitStride      int
	bottoms         [3][][]uint8 // The last line of each row of squares, before the filters.
	offsets         []squareOffsets
}

// newImage prepares the data for an image.
//
// Parameters:
//   - planes: the luma, and the two planes with chroma that have half of the size.
//   - width, height: the size of the luma.
func newImage(planes []Plane, width, height int) *image {
	m := &image{width: (width + 7) &^ 7, height: (height + 7) &^ 7}
	m.columns, m.rows = (m.width+squareSize-1)/squareSize, (m.height+squareSize-1)/squareSize
	m.unitStride = m.width / 4
	m.units = make([]unit, m.unitStride*m.height/4)
	m.offsets = make([]squareOffsets, m.columns*m.rows)
	for i, from := range planes {
		shift := min(i, 1)
		p := plane{stride: m.width >> shift, width: m.width >> shift, height: m.height >> shift}
		p.samples = make([]uint8, p.stride*p.height)
		m.decoded = append(m.decoded, plane{samples: make([]uint8, len(p.samples)), stride: p.stride, width: p.width, height: p.height})
		w, h := (width+shift)>>shift, (height+shift)>>shift
		for y := range p.height {
			line := p.samples[y*p.stride:][:p.stride]
			copy(line, from.Samples[min(y, h-1)*from.Stride:][:w])
			fill(line[w:], line[w-1])
		}
		m.source = append(m.source, p)
		m.bottoms[i] = make([][]uint8, m.rows)
		for row := range m.bottoms[i] {
			m.bottoms[i][row] = make([]uint8, p.width)
		}
	}
	return m
}

// hasChroma tells if the image has color.
func (m *image) hasChroma() bool {
	return len(m.source) > 1
}

// unit gives the decisions for a position in the image.
//
// Parameters:
//   - x, y: the position.
func (m *image) unit(x, y int) *unit {
	return &m.units[y>>2*m.unitStride+x>>2]
}

// keep copies the results of the search for one square to the image.
//
// Parameters:
//   - t: the results.
//   - x, y: the position of the square in the image.
func (m *image) keep(t *tree, x, y int) {
	width, height := min(squareSize, m.width-x), min(squareSize, m.height-y)
	for row := 0; row < height; row += 4 {
		start := (row>>2+1)*17 + 1
		copy(m.units[(y+row)>>2*m.unitStride+x>>2:], t.units[start:start+width>>2])
	}
	for i := range m.decoded {
		shift := min(i, 1)
		p := &m.decoded[i]
		size := squareSize >> shift
		w, h := width>>shift, height>>shift
		for row := range h {
			copy(p.samples[(y>>shift+row)*p.stride+x>>shift:], t.planes[i][row*size:][:w])
		}
		copy(m.bottoms[i][y/squareSize][x>>shift:], t.planes[i][(h-1)*size:][:w])
	}
}

// Encode writes an image. If the size of the image is not a multiple of 8, the data tells which samples a decoder must remove.
//
// Parameters:
//   - planes: the luma, and the two planes with chroma that have half of the size. A gray image has only the luma.
//   - width, height: the size of the luma.
//   - s: the settings.
//
// The result has the units of the file with the codes for their starts.
func Encode(planes []Plane, width, height int, s Settings) []byte {
	level := min(max(s.Quantizer-3, 0), 51)
	lambda := 0.57 * math.Pow(2, float64(level-12)/3)
	all := &settings{Settings: s, level: level, lambda: lambda, lambdaRoot: math.Sqrt(lambda)}
	all.quantizers = [2]quantizer{newQuantizer(level, lambda), newQuantizer(int(chromaScale[level]), lambda)}
	m := newImage(planes, width, height)

	// Each row of squares starts with the contexts after the second square of the row above. The rows can thus run at the same time.
	rows := make([]*rowEncoder, m.rows)
	for i := range rows {
		rows[i] = &rowEncoder{image: m, settings: all, row: i, done: make(chan struct{}, m.columns)}
		if i > 0 {
			rows[i].above = rows[i-1]
		}
	}
	parallel.Tasks(len(rows), func(i int) { rows[i].run() })
	if !s.Lossless {
		m.applyOffsets(parallel.Rows)
	}
	return m.file(all, rows)
}

// rowEncoder writes one row of squares.
type rowEncoder struct {
	image    *image
	settings *settings
	row      int
	above    *rowEncoder   // The row above, if there is one.
	done     chan struct{} // The row sends one value after each square.
	shared   contexts      // The contexts for the row below.
	coder    coder
}

// run writes the row.
func (r *rowEncoder) run() {
	m := r.image
	r.coder.reset()
	r.coder.contexts = newContexts(r.settings.level)
	search := newSearcher(m, r.settings, &r.coder)
	y := r.row * squareSize
	for column := range m.columns {
		r.wait(column)
		x := column * squareSize
		search.square(x, y)
		first := search.trees[0]
		m.keep(first, x, y)
		if !r.settings.Lossless {
			m.smoothEdges(x, y, r.settings.level)
			m.searchOffsets(x, y, r.settings, &r.coder.contexts)
			r.coder.writeOffsets(&m.offsets[r.row*m.columns+column], x > 0, y > 0, m.hasChroma())
		}
		writer := treeWriter{image: m, coder: &r.coder, tree: first, x: x, y: y, lossless: r.settings.Lossless}
		writer.block(0, 0, 0)

		last := column == m.columns-1
		r.coder.end(last && r.row == m.rows-1)
		if last {
			if r.row != m.rows-1 {
				r.coder.end(true)
			}
			r.coder.finish()
		}
		if column == 1 {
			r.shared = r.coder.contexts
		}
		r.done <- struct{}{}
	}
}

// wait stops until the row above has the data for the next square, which includes the square above and to the right.
//
// Parameters:
//   - column: the column of the next square.
func (r *rowEncoder) wait(column int) {
	if r.above == nil {
		return
	}
	columns := r.image.columns
	if column == 0 {
		<-r.above.done
	}
	if column+1 < columns {
		<-r.above.done
	}
	if column == 0 && columns > 1 {
		r.coder.contexts = r.above.shared
	}
}

// treeWriter writes the decisions and the coefficients of one square.
type treeWriter struct {
	image    *image
	coder    *coder
	tree     *tree
	x, y     int // The position of the square in the image.
	lossless bool
}

// block writes a block.
//
// Parameters:
//   - x, y: the position of the block in the square.
//   - depth: the depth of the block.
func (w *treeWriter) block(x, y, depth int) {
	m := w.image
	size := squareSize >> depth
	if w.x+x >= m.width || w.y+y >= m.height {
		return
	}
	u := w.tree.at(x, y)
	if depth < deepestUnit {
		split := true
		if w.x+x+size <= m.width && w.y+y+size <= m.height {
			split = int(u.depth) > depth
			context := contextSplit
			if w.x+x > 0 && int(w.tree.at(x-1, y).depth) > depth {
				context++
			}
			if w.y+y > 0 && int(w.tree.at(x, y-1).depth) > depth {
				context++
			}
			w.coder.bit(context, number(split))
		}
		if split {
			for i := range 4 {
				w.block(x+i&1*size/2, y+i>>1*size/2, depth+1)
			}
			return
		}
	}
	if w.lossless {
		w.coder.bit(contextBypass, 1)
	}
	if depth == deepestUnit {
		w.coder.bit(contextPart, number(!u.split))
	}
	w.modes(x, y, u.split, size)
	if m.hasChroma() {
		w.coder.bit(contextChroma, 0)
	}
	w.transform(x, y, depth, 0, 0, u)
}

// modes writes the modes of the prediction for the luma.
//
// Parameters:
//   - x, y: the position of the block in the square.
//   - split: the block has four modes.
//   - size: the size of the block.
func (w *treeWriter) modes(x, y int, split bool, size int) {
	count, half := 1, size/2
	if split {
		count = 4
	}
	var modes, short [4]int // The mode, and the position in the list of likely modes.
	for i := range count {
		px, py := x+i&1*half, y+i>>1*half
		left, above := modeAverage, modeAverage
		if w.x+px > 0 {
			left = int(w.tree.at(px-1, py).mode)
		}
		if py > 0 {
			above = int(w.tree.at(px, py-1).mode)
		}
		modes[i] = int(w.tree.at(px, py).mode)
		likely := likelyModes(left, above)
		short[i] = -1
		for k, mode := range likely {
			if mode == modes[i] {
				short[i] = k
			}
		}
		if short[i] < 0 {
			less := 0
			for _, mode := range likely {
				if mode < modes[i] {
					less++
				}
			}
			modes[i] -= less
		}
		w.coder.bit(contextMode, number(short[i] >= 0))
	}
	for i := range count {
		switch short[i] {
		case -1:
			w.coder.plain(uint32(modes[i]), 5)
		case 0:
			w.coder.plain(0, 1)
		default:
			w.coder.plain(uint32(short[i]+1), 2)
		}
	}
}

// transform writes the flags and the coefficients of a block.
//
// Parameters:
//   - x, y: the position of the block in the square.
//   - depth: the depth of the block.
//   - below: the difference between this depth and the depth of the coding unit.
//   - parent: the blocks with coefficients at the depth above.
//   - main: the decisions for the coding unit.
func (w *treeWriter) transform(x, y, depth, below int, parent filled, main *unit) {
	u := w.tree.at(x, y)
	split := int(main.treeDepth) > depth
	present := parent
	planes := len(w.image.source)
	if depth < deepest {
		present = 0
		for plane := 1; plane < planes; plane++ {
			if below == 0 || parent.has(0, plane) {
				has := u.filled.has(depth, plane)
				w.coder.bit(contextFlag+2+below, number(has))
				if has {
					present.set(0, plane)
				}
			}
		}
	}
	if split {
		half := squareSize >> (depth + 1)
		for i := range 4 {
			w.transform(x+i&1*half, y+i>>1*half, depth+1, below+1, present, main)
		}
		return
	}
	context := contextFlag
	if below == 0 {
		context++
	}
	w.coder.bit(context, number(u.filled.has(depth, 0)))
	log2 := 6 - depth
	if u.filled.has(depth, 0) {
		w.coder.coefficients(w.tree.levels[0][place(x, y):][:1<<(2*log2)], log2, 0, scanOrder(int(u.mode), depth))
	}
	// The chroma for four small blocks comes after the last one.
	if depth == deepest {
		if x&4 == 0 || y&4 == 0 {
			return
		}
		x, y = x-4, y-4
		log2++
	}
	for plane := 1; plane < planes; plane++ {
		if present.has(0, plane) {
			values := w.tree.levels[plane][place(x, y)>>2:][:1<<(2*log2-2)]
			w.coder.coefficients(values, log2-1, 1, scanOrder(int(w.tree.at(x, y).mode), depth))
		}
	}
}

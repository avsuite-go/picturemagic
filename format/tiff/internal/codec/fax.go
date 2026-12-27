// Copyright (c) 1988-1997 Sam Leffler
// Copyright (c) 1991-1997 Silicon Graphics, Inc.
// The libtiff notice is in the file NOTICE.
// Copyright 2026 The PictureMagic authors
//
// Licensed under the ImageMagick License (the "License"); you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	https://imagemagick.org/license/
//
// Unless required by applicable law or agreed to in writing, software distributed under the License is distributed on an
// "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied. See the License for the specific
// language governing permissions and limitations under the License.

// Changed: ported to Go from tif_fax3.c and tif_fax3.h in libtiff 4.5.1.

package codec

import (
	"bytes"
	"encoding/binary"
	"math/bits"
)

// faxReader reads the rows of the facsimile methods. A row is a list of runs. The first run is white, and the colors change after
// each run.
type faxReader struct {
	tables *faxTables
	src    []byte
	in     int
	acc    uint32 // The next bits, in the high part.
	have   int    // The number of bits in acc. After the end of the data, it includes zeros that are not in the file.

	width   int
	runs    []int // The runs of the current row.
	before  []int // The runs of the previous row.
	longest int   // The highest number of runs in a row.
	x       int   // The position in the row.
	pending int   // The length of the parts of the current run.
	eol     bool  // The reader found the start of a mark for the end of a row.
}

// bitsOrEnd makes sure that there are some bits. It returns false at the end of the data.
//
// Parameters:
//   - n: the number of bits. Zeros replace the missing bits if there is one bit or more.
func (r *faxReader) bitsOrEnd(n int) bool {
	for r.have < n {
		if r.in >= len(r.src) {
			if r.have == 0 {
				return false
			}
			r.have = n
			break
		}
		r.acc |= uint32(r.src[r.in]) << (24 - r.have)
		r.in++
		r.have += 8
	}
	return true
}

// skip removes bits.
func (r *faxReader) skip(n int) {
	r.acc <<= n
	r.have -= n
}

// add adds a run to the row. It returns an error if the row has too many runs.
//
// Parameters:
//   - n: the length of the last part of the run.
func (r *faxReader) add(n int) error {
	if len(r.runs) >= r.longest {
		return corrupt("a row with too many runs")
	}
	r.runs = append(r.runs, r.pending+n)
	r.x += n
	r.pending = 0
	return nil
}

// run reads the codes of one run. The result is [faxRun] if this is correct. The result [faxPart] is for the end of the data.
//
// Parameters:
//   - color: 0 for white, or 1 for black.
func (r *faxReader) run(color int) (faxKind, error) {
	table, width := r.tables.runs[color], faxWhiteBits+color
	for {
		if !r.bitsOrEnd(width) {
			return faxPart, nil
		}
		e := table[r.acc>>(32-width)]
		r.skip(int(e.width))
		switch e.kind {
		case faxPart:
			r.x += int(e.value)
			r.pending += int(e.value)
		case faxRun:
			return faxRun, r.add(int(e.value))
		default:
			return e.kind, nil
		}
	}
}

// start prepares a row.
func (r *faxReader) start() {
	r.before, r.runs = r.runs, r.before[:0]
	r.x, r.pending = 0, 0
}

// finish changes the last runs, thus the row has the correct length.
func (r *faxReader) finish() error {
	if r.pending != 0 {
		if err := r.add(0); err != nil {
			return err
		}
	}
	for r.x > r.width && len(r.runs) > 0 {
		r.x -= r.runs[len(r.runs)-1]
		r.runs = r.runs[:len(r.runs)-1]
	}
	if r.x == r.width {
		return nil
	}
	r.x = max(r.x, 0)
	if len(r.runs)%2 != 0 {
		if err := r.add(0); err != nil {
			return err
		}
	}
	return r.add(r.width - r.x)
}

// row reads a row that does not use the previous row. The first result is false at the end of the data.
func (r *faxReader) row() (bool, error) {
	more := true
	for color := 0; ; color ^= 1 {
		kind, err := r.run(color)
		if err != nil {
			return false, err
		}
		if kind != faxRun {
			more, r.eol = kind != faxPart, kind == faxEOL
			break
		}
		if r.x >= r.width {
			break
		}
		// Two empty runs have no function.
		if n := len(r.runs); color == 1 && r.runs[n-1] == 0 && r.runs[n-2] == 0 {
			r.runs = r.runs[:n-2]
		}
	}
	return more, r.finish()
}

// faxChanges finds the positions in the previous row where the color changes.
type faxChanges struct {
	runs     []int
	i        int // The number of runs before position.
	position int
	width    int
}

// next goes to the next change.
func (c *faxChanges) next() {
	if c.i < len(c.runs) {
		c.position += c.runs[c.i]
	}
	c.i++
}

// previous goes back one change.
func (c *faxChanges) previous() {
	c.i--
	if c.i < len(c.runs) {
		c.position -= c.runs[c.i]
	}
}

// after goes to the next change with the opposite color after a position.
func (c *faxChanges) after(x int) {
	for c.position <= x && c.position < c.width {
		c.next()
		c.next()
	}
}

// rowFromPrevious reads a row that uses the previous row. The first result is false at the end of the data.
func (r *faxReader) rowFromPrevious() (bool, error) {
	change := faxChanges{runs: r.before, width: r.width}
	change.next()
	for r.x < r.width {
		if !r.bitsOrEnd(faxModeBits) {
			return false, r.finish()
		}
		e := r.tables.mode[r.acc>>(32-faxModeBits)]
		r.skip(int(e.width))
		if len(r.runs) > 0 && e.kind != faxHorizontal {
			change.after(r.x)
		}
		switch e.kind {
		case faxPass:
			change.next()
			r.pending += change.position - r.x
			r.x = change.position
			change.next()
		case faxHorizontal:
			for range 2 {
				kind, err := r.run(len(r.runs) % 2)
				if err != nil {
					return false, err
				}
				if kind != faxRun {
					return kind != faxPart, r.finish()
				}
			}
			change.after(r.x)
		case faxVertical:
			if change.position+int(e.value) < r.x {
				return true, r.finish()
			}
			if err := r.add(change.position - r.x + int(e.value)); err != nil {
				return false, err
			}
			if e.value >= 0 {
				change.next()
			} else {
				change.previous()
			}
		case faxEOL:
			r.runs = append(r.runs, r.width-r.x)
			if !r.bitsOrEnd(4) {
				return false, r.finish()
			}
			r.skip(4)
			r.eol = true
			return true, r.finish()
		case faxExtension:
			r.runs = append(r.runs, r.width-r.x)
			return true, r.finish()
		default:
			return true, r.finish()
		}
	}
	if r.pending != 0 {
		if r.pending+r.x < r.width {
			if !r.bitsOrEnd(1) {
				return false, r.finish()
			}
			if r.acc>>31 == 0 { // A row must end with a vertical code.
				return true, r.finish()
			}
			r.skip(1)
		}
		if err := r.add(0); err != nil {
			return false, err
		}
	}
	return true, r.finish()
}

// sync goes to the end of the next mark for the end of a row. It returns false at the end of the data.
func (r *faxReader) sync() bool {
	for !r.eol {
		if !r.bitsOrEnd(11) {
			return false
		}
		if r.acc>>21 == 0 {
			break
		}
		r.skip(1)
	}
	for {
		if !r.bitsOrEnd(8) {
			return false
		}
		if r.acc>>24 != 0 {
			break
		}
		r.skip(8)
	}
	r.skip(bits.LeadingZeros32(r.acc) + 1)
	r.eol = false
	return true
}

// paint sets the bits of the black runs. It also limits the runs to the width of the row.
//
// Parameters:
//   - dst: the row. Its bytes must be 0.
func (r *faxReader) paint(dst []byte) {
	x := 0
	for i, n := range r.runs {
		n = min(n, r.width-x)
		r.runs[i] = n
		if i%2 != 0 {
			setBits(dst, x, x+n)
		}
		x += n
	}
}

// setBits sets the bits from start to end. The first bit is the highest one of the first byte.
func setBits(dst []byte, start, end int) {
	if start >= end {
		return
	}
	first, last := start/8, (end-1)/8
	head, tail := byte(0xff)>>(start%8), byte(0xff)<<(7-(end-1)%8)
	if first == last {
		dst[first] |= head & tail
		return
	}
	dst[first] |= head
	for i := range dst[first+1 : last] {
		dst[first+1+i] = 0xff
	}
	dst[last] |= tail
}

// decodeFax reads the facsimile methods. In the result, black is 1.
func decodeFax(b *Block, dst, src []byte) error {
	if b.Bits != 1 || b.Samples != 1 {
		return corrupt("a facsimile with more than one bit in a pixel")
	}
	if b.Reversed {
		src = reverse(src)
	}
	r := &faxReader{tables: getFaxTables(), src: src, width: b.Width, runs: []int{b.Width}, longest: (b.Width + 32) &^ 31}
	if b.Method == Fax4 || b.Method == Fax3 && b.TwoRows {
		r.longest *= 2
	}
	for first := true; len(dst) >= b.RowBytes; first = false {
		more, err := r.next(b)
		if err != nil {
			return err
		}
		r.paint(dst)
		dst = dst[b.RowBytes:]
		switch {
		case b.Method == Fax4 && (r.eol || !more):
			if first {
				return errShort
			}
			return nil // The other rows stay white.
		case !more:
			return errShort
		}
	}
	return nil
}

// next reads one row. The first result is false at the end of the data.
func (r *faxReader) next(b *Block) (bool, error) {
	r.start()
	switch b.Method {
	case Fax4:
		return r.rowFromPrevious()
	case Fax3:
		if !r.sync() {
			return false, r.finish()
		}
		if b.TwoRows {
			if !r.bitsOrEnd(1) {
				return false, r.finish()
			}
			alone := r.acc>>31 != 0
			r.skip(1)
			if !alone {
				return r.rowFromPrevious()
			}
		}
		return r.row()
	}
	more, err := r.row()
	if b.Method == RLE {
		r.skip(r.have % 8)
	} else {
		// The C program is not correct here if it has an odd number of bytes in its buffer.
		rest := (r.have - 8*r.in) & 15
		if rest > r.have {
			rest = r.have
			r.in++
		}
		r.skip(rest)
	}
	return more, err
}

// faxWriter writes rows of the facsimile methods.
type faxWriter struct {
	bitWriter
	width int
}

// code writes one code.
func (w *faxWriter) code(c faxCode) { w.put(uint32(c.code), int(c.length)) }

// run writes the codes for one run.
//
// Parameters:
//   - n: the length.
//   - color: 0 for white, or 1 for black.
func (w *faxWriter) run(n, color int) {
	codes := &faxRuns[color]
	const longest = 2560
	for ; n >= longest+64; n -= longest {
		w.code(codes[63+longest/64])
	}
	if n >= 64 {
		w.code(codes[63+n/64])
		n %= 64
	}
	w.code(codes[n])
}

// pixel returns the color at a position, which is 0 for white.
func pixel(row []byte, x int) int { return int(row[x/8]>>(7-x%8)) & 1 }

// findChange returns the first position from x where the color is different, or the width of the row.
//
// Parameters:
//   - row: the row.
//   - x: the first position.
//   - color: the color of the run.
func (w *faxWriter) findChange(row []byte, x, color int) int {
	invert := -uint64(color)
	for x < w.width {
		var group uint64
		if i := x / 8; i+8 <= len(row) {
			group = binary.BigEndian.Uint64(row[i:])
		} else {
			var last [8]byte
			copy(last[:], row[i:])
			group = binary.BigEndian.Uint64(last[:])
		}
		// The bits are 1 where the color is different.
		if group = (group ^ invert) << (x % 8); group != 0 {
			return min(x+bits.LeadingZeros64(group), w.width)
		}
		x += 64 - x%8
	}
	return w.width
}

// row writes a row that does not use the previous row.
func (w *faxWriter) row(row []byte) {
	for x, color := 0, 0; ; color ^= 1 {
		end := w.findChange(row, x, color)
		w.run(end-x, color)
		if x = end; x >= w.width {
			return
		}
	}
}

// rowFromPrevious writes a row that uses the previous row.
//
// Parameters:
//   - row: the row.
//   - before: the previous row.
func (w *faxWriter) rowFromPrevious(row, before []byte) {
	color := 0 // The color at x. It is white before the first pixel.
	x := 0
	change, old := w.findChange(row, 0, 0), w.findChange(before, 0, 0)
	for {
		// The next change after old, which is the end of a run in the previous row.
		oldEnd := w.width
		if old < w.width {
			oldEnd = w.findChange(before, old, pixel(before, old))
		}
		switch distance := change - old; {
		case oldEnd < change:
			w.code(faxPassCode)
			x = oldEnd
		case distance < -3 || distance > 3:
			end := w.width
			if change < w.width {
				end = w.findChange(row, change, pixel(row, change))
			}
			w.code(faxHorizontalCode)
			w.run(change-x, color)
			w.run(end-change, color^1)
			x = end
		default:
			w.code(faxVerticalCodes[distance+3])
			x = change
			color ^= 1
		}
		if x >= w.width {
			return
		}
		color = pixel(row, x)
		change = w.findChange(row, x, color)
		old = w.findChange(before, w.findChange(before, x, color^1), color)
	}
}

// encodeFax writes the methods Fax3 and Fax4. In src, black is 1.
func encodeFax(b *Block, dst *bytes.Buffer, src []byte) error {
	w := faxWriter{width: b.Width}
	before := make([]byte, b.RowBytes)
	for ; len(src) >= b.RowBytes; src = src[b.RowBytes:] {
		row := src[:b.RowBytes]
		if b.Method == Fax4 {
			w.rowFromPrevious(row, before)
			before = row
			continue
		}
		if b.FillToByte {
			w.align(4)
		}
		w.code(faxEOLCode)
		w.row(row)
	}
	if b.Method == Fax4 {
		w.code(faxEOLCode)
		w.code(faxEOLCode)
	}
	w.align(8)
	dst.Write(w.out)
	return nil
}

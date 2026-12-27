// Copyright 1999 ImageMagick Studio LLC, a non-profit organization dedicated to making software imaging solutions freely
// available.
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

// Changed: ported to Go from coders/png.c in ImageMagick 7.1.2-39.

package png

import (
	"compress/flate"
	"encoding/binary"
	"hash/adler32"
	"io"
	"runtime"
	"sync"
)

// The writer divides the rows into segments. Different processors compress them at the same time, and each segment continues the
// data of the segment before it. Thus the result does not depend on the number of processors.
const (
	segmentSize = 1 << 20 // The approximate number of bytes in a segment before the compression.
	windowSize  = 1 << 15 // The number of earlier bytes that the compression can use.
	partSize    = 1 << 15 // The number of bytes in a chunk IDAT.
)

// rowWriter compresses the rows of a file.
type rowWriter struct {
	*header
	level    int
	adaptive bool          // Use the best filter for each row. If not, the rows have no filter.
	packer   func() packer // Returns a function for one goroutine.
}

// packer is a function that writes the samples of a row in the order of the file, without a filter.
//
// Parameters:
//   - dst: the result.
//   - p: the pass.
//   - y: the number of the row in the pass.
type packer func(dst []byte, p pass, y int)

// segment is a group of rows in one pass.
type segment struct {
	pass     pass
	from, to int
	size     int    // The number of bytes of a row without the filter.
	before   []byte // The filtered bytes before the segment, which the compression can use.
	filtered []byte
	packed   []byte
}

// segments divides the rows of all passes.
func (r *rowWriter) segments() (list []*segment) {
	for _, p := range r.passes() {
		columns, rows := p.size(r.width, r.height)
		if columns == 0 {
			continue
		}
		size := r.rowSize(columns)
		count := max(1, segmentSize/(size+1))
		for y := 0; y < rows; y += count {
			list = append(list, &segment{pass: p, from: y, to: min(y+count, rows), size: size})
		}
	}
	return list
}

// write writes all rows as chunks IDAT.
func (r *rowWriter) write(w io.Writer) error {
	out := &partWriter{w: w}
	if err := r.compress(out); err != nil {
		return err
	}
	return out.close()
}

// compress writes all rows as data in the format of zlib.
func (r *rowWriter) compress(out io.Writer) error {
	out.Write([]byte{0x78, 0x9c}) // The header: a window with 32768 bytes. The other calls also give an error of the destination.
	list, checksum := r.segments(), adler32.New()
	workers := runtime.GOMAXPROCS(0)
	var window []byte
	for start := 0; start < len(list); start += workers {
		group := list[start:min(start+workers, len(list))]
		inParallel(group, func(_ int, s *segment) { r.filterRows(s) })
		for _, s := range group {
			checksum.Write(s.filtered)
			s.before, window = window, tail(window, s.filtered)
		}
		inParallel(group, func(i int, s *segment) { s.compress(r.level, start+i == len(list)-1) })
		for _, s := range group {
			if _, err := out.Write(s.packed); err != nil {
				return err
			}
			*s = segment{} // The next segments can use the memory.
		}
	}
	_, err := out.Write(checksum.Sum(nil))
	return err
}

// inParallel calls a function for all segments at the same time.
//
// Parameters:
//   - list: the segments.
//   - work: the function. Its parameters are the number of a segment in the list and the segment.
func inParallel(list []*segment, work func(i int, s *segment)) {
	var group sync.WaitGroup
	for i, s := range list {
		group.Go(func() { work(i, s) })
	}
	group.Wait()
}

// tail returns the last bytes of two slices together, which the compression of the next segment can use.
func tail(first, second []byte) []byte {
	if len(second) >= windowSize {
		return second[len(second)-windowSize:]
	}
	all := append(append([]byte(nil), first...), second...)
	return all[max(0, len(all)-windowSize):]
}

// filterRows makes the filtered rows of a segment.
func (r *rowWriter) filterRows(s *segment) {
	pack, row, up := r.packer(), make([]byte, s.size), make([]byte, s.size)
	if s.from > 0 {
		pack(up, s.pass, s.from-1)
	}
	s.filtered = make([]byte, (s.to-s.from)*(s.size+1))
	c := chooser{adaptive: r.adaptive, step: r.step(), other: make([]byte, s.size), useLeft: r.width > 1, useUp: r.height > 1}
	for y, dst := s.from, s.filtered; y < s.to; y, dst = y+1, dst[s.size+1:] {
		pack(row, s.pass, y)
		c.write(dst[:s.size+1], row, up)
		row, up = up, row
	}
}

// compress compresses the filtered rows.
//
// Parameters:
//   - level: the compression level.
//   - last: tells that no segment comes after it.
func (s *segment) compress(level int, last bool) {
	var b appender
	w, _ := flate.NewWriterDict(&b, level, s.before) // The level is always correct, and the memory has no write errors.
	w.Write(s.filtered)
	if last {
		w.Close()
	} else {
		w.Flush()
	}
	s.packed = b
}

// appender is a slice that is a writer.
type appender []byte

// Write adds the bytes to the slice.
func (a *appender) Write(data []byte) (int, error) {
	*a = append(*a, data...)
	return len(data), nil
}

// chooser filters rows with the best filter, or does not filter them.
type chooser struct {
	adaptive bool
	step     int    // The number of bytes from a pixel to the next pixel.
	useLeft  bool   // The image has more than one column.
	useUp    bool   // The image has more than one row.
	other    []byte // Memory for a filtered row.
}

// write writes a filtered row. The first byte of dst is the filter.
//
// Parameters:
//   - dst: the result. It has one byte more than the row.
//   - row, up: the row and the row above it.
func (c *chooser) write(dst, row, up []byte) {
	dst[0] = filterNone
	copy(dst[1:], row)
	if !c.adaptive {
		return
	}
	// The filter with the smallest sum of the absolute differences is usually the best.
	best := 0
	for i := range row {
		best += magnitude(row[i])
	}
	for filter := byte(filterSub); filter < filterCount; filter++ {
		if filter != filterUp && !c.useLeft || filter != filterSub && !c.useUp {
			continue
		}
		filterRow(filter, c.other, row, up, c.step)
		sum := 0
		for start := 0; start < len(row) && sum < best; start += 256 {
			for _, v := range c.other[start:min(start+256, len(row))] {
				sum += magnitude(v)
			}
		}
		if sum < best {
			best, dst[0] = sum, filter
			copy(dst[1:], c.other)
		}
	}
}

// magnitude returns the absolute value of a difference that is stored in a byte.
func magnitude(v byte) int {
	d := int(int8(v))
	return max(d, -d)
}

// partWriter writes data as chunks IDAT with the same size.
type partWriter struct {
	w       io.Writer
	pending []byte
	err     error
}

// Write adds data and writes the chunks that are full. It keeps the first error.
func (p *partWriter) Write(data []byte) (int, error) {
	p.pending = append(p.pending, data...)
	for len(p.pending) >= partSize && p.err == nil {
		p.err = writeChunk(p.w, "IDAT", p.pending[:partSize])
		p.pending = append(p.pending[:0], p.pending[partSize:]...)
	}
	return len(data), p.err
}

// close writes the last chunk.
func (p *partWriter) close() error {
	if p.err == nil && len(p.pending) > 0 {
		p.err = writeChunk(p.w, "IDAT", p.pending)
	}
	return p.err
}

// put16 returns integers with 16 bits as bytes.
func put16(values ...uint16) (data []byte) {
	for _, v := range values {
		data = binary.BigEndian.AppendUint16(data, v)
	}
	return data
}

// put32 returns integers with 32 bits as bytes.
func put32(values ...uint32) (data []byte) {
	for _, v := range values {
		data = binary.BigEndian.AppendUint32(data, v)
	}
	return data
}

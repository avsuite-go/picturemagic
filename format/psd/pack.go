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

// Changed: ported to Go from coders/psd.c in ImageMagick 7.1.2-39.

package psd

import (
	"bytes"

	"github.com/klauspost/compress/zlib"

	"github.com/avsuite-go/picturemagic/format/internal/indexed"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/internal/samples"
	"github.com/avsuite-go/picturemagic/raster"
)

// numbers is the component for the numbers of the palette colors.
const numbers = samples.Component(raster.Index)

// packed has the samples of one channel for a file.
type packed struct {
	method int
	sizes  []int // The number of bytes of each row, only for RLE.
	data   []byte
}

// components returns the channels of an image in the order of the file.
//
// Parameters:
//   - m: the image.
func (d *document) components(m *raster.Image) []samples.Component {
	var list []samples.Component
	switch d.mode {
	case modeIndexed:
		list = append(list, numbers)
	case modeBitmap, modeGray:
		list = append(list, samples.Gray)
	default:
		list = append(list, samples.Red, samples.Green, samples.Blue)
		if d.mode == modeCMYK {
			list = append(list, samples.Black)
		}
	}
	if m.Has(raster.Alpha) {
		list = append(list, samples.Alpha)
	}
	return list
}

// newRowWriter returns a function that changes a row of one component to bytes. Each goroutine needs its own function.
//
// Parameters:
//   - m: the image.
//   - c: the component.
func (d *document) newRowWriter(m *raster.Image, c samples.Component) func(dst []byte, y int) {
	if c == numbers {
		return func(dst []byte, y int) { indexed.Numbers(dst, m, y) }
	}
	e := samples.Encoding{Layout: samples.Layout{Depth: d.depth}}
	pack, values := e.Packer(), make([]float32, m.Width())
	return func(dst []byte, y int) {
		e.Gather(values, m, y, c, 1)
		if d.mode == modeCMYK && c <= samples.Black {
			invert(values)
		}
		pack(dst, values)
		if d.mode == modeBitmap {
			for i := range dst {
				dst[i] = ^dst[i]
			}
		}
	}
}

// pack returns the samples of one component for a file.
//
// Parameters:
//   - m: the image.
//   - c: the component.
//   - method: the compression, but not [compressZipDelta].
//   - level: the level of the compression ZIP.
func (d *document) pack(m *raster.Image, c samples.Component, method, level int) (packed, error) {
	size, height := rowSize(m.Width(), d.depth), m.Height()
	p := packed{method: method}
	switch method {
	case compressRLE:
		p.sizes = make([]int, height)
		// Each task has some rows, because the position of a row depends on the sizes of all rows before it.
		const rows = 32
		parts := make([][]byte, (height+rows-1)/rows)
		parallel.Tasks(len(parts), func(i int) {
			write, row := d.newRowWriter(m, c), make([]byte, size)
			for y := i * rows; y < min((i+1)*rows, height); y++ {
				write(row, y)
				before := len(parts[i])
				parts[i] = packBits(parts[i], row)
				p.sizes[y] = len(parts[i]) - before
			}
		})
		p.data = bytes.Join(parts, nil)
	case compressZip:
		var buffer bytes.Buffer
		z, err := zlib.NewWriterLevel(&buffer, level)
		if err != nil {
			return p, err
		}
		write, row := d.newRowWriter(m, c), make([]byte, size)
		for y := range height {
			write(row, y)
			if _, err := z.Write(row); err != nil {
				return p, err
			}
		}
		if err := z.Close(); err != nil {
			return p, err
		}
		p.data = buffer.Bytes()
	default:
		p.data = make([]byte, size*height)
		parallel.Rows(height, func(y, end int) {
			for write := d.newRowWriter(m, c); y < end; y++ {
				write(p.data[y*size:][:size], y)
			}
		})
	}
	return p, nil
}

// packBits adds a row with the compression RLE. The result is the same as that of ImageMagick, which adds an end mark to each row.
//
// Parameters:
//   - dst: the function adds the bytes to this slice.
//   - row: the row.
func packBits(dst, row []byte) []byte {
	const (
		longest = 127
		endMark = 128
	)
	isRun := func(p []byte) bool { return p[0] == p[1] && p[1] == p[2] }
	for len(row) > 0 {
		n := 1
		if len(row) >= 3 && isRun(row) {
			for n = 3; n < min(len(row), longest) && row[n] == row[0]; {
				n++
			}
			dst = append(dst, byte(257-n), row[0])
			row = row[n:]
			continue
		}
		if len(row) <= 3 {
			n = len(row)
		} else {
			for n < min(len(row)-3, longest) && !isRun(row[n:]) {
				n++
			}
		}
		dst = append(append(dst, byte(n-1)), row[:n]...)
		row = row[n:]
	}
	return append(dst, endMark)
}

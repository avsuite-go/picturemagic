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
	"encoding/binary"
	"errors"
	"io"

	"github.com/klauspost/compress/zlib" // It reads twice as fast as the standard library.

	"github.com/avsuite-go/picturemagic/internal/samples"
	"github.com/avsuite-go/picturemagic/raster"
)

// plane has the samples of one channel in a file.
type plane struct {
	rowSize int
	data    []byte // The rows without compression, if packed is nil.
	packed  [][]byte
}

// sampleSize returns the number of bytes for a sample with more than one bit.
//
// Parameters:
//   - depth: the number of bits.
func sampleSize(depth int) int { return (depth + 7) / 8 }

// rowSize returns the number of bytes in a row.
//
// Parameters:
//   - width: the number of pixels.
//   - depth: the number of bits of a sample.
func rowSize(width, depth int) int { return samples.Layout{Depth: depth}.RowSize(width) }

// readRowSizes reads the table with the number of compressed bytes of each row.
//
// Parameters:
//   - count: the number of rows.
func (r *reader) readRowSizes(count int) []int {
	read, size := r.uint16, 2
	if r.large {
		read, size = r.uint32, 4
	}
	if count > (len(r.data)-r.at)/size {
		r.short = true
		return nil
	}
	sizes := make([]int, count)
	for i := range sizes {
		sizes[i] = read()
	}
	return sizes
}

// readPlane reads a channel. It removes the compression ZIP, but not RLE.
//
// Parameters:
//   - width, height: the number of samples in a row, and the number of rows.
//   - depth: the number of bits of a sample.
//   - method: the compression.
//   - size: the number of bytes in the file. It is only for ZIP.
func (r *reader) readPlane(width, height, depth, method, size int) (*plane, error) {
	p := &plane{rowSize: rowSize(width, depth)}
	switch method {
	case compressNone:
		if height > (len(r.data)-r.at)/p.rowSize {
			return nil, corrupt("the samples")
		}
		p.data = r.next(height * p.rowSize)
	case compressRLE:
		return p, r.readPacked(p, r.readRowSizes(height))
	case compressZip, compressZipDelta:
		packed := r.next(size)
		// The compression can make the data at most 1032 times smaller. A larger factor is an attack.
		if packed == nil || height*p.rowSize/1032 > len(packed) {
			return nil, corrupt("the size of a channel")
		}
		p.data = make([]byte, height*p.rowSize)
		if err := inflate(p.data, packed); err != nil {
			return nil, err
		}
		if method == compressZipDelta {
			for y := range height {
				p.addDifferences(p.data[y*p.rowSize:(y+1)*p.rowSize], width, sampleSize(depth))
			}
		}
	default:
		return nil, corrupt("the compression")
	}
	return p, nil
}

// readPacked finds the rows of a channel with RLE compression.
//
// Parameters:
//   - p: receives the rows.
//   - sizes: the number of bytes of each row.
func (r *reader) readPacked(p *plane, sizes []int) error {
	if r.short {
		return corrupt("the sizes of the rows")
	}
	p.packed = make([][]byte, len(sizes))
	for y, size := range sizes {
		if size > 2*p.rowSize+1 {
			return corrupt("the size of a row")
		}
		if p.packed[y] = r.next(size); r.short {
			return corrupt("the samples")
		}
	}
	return nil
}

// inflate removes the compression ZIP. If there are not sufficient data, the last bytes of the result do not change.
//
// Parameters:
//   - dst: the result.
//   - src: the compressed bytes.
func inflate(dst, src []byte) error {
	z, err := zlib.NewReader(bytes.NewReader(src))
	if err != nil {
		return corrupt("the compressed samples")
	}
	defer z.Close()
	for len(dst) > 0 {
		n, err := z.Read(dst)
		dst = dst[n:]
		if errors.Is(err, io.EOF) || len(dst) == 0 {
			return nil
		}
		if err != nil {
			return corrupt("the compressed samples")
		}
	}
	return nil
}

// addDifferences changes the differences between adjacent samples to the samples.
//
// Parameters:
//   - row: the bytes of the row. For samples with 32 bits, the file has all high bytes first, and then the other bytes.
//   - width: the number of samples.
//   - size: the number of bytes of a sample.
func (p *plane) addDifferences(row []byte, width, size int) {
	if size == 2 {
		last := uint16(0)
		for ; len(row) >= 2; row = row[2:] {
			last += binary.BigEndian.Uint16(row)
			binary.BigEndian.PutUint16(row, last)
		}
		return
	}
	last := byte(0)
	for i, v := range row {
		last += v
		row[i] = last
	}
	if size == 4 {
		parts := append([]byte(nil), row...)
		for x := range width {
			for i := range 4 {
				row[4*x+i] = parts[i*width+x]
			}
		}
	}
}

// row returns the bytes of a row without compression. The second result is false if the row is damaged.
//
// Parameters:
//   - y: the number of the row.
//   - buffer: memory for one row.
func (p *plane) row(y int, buffer []byte) ([]byte, bool) {
	if p.packed == nil {
		return p.data[y*p.rowSize:][:p.rowSize], true
	}
	return buffer, unpackBits(buffer, p.packed[y])
}

// unpackBits removes the compression RLE. The result is false if there are not sufficient data. Data after the end of the row have no
// effect.
//
// Parameters:
//   - dst: the row.
//   - src: the compressed bytes.
func unpackBits(dst, src []byte) bool {
	for len(dst) > 0 && len(src) > 1 {
		count := int(src[0])
		src = src[1:]
		switch {
		case count < 128: // Copy the next bytes.
			n := copy(dst, src[:min(count+1, len(src))])
			dst, src = dst[n:], src[n:]
		case count > 128: // Repeat the next byte.
			run := dst[:min(257-count, len(dst))]
			for i := range run {
				run[i] = src[0]
			}
			dst, src = dst[len(run):], src[1:]
		}
	}
	return len(dst) == 0
}

// expandBits changes samples with one bit to samples with 8 bits. The bit 0 is white.
//
// Parameters:
//   - dst: the result, with one byte for each sample.
//   - src: the row of the file.
func expandBits(dst, src []byte) {
	for x := range dst {
		dst[x] = src[x/8]>>(7-x%8)&1 - 1
	}
}

// newUnpacker returns the function that changes the bytes of a row to samples.
//
// Parameters:
//   - width: the number of samples in a row.
//   - depth: the number of bits of a sample.
func newUnpacker(width, depth int) func(dst []float32, src []byte) {
	if depth == 1 {
		unpack := raster.Layout{Depth: 8}.Unpacker()
		return func(dst []float32, src []byte) {
			row := make([]byte, width)
			expandBits(row, src)
			unpack(dst, row)
		}
	}
	return raster.Layout{Depth: depth, Float: depth == 32}.Unpacker()
}

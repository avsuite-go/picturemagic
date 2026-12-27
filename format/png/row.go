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

import "encoding/binary"

// The functions in this file operate on rows of bytes. The reader and the writer both use them.

// pass is one of the images with less resolution in an interlaced file.
type pass struct{ x, y, stepX, stepY int }

// adam7 has the passes of an interlaced file, and whole has the only pass of a usual file.
var (
	adam7 = []pass{{0, 0, 8, 8}, {4, 0, 8, 8}, {0, 4, 4, 8}, {2, 0, 4, 4}, {0, 2, 2, 4}, {1, 0, 2, 2}, {0, 1, 1, 2}}
	whole = []pass{{0, 0, 1, 1}}
)

// size returns the number of columns and rows of a pass.
//
// Parameters:
//   - width, height: the size of the image.
func (p pass) size(width, height int) (columns, rows int) {
	return (width - p.x + p.stepX - 1) / p.stepX, (height - p.y + p.stepY - 1) / p.stepY
}

// These are the filters. A filter changes a row to the differences from adjacent bytes, because these are easier to compress.
const (
	filterNone = iota
	filterSub
	filterUp
	filterAverage
	filterPaeth
	filterCount
)

// paeth returns the byte that is nearest to left + up - corner.
func paeth(left, up, corner byte) byte {
	a, b, c := int(left), int(up), int(corner)
	da, db := b-c, a-c // The distances to left and to up. Their sum is the distance to the corner.
	dc := da + db
	da, db, dc = max(da, -da), max(db, -db), max(dc, -dc)
	switch {
	case da <= db && da <= dc:
		return left
	case db <= dc:
		return up
	default:
		return corner
	}
}

// unfilter changes a filtered row to the initial bytes. It returns false if the filter is not known.
//
// Parameters:
//   - filter: the filter.
//   - row: the row, which the function changes.
//   - up: the row above it. It has the same size.
//   - step: the number of bytes from a pixel to the next pixel.
func unfilter(filter byte, row, up []byte, step int) bool {
	up = up[:len(row)]
	step = min(step, len(row))
	switch filter {
	case filterNone:
	case filterSub:
		for i := step; i < len(row); i++ {
			row[i] += row[i-step]
		}
	case filterUp:
		for i, v := range up {
			row[i] += v
		}
	case filterAverage:
		for i := range step {
			row[i] += up[i] / 2
		}
		for i := step; i < len(row); i++ {
			row[i] += byte((int(row[i-step]) + int(up[i])) / 2)
		}
	case filterPaeth:
		for i := range step {
			row[i] += up[i]
		}
		for i := step; i < len(row); i++ {
			row[i] += paeth(row[i-step], up[i], up[i-step])
		}
	default:
		return false
	}
	return true
}

// filterRow writes the filtered bytes of a row.
//
// Parameters:
//   - filter: the filter.
//   - dst: the result. It has the same size as the row.
//   - row, up: the row and the row above it.
//   - step: the number of bytes from a pixel to the next pixel.
func filterRow(filter byte, dst, row, up []byte, step int) {
	dst, up = dst[:len(row)], up[:len(row)]
	step = min(step, len(row))
	switch filter {
	case filterNone:
		copy(dst, row)
	case filterSub:
		copy(dst, row[:step])
		for i := step; i < len(row); i++ {
			dst[i] = row[i] - row[i-step]
		}
	case filterUp:
		for i, v := range row {
			dst[i] = v - up[i]
		}
	case filterAverage:
		for i := range step {
			dst[i] = row[i] - up[i]/2
		}
		for i := step; i < len(row); i++ {
			dst[i] = row[i] - byte((int(row[i-step])+int(up[i]))/2)
		}
	case filterPaeth:
		for i := range step {
			dst[i] = row[i] - up[i]
		}
		for i := step; i < len(row); i++ {
			dst[i] = row[i] - paeth(row[i-step], up[i], up[i-step])
		}
	}
}

// expandBits changes samples with less than 8 bits to one byte for each sample.
//
// Parameters:
//   - dst: the result with one element for each sample.
//   - src: the packed samples. The high bits of a byte are the first sample.
//   - depth: the number of bits of a sample: 1, 2 or 4.
func expandBits(dst, src []byte, depth int) {
	mask := byte(1<<depth - 1)
	for i := range dst {
		bit := i * depth
		dst[i] = src[bit/8] >> (8 - depth - bit%8) & mask
	}
}

// packBits is the opposite of [expandBits].
func packBits(dst, src []byte, depth int) {
	clear(dst)
	for i, v := range src {
		bit := i * depth
		dst[bit/8] |= v << (8 - depth - bit%8)
	}
}

// addGreen adds the sample of green to the samples of red and blue.
//
// Parameters:
//   - row: the samples of a row, which change.
//   - step: the number of bytes of a pixel.
//   - depth: the number of bits of a sample, which is 8 or 16.
func addGreen(row []byte, step, depth int) {
	for ; len(row) >= step; row = row[step:] {
		if depth == 8 {
			row[0] += row[1]
			row[2] += row[1]
			continue
		}
		green := binary.BigEndian.Uint16(row[2:])
		binary.BigEndian.PutUint16(row, binary.BigEndian.Uint16(row)+green)
		binary.BigEndian.PutUint16(row[4:], binary.BigEndian.Uint16(row[4:])+green)
	}
}

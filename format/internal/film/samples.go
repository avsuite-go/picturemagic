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

// Changed: ported to Go from coders/dpx.c, coders/cin.c, MagickCore/quantum-import.c and quantum-export.c in ImageMagick 7.1.2-39.

package film

import (
	"encoding/binary"

	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/internal/samples"
	"github.com/avsuite-go/picturemagic/raster"
)

// Rows tells how a file stores the rows of an image.
type Rows struct {
	samples.Encoding
	Components []samples.Component // The components of a pixel in the file.
	// Filled tells that a sample with 10 or 12 bits does not go from one word to the next. A word with 32 bits has three samples with
	// 10 bits, and a word with 16 bits has one sample with 12 bits. The other bits are not in use.
	Filled bool
	// Shared tells that two pixels have the same colors, but a different brightness. The order of the samples is then green, red,
	// blue, and red of the second pixel. The field Components has no effect.
	Shared bool
}

// Stride returns the number of bytes of a row in the file, which is a multiple of the size of a word.
//
// Parameters:
//   - count: the number of samples in the row.
//   - depth: the number of bits of a sample.
//   - filled: the samples with 10, 12 or 16 bits start at a new word if this is necessary.
func Stride(count, depth int, filled bool) int {
	switch {
	case depth == 10 && filled:
		return (count + 2) / 3 * 4
	case depth == 12 && filled, depth == 16 && !filled:
		return 2 * count
	case depth == 64:
		return 8 * count
	}
	return (count*depth + 31) / 32 * 4
}

// Count returns the number of samples of a row.
//
// Parameters:
//   - width: the number of pixels in the row.
func (r *Rows) Count(width int) int {
	if r.Shared {
		return 2 * width
	}
	return len(r.Components) * width
}

// isGray tells if the rows have only the brightness of the pixels.
func (r *Rows) isGray() bool { return !r.Shared && len(r.Components) == 1 }

// order returns the order of the bytes in a word.
func (r *Rows) order() binary.ByteOrder {
	if r.LittleEndian {
		return binary.LittleEndian
	}
	return binary.BigEndian
}

// hasWords tells if the samples are parts of words, and not of bytes. ImageMagick has no words with 12 bits of a pixel with alpha.
func (r *Rows) hasWords() bool {
	hasAlpha := !r.Shared && len(r.Components) == 4
	return !r.Float && (r.Depth == 10 || r.Depth == 12 && !hasAlpha) && (r.Filled || !r.isGray())
}

// shifts returns the positions of three samples with 10 bits in a word. The opposite order is only for gray samples in files that
// start with the high bits.
func (r *Rows) shifts() [3]int {
	if r.isGray() && !r.LittleEndian {
		return [3]int{2, 12, 22}
	}
	return [3]int{22, 12, 2}
}

// size returns the number of bytes that the functions for a row use. It can be different from the size in the file.
//
// Parameters:
//   - count: the number of samples.
func (r *Rows) size(count int) int {
	if r.hasWords() {
		return Stride(count, r.Depth, r.Filled)
	}
	return r.RowSize(count)
}

// Fits tells if the samples fit in the rows of a file.
//
// Parameters:
//   - width: the number of pixels in a row.
//   - stride: the number of bytes of a row.
func (r *Rows) Fits(width, stride int) bool { return r.size(r.Count(width)) <= stride }

// unpacker returns the function that changes the bytes of a row to samples.
func (r *Rows) unpacker() func(dst []float32, src []byte) {
	if !r.hasWords() {
		return r.Unpacker()
	}
	table := make([]float32, 1<<r.Depth)
	for v := range table {
		table[v] = raster.FromRange(uint64(v), raster.DepthMax(r.Depth))
	}
	order, depth := r.order(), r.Depth
	switch {
	case r.Filled && depth == 10:
		shifts := r.shifts()
		return func(dst []float32, src []byte) {
			for i := 0; i < len(dst); i += 3 {
				word := order.Uint32(src[i/3*4:])
				for j := range min(3, len(dst)-i) {
					dst[i+j] = table[word>>shifts[j]&0x3ff]
				}
			}
		}
	case r.Filled:
		return func(dst []float32, src []byte) {
			for i := range dst {
				dst[i] = table[order.Uint16(src[2*i:])>>4]
			}
		}
	}
	return func(dst []float32, src []byte) {
		bits, count := uint64(0), 0 // The bits of the words that are not yet in a sample.
		for i := range dst {
			if count < depth {
				bits |= uint64(order.Uint32(src)) << count
				src, count = src[4:], count+32
			}
			dst[i] = table[bits&(1<<depth-1)]
			bits, count = bits>>depth, count-depth
		}
	}
}

// packer returns the function that changes the samples of a row to bytes. The slice dst must have size bytes for the samples, and all
// of them must be 0.
func (r *Rows) packer() func(dst []byte, src []float32) {
	if !r.hasWords() {
		return r.Packer()
	}
	order, depth, limit := r.order(), r.Depth, raster.DepthMax(r.Depth)
	switch {
	case r.Filled && depth == 10:
		shifts := r.shifts()
		return func(dst []byte, src []float32) {
			for i := 0; i < len(src); i += 3 {
				word := uint32(0)
				for j, v := range src[i:min(i+3, len(src))] {
					word |= uint32(raster.ToRange(v, limit)) << shifts[j]
				}
				order.PutUint32(dst[i/3*4:], word)
			}
		}
	case r.Filled:
		return func(dst []byte, src []float32) {
			for i, v := range src {
				order.PutUint16(dst[2*i:], uint16(raster.ToRange(v, limit)<<4))
			}
		}
	}
	return func(dst []byte, src []float32) {
		bits, count := uint64(0), 0
		for _, v := range src {
			bits |= raster.ToRange(v, limit) << count
			if count += depth; count >= 32 {
				order.PutUint32(dst, uint32(bits))
				dst, bits, count = dst[4:], bits>>32, count-32
			}
		}
		if count > 0 {
			order.PutUint32(dst, uint32(bits))
		}
	}
}

// Read changes the bytes of all rows to the samples of an image.
//
// Parameters:
//   - m: the image. It must have the channels of all components.
//   - data: the bytes of the rows.
//   - stride: the number of bytes of a row. It must be sufficient, see [Rows.Fits].
func (r *Rows) Read(m *raster.Image, data []byte, stride int) {
	unpack, n := r.unpacker(), len(m.Channels())
	parallel.Rows(m.Height(), func(y, end int) {
		row := make([]float32, r.Count(m.Width()))
		for ; y < end; y++ {
			unpack(row, data[y*stride:(y+1)*stride])
			if r.Shared {
				share(m, y, row)
				continue
			}
			for i, c := range r.Components {
				r.Scatter(m.Row(y)[m.Offset(c.Channel()):], row[i:], c, m.Width(), n, len(r.Components))
			}
		}
	})
}

// share sets the pixels of a row where two pixels have the same colors.
//
// Parameters:
//   - m: the image.
//   - y: the number of the row.
//   - row: two samples for each pixel. The last pixel of an odd number has no blue, and gets that of the pixel before it.
func share(m *raster.Image, y int, row []float32) {
	dst, n, blue := m.Row(y), len(m.Channels()), float32(0)
	for x := range m.Width() {
		pair := row[x&^1*2:]
		if len(pair) > 2 {
			blue = pair[2]
		}
		dst[x*n+int(raster.Red)] = pair[1+x&1*2]
		dst[x*n+int(raster.Green)], dst[x*n+int(raster.Blue)] = pair[0], blue
	}
}

// Write returns the bytes of all rows of an image.
//
// Parameters:
//   - m: the image. If it has no alpha channel, all pixels are opaque.
//   - stride: the number of bytes of a row. If it is not sufficient, the function drops the last samples.
func (r *Rows) Write(m *raster.Image, stride int) []byte {
	data, pack := make([]byte, stride*m.Height()), r.packer()
	parallel.Rows(m.Height(), func(y, end int) {
		row := make([]float32, r.Count(m.Width()))
		bytes := make([]byte, max(stride, r.size(len(row))))
		for ; y < end; y++ {
			if r.Shared {
				r.gatherShared(row, m, y)
			} else {
				for i, c := range r.Components {
					r.Gather(row[i:], m, y, c, len(r.Components))
				}
			}
			pack(bytes, row)
			copy(data[y*stride:(y+1)*stride], bytes)
		}
	})
	return data
}

// gatherShared is the opposite of [share]. The colors come from the first pixel of each pair.
func (r *Rows) gatherShared(row []float32, m *raster.Image, y int) {
	src, n := m.Row(y), len(m.Channels())
	for x := range m.Width() {
		row[2*x] = src[x&^1*n+[]int{int(raster.Green), int(raster.Blue)}[x&1]]
		row[2*x+1] = src[x*n+int(raster.Red)]
	}
}

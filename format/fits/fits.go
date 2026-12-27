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

// Changed: ported to Go from coders/fits.c in ImageMagick 7.1.2-39.

// Package fits reads and writes the files of astronomers. The names are FITS and FTS.
//
// A file has blocks of 2880 bytes. An image has one or more blocks with text records, and then blocks with samples. Each plane of
// samples is a separate gray image for the reader.
package fits

import (
	"encoding/binary"
	"fmt"
	"math"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
)

// init registers the names.
func init() {
	const description = "Flexible Image Transport System"
	format.Register(
		&format.Format{Name: "FITS", Description: description, Detect: isFITS, Decode: decode, Encode: encode},
		&format.Format{Name: "FTS", Module: "FITS", Description: description, Decode: decode, Encode: encode},
	)
}

const (
	blockSize  = 2880
	recordSize = 80
	nameSize   = 8 // The number of bytes of a name at the start of a record.
)

// invalid returns the error for a damaged part of a file.
func invalid(part string) error { return fmt.Errorf("%s: %w", part, format.ErrCorrupt) }

// decode reads all images. It is the function [format.Format.Decode].
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	h := newHeader()
	var images []*raster.Image
	for {
		properties, err := h.read(s)
		if err != nil {
			return nil, err
		}
		for plane := range h.planes {
			m, err := h.image(s, o)
			if err != nil {
				return nil, err
			}
			if plane == 0 {
				for _, p := range properties {
					m.SetProperty(p[0], p[1])
				}
			}
			images = append(images, m)
		}
		if !skipBlock(s) || s.Left() == 0 {
			return images, nil
		}
	}
}

// skipBlock goes to the start of the next block. The result is false if the file ends before it.
func skipBlock(s *format.Source) bool {
	return s.Seek((s.Position() + blockSize - 1) / blockSize * blockSize)
}

// image reads one plane of samples as a gray image. The last row is the first one in the file.
//
// Parameters:
//   - s: the file, at the first sample.
//   - o: the options.
func (h *header) image(s *format.Source, o *format.DecodeOptions) (*raster.Image, error) {
	depth := max(h.bits, -h.bits)
	size := depth / 8
	if h.height > s.Left()/size/h.width {
		return nil, invalid("samples")
	}
	m, err := o.NewImage(h.width, h.height, raster.GRAY)
	if err != nil {
		return nil, err
	}
	m.Type, m.Depth, m.LittleEndian = raster.Grayscale, depth, h.littleEndian
	stride := size * h.width
	data, read := s.Next(stride*h.height), h.reader()
	h.setRange(data, size, read)

	low, factor, zero := h.low, h.factor, h.zero
	scale := raster.Max * number.Reciprocal(h.high-low)
	flip := h.flip()
	parallel.Rows(h.height, func(y, end int) {
		for ; y < end; y++ {
			row, src := m.Row(y), data[(h.height-1-y)*stride:]
			for x := range row {
				v := math.Float64frombits(math.Float64bits(read(src[x*size:])) ^ flip)
				row[x] = raster.Sample(scale * (float64(factor*(v-low)) + zero))
			}
		}
	})
	return m, nil
}

// reader returns the function that reads one number of the file.
func (h *header) reader() func(b []byte) float64 {
	order := binary.ByteOrder(binary.BigEndian)
	if h.littleEndian {
		order = binary.LittleEndian
	}
	switch h.bits {
	case 8:
		return func(b []byte) float64 { return float64(b[0]) }
	case 16:
		return func(b []byte) float64 { return float64(int16(order.Uint16(b))) }
	case 32:
		return func(b []byte) float64 { return float64(int32(order.Uint32(b))) }
	case 64:
		return func(b []byte) float64 { return float64(int64(order.Uint64(b))) }
	case -32:
		return func(b []byte) float64 { return float64(math.Float32frombits(order.Uint32(b))) }
	default:
		return func(b []byte) float64 { return math.Float64frombits(order.Uint64(b)) }
	}
}

// flip returns the bits that the reader changes in each number.
//
// ImageMagick means to change the sign bit of an integer in the file, but it changes the number that it already made from it. For
// files that start with the high bits, this is only a very small error of the number.
func (h *header) flip() uint64 {
	depth := max(h.bits, -h.bits)
	switch {
	case depth == 8:
		return 0
	case h.littleEndian:
		return 0x80 << (depth - 8)
	}
	return 0x80
}

// setRange sets the numbers for black and white. The numbers of the first plane also apply to the subsequent planes.
//
// Parameters:
//   - data: the bytes of the plane.
//   - size: the number of bytes of a number.
//   - read: reads one number.
func (h *header) setRange(data []byte, size int, read func(b []byte) float64) {
	switch {
	case h.bits > 0:
		h.high = highest(h.bits)
	case h.low == 0 && h.high == 0:
		h.low, h.high = math.MaxFloat64, -math.MaxFloat64
		for i := 0; i < len(data); i += size {
			v := read(data[i:])
			if v < h.low {
				h.low = v
			}
			if v > h.high {
				h.high = v
			}
		}
	}
}

// highest returns the largest number of an image with integers. For 64 bits, the result is -1, as in ImageMagick.
//
// Parameters:
//   - depth: the number of bits.
func highest(depth int) float64 { return float64(int64(raster.DepthMax(depth))) }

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

// Changed: ported to Go from coders/miff.c in ImageMagick 7.1.2-39.

package miff

import (
	"bytes"
	"compress/bzip2"
	"compress/zlib"
	"fmt"
	"io"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/raster"
)

// errPixels is the error for samples that are not complete.
var errPixels = fmt.Errorf("the samples are not complete: %w", format.ErrCorrupt)

// unpacker is a function that returns the samples of all rows without a compression.
//
// Parameters:
//   - pixel: the number of bytes of a pixel.
//   - width, height: the size of the image.
type unpacker func(pixel, width, height int) ([]byte, error)

// unpacker returns the function for the compression of the image. If ImageMagick does not know a compression, it does not compress the
// samples.
//
// Parameters:
//   - s: the file.
func (h *header) unpacker(s *format.Source) (unpacker, error) {
	switch h.Compression {
	case raster.CompressionRLE:
		return func(pixel, width, height int) ([]byte, error) { return expandRuns(s, pixel, width*height) }, nil
	case raster.CompressionZip, raster.CompressionLZW:
		return h.stream(s, func(r io.Reader) (io.Reader, error) { return zlib.NewReader(r) }), nil
	case raster.CompressionBZip:
		return h.stream(s, func(r io.Reader) (io.Reader, error) { return bzip2.NewReader(r), nil }), nil
	case raster.CompressionLZMA:
		return nil, fmt.Errorf("the compression %v: %w", h.Compression, format.ErrUnsupported)
	}
	return func(pixel, width, height int) ([]byte, error) {
		data := s.Next(pixel * width * height)
		if data == nil {
			return nil, errPixels
		}
		return data, nil
	}, nil
}

// expandRuns reads pixels with a number after each of them. The number tells how many equal pixels come after the pixel. The equal
// pixels can continue on the next row.
//
// Parameters:
//   - s: the file.
//   - pixel: the number of bytes of a pixel, without the number.
//   - count: the number of pixels in the image.
func expandRuns(s *format.Source, pixel, count int) ([]byte, error) {
	if count > s.Left()/(pixel+1)*256 {
		return nil, errPixels
	}
	data := make([]byte, 0, pixel*count)
	for len(data) < cap(data) {
		run := s.Next(pixel + 1)
		if run == nil {
			return nil, errPixels
		}
		for range min(int(run[pixel])+1, (cap(data)-len(data))/pixel) {
			data = append(data, run[:pixel]...)
		}
	}
	return data, nil
}

// stream returns the function for a compression that uses one stream of data for the image.
//
// Parameters:
//   - s: the file.
//   - open: the function that makes the decompressor.
func (h *header) stream(s *format.Source, open func(io.Reader) (io.Reader, error)) unpacker {
	return func(pixel, width, height int) ([]byte, error) {
		row := pixel * width
		in := &chunks{file: s, plain: h.version == 0, limit: row + row/3 + 600}
		r, err := open(in)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", err, errPixels)
		}
		// The memory for the result increases with the data, because the size in the header can be wrong.
		var data bytes.Buffer
		if n, err := io.CopyN(&data, r, int64(row*height)); err != nil {
			return nil, fmt.Errorf("%d of %d bytes: %w", n, row*height, errPixels)
		}
		// The end of the stream has no samples. If ImageMagick did not write it, the position must not change.
		before, left := *s, in.left
		if n, err := r.Read(make([]byte, 1)); n == 0 && err == io.EOF {
			left = in.left
		} else {
			*s = before
		}
		s.Next(left)
		return data.Bytes(), nil
	}
}

// chunks is the reader for a stream of compressed data. The stream has parts, and each part has its length before it. ImageMagick
// writes one part for each row.
type chunks struct {
	file  *format.Source
	plain bool // The stream is from an old file and has no lengths.
	limit int  // The largest length that is possible.
	left  int  // The number of bytes that are left in the current part.
}

// ready goes to the next part if necessary. The result is the number of bytes that the caller can read, or 0 at the end.
func (c *chunks) ready() int {
	if c.plain {
		return c.file.Left()
	}
	if c.left == 0 {
		before := *c.file
		c.left = int(c.file.Big32())
		if c.left > min(c.limit, c.file.Left()) { // This is not a length.
			*c.file, c.left = before, 0
		}
	}
	return c.left
}

// ReadByte is the function of [io.ByteReader]. Because it is there, the decompressors do not read more bytes than necessary.
func (c *chunks) ReadByte() (byte, error) {
	if c.ready() == 0 {
		return 0, io.EOF
	}
	if !c.plain {
		c.left--
	}
	b, _ := c.file.Byte()
	return b, nil
}

// Read is the function of [io.Reader].
func (c *chunks) Read(p []byte) (int, error) {
	n := min(len(p), c.ready())
	if n == 0 && len(p) > 0 {
		return 0, io.EOF
	}
	if !c.plain {
		c.left -= n
	}
	return copy(p, c.file.Next(n)), nil
}

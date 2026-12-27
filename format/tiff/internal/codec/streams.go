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

package codec

import (
	"bytes"
	"errors"
	"fmt"
	"io"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/klauspost/compress/zlib" // It reads twice as fast as the standard library.
	"github.com/klauspost/compress/zstd"
	"github.com/ulikunitz/xz"
	"github.com/ulikunitz/xz/lzma"
)

// fill reads bytes until dst is full. It ignores the data after them.
func fill(dst []byte, r io.Reader) error {
	if _, err := io.ReadFull(r, dst); err != nil {
		return fmt.Errorf("the compressed data: %w (%v)", format.ErrCorrupt, err)
	}
	return nil
}

// readAll reads all bytes. More bytes than the limit are an error.
//
// Parameters:
//   - r: the source.
//   - limit: the maximum number of bytes.
func readAll(r io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err == nil && int64(len(data)) > limit {
		err = errors.New("the data are too long")
	}
	if err != nil {
		return nil, fmt.Errorf("the compressed data: %w (%v)", format.ErrCorrupt, err)
	}
	return data, nil
}

// zlibReader returns a reader for data of Deflate in the format of zlib.
//
// Parameters:
//   - src: the data.
func zlibReader(src []byte) (io.ReadCloser, error) {
	r, err := zlib.NewReader(bytes.NewReader(src))
	if err != nil {
		return nil, fmt.Errorf("the start of the Deflate data: %w (%v)", format.ErrCorrupt, err)
	}
	return r, nil
}

// decodeDeflate reads data of Deflate in the format of zlib.
func decodeDeflate(_ *Block, dst, src []byte) error {
	r, err := zlibReader(src)
	if err != nil {
		return err
	}
	return fill(dst, r)
}

// inflate returns all data of Deflate in the format of zlib.
//
// Parameters:
//   - src: the compressed data.
//   - limit: the maximum number of bytes for the result.
func inflate(src []byte, limit int64) ([]byte, error) {
	r, err := zlibReader(src)
	if err != nil {
		return nil, err
	}
	return readAll(r, limit)
}

// write sends data to a writer that compresses it, and closes the writer.
//
// Parameters:
//   - w: the writer.
//   - err: the error from the function that made the writer.
//   - src: the data.
func write(w io.WriteCloser, err error, src []byte) error {
	if err != nil {
		return err
	}
	if _, err := w.Write(src); err != nil {
		return err
	}
	return w.Close()
}

// encodeDeflate writes data of Deflate in the format of zlib.
func encodeDeflate(b *Block, dst *bytes.Buffer, src []byte) error {
	w, err := zlib.NewWriterLevel(dst, b.Level)
	return write(w, err, src)
}

// zstdReader returns a reader for data of Zstandard. The caller must close it.
//
// Parameters:
//   - src: the data.
func zstdReader(src []byte) (*zstd.Decoder, error) {
	r, err := zstd.NewReader(bytes.NewReader(src), zstd.WithDecoderConcurrency(1), zstd.WithDecoderLowmem(true))
	if err != nil {
		return nil, fmt.Errorf("the start of the Zstandard data: %w (%v)", format.ErrCorrupt, err)
	}
	return r, nil
}

// decodeZstd reads data of Zstandard.
func decodeZstd(_ *Block, dst, src []byte) error {
	r, err := zstdReader(src)
	if err != nil {
		return err
	}
	defer r.Close()
	return fill(dst, r)
}

// unpackZstd returns all data of Zstandard.
//
// Parameters:
//   - src: the compressed data.
//   - limit: the maximum number of bytes for the result.
func unpackZstd(src []byte, limit int64) ([]byte, error) {
	r, err := zstdReader(src)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return readAll(r, limit)
}

// encodeZstd writes data of Zstandard. The library has four levels, thus the function selects the nearest one.
func encodeZstd(b *Block, dst *bytes.Buffer, src []byte) error {
	w, err := zstd.NewWriter(dst, zstd.WithEncoderLevel(zstd.EncoderLevelFromZstd(b.Level)), zstd.WithEncoderConcurrency(1))
	return write(w, err, src)
}

// These are the filters of the format XZ that TIFF files use.
const (
	xzDelta = 3
	xzLZMA2 = 0x21
)

// decodeLZMA reads data of the format XZ. The library for LZMA does not have the delta filter, which all TIFF files use. Thus this
// function reads the headers and removes the differences.
func decodeLZMA(_ *Block, dst, src []byte) error {
	const magic = "\xfd7zXZ\x00"
	const start = len(magic) + 6 // The two flags and the checksum follow the magic number.
	if len(src) < start+1 || string(src[:len(magic)]) != magic {
		return corrupt("the start of the LZMA data")
	}
	size := 4 * (int(src[start]) + 1)
	if len(src) < start+size {
		return errShort
	}
	header := format.NewSource(src[start+1 : start+size-4])
	flags, _ := header.Byte()
	for _, bit := range []byte{0x40, 0x80} { // The two sizes of the block.
		if flags&bit != 0 {
			xzNumber(header)
		}
	}
	delta, window := 0, 0
	for range flags&3 + 1 {
		id, length := xzNumber(header), xzNumber(header)
		value, ok := header.Byte()
		switch {
		case !ok || length != 1 || window != 0:
			return corrupt("the filters of the LZMA data")
		case id == xzDelta:
			delta = int(value) + 1
		case id == xzLZMA2 && value <= 37: // The windows of the higher values have 1 GB or more.
			window = (2 | int(value)&1) << (value/2 + 11)
		default:
			return fmt.Errorf("a filter of the LZMA data: %w", format.ErrUnsupported)
		}
	}
	// A window that is larger than the data has no function.
	window = min(window, max(len(dst), lzma.MinDictCap))
	r, err := lzma.Reader2Config{DictCap: window}.NewReader2(bytes.NewReader(src[start+size:]))
	if err != nil {
		return fmt.Errorf("the start of the LZMA data: %w (%v)", format.ErrCorrupt, err)
	}
	if err := fill(dst, r); err != nil {
		return err
	}
	if delta != 0 {
		addBytes(dst, delta)
	}
	return nil
}

// xzNumber reads a number with groups of 7 bits. The first group has the low bits.
func xzNumber(s *format.Source) uint64 {
	var v uint64
	for shift := 0; shift < 63; shift += 7 {
		b, _ := s.Byte()
		v |= uint64(b&0x7f) << shift
		if b < 0x80 {
			break
		}
	}
	return v
}

// encodeLZMA writes data in the format XZ.
func encodeLZMA(_ *Block, dst *bytes.Buffer, src []byte) error {
	w, err := xz.WriterConfig{DictCap: max(lzma.MinDictCap, min(len(src), 8<<20))}.NewWriter(dst)
	return write(w, err, src)
}

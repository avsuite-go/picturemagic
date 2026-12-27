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
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"io"
	"math"

	"github.com/avsuite-go/picturemagic/format"
)

// chunk is one part of a file.
type chunk struct {
	name    string
	data    []byte
	damaged bool // The checksum is not correct.
}

// critical tells if a program must know the chunk to read the file. The first letter of its name is then a capital letter.
func (c chunk) critical() bool { return c.name[0]&0x20 == 0 }

// readChunk reads the next chunk. The data are not a copy.
//
// Parameters:
//   - s: the file.
//   - ignore: tells that a wrong checksum has no effect.
func readChunk(s *format.Source, ignore bool) (chunk, error) {
	size, all := s.Big32(), []byte(nil)
	if size <= math.MaxInt32 {
		all = s.Next(4 + int(size))
	}
	checksum := s.Big32()
	if all == nil || s.Short() {
		return chunk{}, fmt.Errorf("a chunk with %d bytes is not complete: %w", size, format.ErrCorrupt)
	}
	c := chunk{name: string(all[:4]), data: all[4:]}
	for _, letter := range all[:4] {
		if letter |= 0x20; letter < 'a' || letter > 'z' {
			return chunk{}, fmt.Errorf("a chunk with the name %q: %w", c.name, format.ErrCorrupt)
		}
	}
	c.damaged = !ignore && checksum != crc32.ChecksumIEEE(all)
	return c, nil
}

// writeChunk writes a chunk.
//
// Parameters:
//   - w: the destination.
//   - name: the name with four letters.
//   - parts: the data. The chunk contains all parts one after the other.
func writeChunk(w io.Writer, name string, parts ...[]byte) error {
	size, checksum := 0, crc32.ChecksumIEEE([]byte(name))
	for _, p := range parts {
		size += len(p)
		checksum = crc32.Update(checksum, crc32.IEEETable, p)
	}
	if size > math.MaxInt32 {
		return fmt.Errorf("the chunk %s with %d bytes: %w", name, size, format.ErrLimit)
	}
	start := append(binary.BigEndian.AppendUint32(nil, uint32(size)), name...)
	if _, err := w.Write(start); err != nil {
		return err
	}
	for _, p := range parts {
		if _, err := w.Write(p); err != nil {
			return err
		}
	}
	_, err := w.Write(binary.BigEndian.AppendUint32(nil, checksum))
	return err
}

// chunkWriter writes chunks and keeps the first error.
type chunkWriter struct {
	w   io.Writer
	err error
}

// chunk writes a chunk, if there was no error before. For the parameters, refer to [writeChunk].
func (c *chunkWriter) chunk(name string, parts ...[]byte) {
	if c.err == nil {
		c.err = writeChunk(c.w, name, parts...)
	}
}

// inflate returns the data of a compressed text, or nil if they are damaged or too large.
//
// Parameters:
//   - data: the compressed data.
//   - limit: the highest number of bytes.
func inflate(data []byte, limit int) []byte {
	out, err := inflatePart(data, limit+1)
	if err != nil || len(out) > limit {
		return nil
	}
	return out
}

// inflatePart returns the start of compressed data. If there is an error, the result has the data before it.
//
// Parameters:
//   - data: the compressed data.
//   - limit: the highest number of bytes.
func inflatePart(data []byte, limit int) ([]byte, error) {
	r, err := zlib.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	return io.ReadAll(io.LimitReader(r, int64(limit)))
}

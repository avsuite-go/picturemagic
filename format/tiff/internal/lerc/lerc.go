// Copyright 2015-2022 Esri
//
// Licensed under the Apache License, Version 2.0 (the "License"); you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	https://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software distributed under the License is distributed on an
// "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied. See the License for the specific
// language governing permissions and limitations under the License.
//
// A local copy of the license is in the file LICENSE of this directory. The Esri notice is in the file NOTICE of the repository.

// Changed in 2026 by the PictureMagic authors: ported to Go from Lerc2.h, Lerc2.cpp, BitMask.cpp and RLE.cpp in LERC 4.0.0.

// Package lerc has the compression LERC (Limited Error Raster Compression). It reads the versions 2 to 6 of the format, and
// writes version 4 without loss of data.
//
// The data have a header, a mask for the pixels without a value, and tiles with a small number of bits for each sample. For samples
// with 8 bits, Huffman codes can replace the tiles.
package lerc

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
)

// These are the errors of the package.
var (
	// ErrCorrupt tells that the data are damaged.
	ErrCorrupt = errors.New("the LERC data are damaged")
	// ErrUnsupported tells that the package does not have a function for the data.
	ErrUnsupported = errors.New("the LERC data have an unknown type")
)

// Type is the type of the samples.
type Type int32

// These are the values of [Type].
const (
	Int8 Type = iota
	Uint8
	Int16
	Uint16
	Int32
	Uint32
	Float32
	Float64
)

// Size returns the number of bytes of a sample.
func (t Type) Size() int { return []int{1, 1, 2, 2, 4, 4, 4, 8}[t] }

// sample has the types of the samples in Go.
type sample interface {
	int8 | uint8 | int16 | uint16 | int32 | uint32 | float32 | float64
}

// Image has pixels without compression.
type Image struct {
	Type          Type
	Width, Height int
	Depth         int // The number of samples of a pixel.
	// Pix has the samples, with the low byte first. The samples of a pixel are together.
	Pix []byte
	// Valid tells for each pixel if it has a value. It is nil if all pixels have a value.
	Valid []bool
}

// key is the start of the data.
const key = "Lerc2 "

// checked is the position of the first byte for the checksum, from version 3.
const checked = len(key) + 8

// header describes the data.
type header struct {
	Version  int32
	Checksum uint32 // From version 3.

	Rows, Columns int32
	Depth         int32 // From version 4.
	Valid         int32 // The number of pixels that have a value.
	TileSize      int32
	Size          int32 // The number of bytes of all data.
	Type          Type
	NoData        uint8 // From version 6, 1 tells that a special value means "no value".
	MaxError      float64
	Min, Max      float64
}

// parts returns pointers to the fields after the checksum, in the order of the file.
func (h *header) parts() []any {
	list := []any{&h.Rows, &h.Columns}
	if h.Version >= 4 {
		list = append(list, &h.Depth)
	}
	list = append(list, &h.Valid, &h.TileSize, &h.Size, &h.Type)
	if h.Version < 6 {
		return append(list, &h.MaxError, &h.Min, &h.Max)
	}
	// The package does not use the number of bands that follow, three flags, and the two special values.
	return append(list, new(int32), &h.NoData, new([3]uint8), &h.MaxError, &h.Min, &h.Max, new([2]float64))
}

// reader gives the next bytes of the data.
type reader struct{ data []byte }

// take returns the next bytes, or an error if there are not sufficient bytes.
//
// Parameters:
//   - n: the number of bytes.
func (r *reader) take(n int) ([]byte, error) {
	if n < 0 || n > len(r.data) {
		return nil, ErrCorrupt
	}
	b := r.data[:n]
	r.data = r.data[n:]
	return b, nil
}

// value reads a number or a structure.
//
// Parameters:
//   - v: a pointer to the destination.
func (r *reader) value(v any) error {
	// The package binary needs a source with the exact size, or it can panic for a slice of int8.
	b, err := r.take(binary.Size(v))
	if err != nil {
		return err
	}
	_, err = binary.Decode(b, binary.LittleEndian, v)
	return err
}

// readHeader reads and checks the header.
//
// Parameters:
//   - r: the data. The function moves its position.
func readHeader(r *reader) (*header, error) {
	all := r.data
	h := &header{Depth: 1}
	if k, err := r.take(len(key)); err != nil || string(k) != key {
		return nil, fmt.Errorf("%w: the start is unknown", ErrUnsupported)
	}
	if err := r.value(&h.Version); err != nil {
		return nil, err
	}
	if h.Version < 1 || h.Version > 6 {
		return nil, fmt.Errorf("%w: version %d", ErrUnsupported, h.Version)
	}
	if h.Version >= 3 {
		if err := r.value(&h.Checksum); err != nil {
			return nil, err
		}
	}
	for _, field := range h.parts() {
		if err := r.value(field); err != nil {
			return nil, err
		}
	}
	switch {
	case h.Type < Int8 || h.Type > Float64, h.Rows <= 0, h.Columns <= 0, h.Depth <= 0, h.TileSize <= 0, h.TileSize > 32,
		h.Valid < 0, int64(h.Valid) > int64(h.Rows)*int64(h.Columns), int(h.Size) != len(all):
		return nil, ErrCorrupt
	case h.NoData != 0 && h.Depth > 1:
		return nil, fmt.Errorf("%w: special values", ErrUnsupported)
	}
	if h.Version >= 3 && checksum(all[checked:]) != h.Checksum {
		return nil, fmt.Errorf("%w: the checksum is wrong", ErrCorrupt)
	}
	return h, nil
}

// append adds the header to the data. The checksum and the size are not correct until [finish].
//
// Parameters:
//   - dst: the data.
func (h *header) append(dst []byte) []byte {
	dst = append(dst, key...)
	dst = binary.LittleEndian.AppendUint32(dst, uint32(h.Version))
	dst = binary.LittleEndian.AppendUint32(dst, 0)
	for _, field := range h.parts() {
		dst = appendValue(dst, field)
	}
	return dst
}

// finish writes the size and the checksum into the header of version 4.
//
// Parameters:
//   - data: all data.
func finish(data []byte) []byte {
	const size = checked + 5*4
	binary.LittleEndian.PutUint32(data[size:], uint32(len(data)))
	binary.LittleEndian.PutUint32(data[checked-4:], checksum(data[checked:]))
	return data
}

// appendValue adds a number, a structure or a slice of numbers to the data.
//
// Parameters:
//   - dst: the data.
//   - v: the value.
func appendValue(dst []byte, v any) []byte {
	dst, err := binary.Append(dst, binary.LittleEndian, v)
	if err != nil {
		panic(err) // Only a value without a constant size gives an error.
	}
	return dst
}

// checksum returns the checksum of Fletcher with 32 bits.
//
// Parameters:
//   - data: the bytes.
func checksum(data []byte) uint32 {
	const group = 359 * 2 // The largest group of bytes that has no overflow.
	fold := func(v uint32) uint32 { return v&0xffff + v>>16 }
	a, b := uint32(0xffff), uint32(0xffff)
	for len(data) >= 2 {
		n := min(len(data)&^1, group)
		for i := 0; i < n; i += 2 {
			a += uint32(data[i])<<8 | uint32(data[i+1])
			b += a
		}
		a, b, data = fold(a), fold(b), data[n:]
	}
	if len(data) == 1 {
		a += uint32(data[0]) << 8
		b += a
	}
	return fold(b)<<16 | fold(a)
}

// lastRun ends the data of a mask.
const lastRun = math.MinInt16

// readMask reads which pixels have a value. The result is nil if all pixels have one.
//
// Parameters:
//   - r: the data. The function moves its position.
//   - h: the header.
func readMask(r *reader, h *header) ([]bool, error) {
	var size int32
	if err := r.value(&size); err != nil {
		return nil, err
	}
	pixels := int(h.Rows) * int(h.Columns)
	uniform := h.Valid == 0 || int(h.Valid) == pixels
	if uniform != (size == 0) {
		return nil, ErrCorrupt
	}
	if int(h.Valid) == pixels {
		return nil, nil
	}
	mask := make([]bool, pixels)
	if h.Valid == 0 {
		return mask, nil
	}
	data, err := r.take(int(size))
	if err != nil {
		return nil, err
	}
	// The mask has one bit for each pixel. A positive number is before different bytes, and a negative one is before one byte
	// that the reader repeats.
	runs := reader{data}
	for i := 0; ; {
		var n int16
		if err := runs.value(&n); err != nil {
			return nil, err
		}
		if n == lastRun {
			return mask, nil
		}
		count, step := int(n), 1
		if n <= 0 {
			count, step = -count, 0
		}
		values, err := runs.take(max(1, count*step))
		if err != nil || i+8*count >= pixels+8 {
			return nil, ErrCorrupt
		}
		for j := range count {
			v := values[j*step]
			for bit := range min(8, pixels-i) {
				mask[i+bit] = v<<bit&0x80 != 0
			}
			i += 8
		}
	}
}

// appendMask adds the mask with its size to the data.
//
// Parameters:
//   - dst: the data.
//   - mask: tells which pixels have a value.
func appendMask(dst []byte, mask []bool) []byte {
	bits := bytes.Repeat([]byte{0xff}, (len(mask)+7)/8)
	for i, valid := range mask {
		if !valid {
			bits[i/8] &^= 0x80 >> (i % 8)
		}
	}
	start := len(dst)
	dst = append(dst, 0, 0, 0, 0)
	run := func(n int, values []byte) {
		dst = append(binary.LittleEndian.AppendUint16(dst, uint16(n)), values...)
	}
	const minRepeat, maxRun = 5, 32767
	first := 0 // The first byte that is not in the data.
	for i := 0; i < len(bits); {
		n := 1
		for n < maxRun && i+n < len(bits) && bits[i+n] == bits[i] {
			n++
		}
		if n >= minRepeat && i+minRepeat < len(bits) {
			if i > first {
				run(i-first, bits[first:i])
			}
			run(-n, bits[i:i+1])
			i += n
			first = i
			continue
		}
		if i++; i-first == maxRun || i == len(bits) {
			run(i-first, bits[first:i])
			first = i
		}
	}
	end := lastRun
	run(end, nil)
	binary.LittleEndian.PutUint32(dst[start:], uint32(len(dst)-start-4))
	return dst
}

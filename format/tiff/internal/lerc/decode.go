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

// Changed in 2026 by the PictureMagic authors: ported to Go from Lerc.cpp and Lerc2.cpp in LERC 4.0.0.

package lerc

import (
	"encoding/binary"
	"fmt"
	"math"
)

// These are the methods for the data after the ranges.
const (
	methodTiles = iota
	methodDeltaHuffman
	methodHuffman
	methodFloat // A method for floating-point numbers without loss, from version 6.
)

// These are the parts of the first byte of a tile.
const (
	tileRaw    = 0 // The samples have no compression.
	tilePacked = 1
	tileZero   = 2 // All samples are 0.
	tileEqual  = 3 // All samples have the same value.
	tileKind   = 3 // The mask for these values.

	tileDelta     = 4 // From version 5, the samples are differences from the previous sample of the pixel.
	tileCheck     = 2 // The position of four bits that depend on the column.
	tileReduction = 6 // The position of two bits that tell the type of the first value.
)

// Decode removes the compression.
//
// Parameters:
//   - data: the compressed data.
//   - width, height: the size of the image in pixels. Another size in the data is an error.
//   - maxDepth: the maximum number of samples of a pixel.
func Decode(data []byte, width, height, maxDepth int) (*Image, error) {
	r := &reader{data}
	h, err := readHeader(r)
	if err != nil {
		return nil, err
	}
	if int(h.Columns) != width || int(h.Rows) != height || int(h.Depth) > maxDepth {
		return nil, fmt.Errorf("%w: the size is wrong", ErrCorrupt)
	}
	m := &Image{Type: h.Type, Width: width, Height: height, Depth: int(h.Depth)}
	if m.Valid, err = readMask(r, h); err != nil {
		return nil, err
	}
	switch h.Type {
	case Int8:
		err = decode[int8](r, h, m)
	case Uint8:
		err = decode[uint8](r, h, m)
	case Int16:
		err = decode[int16](r, h, m)
	case Uint16:
		err = decode[uint16](r, h, m)
	case Int32:
		err = decode[int32](r, h, m)
	case Uint32:
		err = decode[uint32](r, h, m)
	case Float32:
		err = decode[float32](r, h, m)
	case Float64:
		err = decode[float64](r, h, m)
	}
	if err != nil {
		return nil, err
	}
	return m, nil
}

// plane has the samples of an image and the data that the reader and the writer use for them.
type plane[T sample] struct {
	*header
	valid    []bool // nil if all pixels have a value.
	pix      []T
	min, max []T // The range for each sample of a pixel.
	raw      []T // Memory for the samples of a tile.
}

// isValid tells if a pixel has a value.
//
// Parameters:
//   - k: the number of the pixel.
func (p *plane[T]) isValid(k int) bool { return p.valid == nil || p.valid[k] }

// predicted returns the value that the methods with differences use for a sample.
//
// Parameters:
//   - x: the column.
//   - k: the number of the pixel.
//   - i: the position of the sample.
//   - previous: the value of the previous pixel that has one.
func (p *plane[T]) predicted(x, k, i int, previous T) T {
	width := int(p.Columns)
	if (x == 0 || !p.isValid(k-1)) && k >= width && p.isValid(k-width) {
		return p.pix[i-width*int(p.Depth)]
	}
	return previous
}

// decode reads the data after the mask.
//
// Parameters:
//   - r: the data.
//   - h: the header.
//   - m: the image. The function writes its samples.
func decode[T sample](r *reader, h *header, m *Image) error {
	p := &plane[T]{header: h, valid: m.Valid, pix: make([]T, m.Width*m.Height*m.Depth)}
	if h.Valid > 0 {
		if err := p.read(r); err != nil {
			return err
		}
	}
	var err error
	m.Pix, err = binary.Append(make([]byte, 0, len(p.pix)*h.Type.Size()), binary.LittleEndian, p.pix)
	return err
}

// read reads the ranges and the samples.
//
// Parameters:
//   - r: the data.
func (p *plane[T]) read(r *reader) error {
	depth := int(p.Depth)
	p.min, p.max = make([]T, depth), make([]T, depth)
	for i := range depth {
		p.min[i], p.max[i] = T(p.Min), T(p.Max)
	}
	constant := p.Min == p.Max
	if !constant && p.Version >= 4 {
		if err := r.value(p.min); err != nil {
			return err
		}
		if err := r.value(p.max); err != nil {
			return err
		}
		constant = isEqual(p.min, p.max)
	}
	if constant {
		for k := range len(p.pix) / depth {
			if p.isValid(k) {
				copy(p.pix[k*depth:], p.min)
			}
		}
		return nil
	}
	raw, err := r.take(1)
	if err != nil {
		return err
	}
	if raw[0] != 0 {
		return p.readRaw(r)
	}
	method := byte(methodTiles)
	if p.hasMethod() {
		b, err := r.take(1)
		if err != nil {
			return err
		}
		method = b[0]
	}
	switch {
	case method == methodTiles:
		return p.readTiles(r)
	case method == methodFloat && p.Type >= Float32:
		return fmt.Errorf("%w: floating-point numbers with Huffman codes", ErrUnsupported)
	case p.Type > Uint8, method == methodHuffman && p.Version < 4, method > methodHuffman:
		return ErrCorrupt
	}
	return p.readHuffman(r, method)
}

// hasMethod tells if the data have a byte with the method.
func (p *plane[T]) hasMethod() bool {
	if p.Type <= Uint8 {
		return p.Version >= 2 && p.MaxError == 0.5
	}
	return p.Version >= 6 && p.Type >= Float32 && p.MaxError == 0
}

// isEqual tells if the lowest and the highest values are equal. For NaN, the result is false.
func isEqual[T sample](a, b []T) bool {
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// readRaw reads samples without compression. Pixels without a value are not in the data.
func (p *plane[T]) readRaw(r *reader) error {
	if p.valid == nil {
		return r.value(p.pix)
	}
	depth := int(p.Depth)
	raw := make([]T, int(p.Valid)*depth)
	if err := r.value(raw); err != nil {
		return err
	}
	for k, valid := range p.valid {
		if valid && len(raw) >= depth {
			copy(p.pix[k*depth:], raw[:depth])
			raw = raw[depth:]
		}
	}
	return nil
}

// readHuffman reads samples of 8 bits.
//
// Parameters:
//   - r: the data.
//   - method: methodHuffman or methodDeltaHuffman.
func (p *plane[T]) readHuffman(r *reader, method byte) error {
	codes, err := readCodes(r, int(p.Version))
	if err != nil {
		return err
	}
	d, err := newDecoder(codes, r.data)
	if err != nil {
		return err
	}
	depth, offset := int(p.Depth), p.offset()
	if method == methodHuffman {
		for i := range p.pix {
			if p.isValid(i / depth) {
				v, err := d.next()
				if err != nil {
					return err
				}
				p.pix[i] = T(int(v) - offset)
			}
		}
		return nil
	}
	for z := range depth {
		var previous T
		for k, i := 0, z; i < len(p.pix); k, i = k+1, i+depth {
			if !p.isValid(k) {
				continue
			}
			v, err := d.next()
			if err != nil {
				return err
			}
			previous = T(int(v)-offset) + p.predicted(k%int(p.Columns), k, i, previous)
			p.pix[i] = previous
		}
	}
	return nil
}

// offset returns the number that changes a sample to its position in the code table.
func (p *plane[T]) offset() int {
	if p.Type == Int8 {
		return 128
	}
	return 0
}

// tile is a rectangle of the image, for one sample of the pixels.
type tile struct{ x0, y0, x1, y1, z int }

// tiles calls a function for each tile, in the order of the file.
//
// Parameters:
//   - size: the width and the height of a tile.
//   - f: the function. An error stops the loop.
func (p *plane[T]) tiles(size int, f func(t tile) error) error {
	width, height := int(p.Columns), int(p.Rows)
	for y := 0; y < height; y += size {
		for x := 0; x < width; x += size {
			for z := range int(p.Depth) {
				if err := f(tile{x, y, min(x+size, width), min(y+size, height), z}); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// positions puts the positions of the samples that have a value into a buffer.
//
// Parameters:
//   - t: the tile.
//   - buffer: the memory for the result.
func (p *plane[T]) positions(t tile, buffer []int) []int {
	depth := int(p.Depth)
	buffer = buffer[:0]
	for y := t.y0; y < t.y1; y++ {
		first := y * int(p.Columns)
		for k := first + t.x0; k < first+t.x1; k++ {
			if p.isValid(k) {
				buffer = append(buffer, k*depth+t.z)
			}
		}
	}
	return buffer
}

// readTiles reads all tiles.
func (p *plane[T]) readTiles(r *reader) error {
	size := int(p.TileSize)
	p.raw = make([]T, size*size)
	positions, buffer := make([]int, 0, size*size), make([]uint32, size*size)
	return p.tiles(size, func(t tile) error {
		positions = p.positions(t, positions)
		return p.readTile(r, t, positions, buffer[:(t.x1-t.x0)*(t.y1-t.y0)])
	})
}

// readTile reads a tile.
//
// Parameters:
//   - r: the data.
//   - t: the tile.
//   - positions: the positions of its samples.
//   - buffer: memory for the numbers of the tile.
func (p *plane[T]) readTile(r *reader, t tile, positions []int, buffer []uint32) error {
	first, err := r.take(1)
	if err != nil {
		return err
	}
	flags, check := int(first[0]), 15
	delta := false
	if p.Version >= 5 {
		delta, check = flags&tileDelta != 0, 14
	}
	if (flags>>tileCheck^t.x0>>3)&check != 0 || delta && t.z == 0 {
		return ErrCorrupt
	}
	limit := float64(p.max[t.z])
	// set writes a sample. The value is a difference for a tile with this flag.
	set := func(i int, v float64) {
		if delta {
			v += float64(p.pix[i-1])
		}
		p.pix[i] = T(min(v, limit))
	}
	kind := flags & tileKind
	switch {
	case kind == tileZero:
		for _, i := range positions {
			p.pix[i] = 0
			if delta {
				p.pix[i] = p.pix[i-1]
			}
		}
		return nil
	case kind == tileRaw && delta:
		return ErrCorrupt
	case kind == tileRaw:
		raw := p.raw[:len(positions)]
		if err := r.value(raw); err != nil {
			return err
		}
		for j, i := range positions {
			p.pix[i] = raw[j]
		}
		return nil
	}
	base := p.Type
	if delta && base < Float32 {
		base = Int32
	}
	start, err := readReduced(r, base, flags>>tileReduction)
	if err != nil {
		return err
	}
	if kind == tileEqual {
		for _, i := range positions {
			if delta {
				set(i, start)
			} else {
				p.pix[i] = T(start)
			}
		}
		return nil
	}
	values, err := readArray(r, buffer, int(p.Version))
	if err != nil {
		return err
	}
	if len(values) != len(positions) {
		return ErrCorrupt
	}
	step := 2 * p.MaxError
	for j, i := range positions {
		set(i, start+float64(float64(values[j])*step))
	}
	return nil
}

// reductions has the smaller types that can have the first value of a tile. The position in the list is in the first byte.
var reductions = [8][]Type{
	Int8: {Int8}, Uint8: {Uint8},
	Int16: {Int16, Uint8, Int8}, Uint16: {Uint16, Uint8},
	Int32: {Int32, Uint16, Int16, Uint8}, Uint32: {Uint32, Uint16, Uint8},
	Float32: {Float32, Int16, Uint8}, Float64: {Float64, Float32, Int32, Int16},
}

// readReduced reads a number whose type can be smaller than the type of the samples.
//
// Parameters:
//   - r: the data. The function moves its position.
//   - t: the type of the samples.
//   - reduction: the position in the list of smaller types.
func readReduced(r *reader, t Type, reduction int) (float64, error) {
	list := reductions[t]
	if len(list) == 1 {
		reduction = 0
	}
	if reduction >= len(list) {
		return 0, ErrCorrupt
	}
	small := list[reduction]
	b, err := r.take(small.Size())
	if err != nil {
		return 0, err
	}
	var word [8]byte
	copy(word[:], b)
	v := binary.LittleEndian.Uint64(word[:])
	switch small {
	case Int8:
		return float64(int8(v)), nil
	case Int16:
		return float64(int16(v)), nil
	case Int32:
		return float64(int32(v)), nil
	case Float32:
		return float64(math.Float32frombits(uint32(v))), nil
	case Float64:
		return math.Float64frombits(v), nil
	}
	return float64(v), nil
}

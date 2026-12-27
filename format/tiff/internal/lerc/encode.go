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

// Changed in 2026 by the PictureMagic authors: ported to Go from Lerc.cpp, Lerc2.h and Lerc2.cpp in LERC 4.0.0.

package lerc

import (
	"encoding/binary"
	"math"
	"math/bits"
	"slices"
)

// These are constants of the writer.
const (
	writerVersion = 4
	smallTile     = 8
	largeTile     = 16
)

// Encode returns the compressed data. The samples that have a value do not change, with one exception: if some samples of a pixel
// are NaN, but not all of them, the format has no value for these samples. Then the function writes the lowest number.
//
// Parameters:
//   - m: the image. A pixel where all samples are NaN has no value in the file.
func Encode(m *Image) ([]byte, error) {
	switch m.Type {
	case Int8:
		return encode[int8](m)
	case Uint8:
		return encode[uint8](m)
	case Int16:
		return encode[int16](m)
	case Uint16:
		return encode[uint16](m)
	case Int32:
		return encode[int32](m)
	case Uint32:
		return encode[uint32](m)
	case Float32:
		return encode[float32](m)
	case Float64:
		return encode[float64](m)
	}
	return nil, ErrUnsupported
}

// encode is [Encode] for one type.
func encode[T sample](m *Image) ([]byte, error) {
	h := &header{
		Version: writerVersion, Rows: int32(m.Height), Columns: int32(m.Width), Depth: int32(m.Depth), TileSize: smallTile,
		Type: m.Type,
	}
	if m.Type < Float32 {
		h.MaxError = 0.5 // For integers, this value is for data without loss.
	}
	p := &plane[T]{header: h, valid: m.Valid, pix: make([]T, m.Width*m.Height*m.Depth)}
	if _, err := binary.Decode(m.Pix, binary.LittleEndian, p.pix); err != nil {
		return nil, err
	}
	if m.Type >= Float32 {
		p.replaceNaN()
	}
	pixels := m.Width * m.Height
	valid := pixels
	if p.valid != nil {
		valid = 0
		for _, v := range p.valid {
			if v {
				valid++
			}
		}
	}
	h.Valid = int32(valid)
	if valid == pixels {
		p.valid = nil
	}
	p.setRanges()
	var body []byte
	if h.Min != h.Max {
		body = appendValue(appendValue(nil, p.min), p.max)
		if !isEqual(p.min, p.max) {
			body = p.appendSamples(body)
		}
	}
	data := h.append(make([]byte, 0, 200+len(p.valid)/8+len(body)))
	if valid == 0 || p.valid == nil {
		data = append(data, 0, 0, 0, 0)
	} else {
		data = appendMask(data, p.valid)
	}
	return finish(append(data, body...)), nil
}

// replaceNaN finds the pixels where all samples are NaN. They get no value. The other samples that are NaN get the lowest number.
func (p *plane[T]) replaceNaN() {
	depth := int(p.Depth)
	lowest := -math.MaxFloat64
	if p.Type == Float32 {
		lowest = -math.MaxFloat32
	}
	copied := false
	for k := range len(p.pix) / depth {
		if !p.isValid(k) {
			continue
		}
		count := 0
		for i, v := range p.pix[k*depth:][:depth] {
			if v != v {
				count++
				p.pix[k*depth+i] = T(lowest)
			}
		}
		if count < depth {
			continue
		}
		if !copied { // The caller owns the first mask.
			mask := slices.Repeat([]bool{true}, len(p.pix)/depth)
			copy(mask, p.valid)
			p.valid, copied = mask, true
		}
		p.valid[k] = false
	}
}

// setRanges finds the lowest and the highest values. They are 0 if no pixel has a value.
func (p *plane[T]) setRanges() {
	depth := int(p.Depth)
	p.min, p.max = make([]T, depth), make([]T, depth)
	first := true
	for k := range len(p.pix) / depth {
		if !p.isValid(k) {
			continue
		}
		pixel := p.pix[k*depth:][:depth]
		if first {
			copy(p.min, pixel)
			copy(p.max, pixel)
			first = false
		}
		for z, v := range pixel {
			p.min[z], p.max[z] = min(p.min[z], v), max(p.max[z], v)
		}
	}
	p.Min, p.Max = float64(slices.Min(p.min)), float64(slices.Max(p.max))
}

// appendSamples adds the samples with the method that gives the smallest result.
//
// Parameters:
//   - dst: the data.
func (p *plane[T]) appendSamples(dst []byte) []byte {
	valid, depth := int(p.Valid), int(p.Depth)
	best, method := p.packTiles(smallTile), byte(methodTiles)
	small, huffmanSize := len(best), 0
	if p.hasMethod() {
		if data, m := p.packHuffman(); data != nil {
			huffmanSize = len(data)
			if huffmanSize < small {
				best, method = data, m
			}
		}
	}
	rawSize := valid * depth * p.Type.Size()
	// If the tiles are small, larger tiles can save a part of the bytes at their start.
	if float64(small*8) < float64(int(p.Rows)*int(p.Columns)*depth)*1.5 && small < 4*rawSize &&
		(huffmanSize == 0 || small < 2*huffmanSize) && (p.Rows > smallTile || p.Columns > smallTile) {
		if data := p.packTiles(largeTile); len(data) <= len(best) {
			best, method = data, methodTiles
			p.TileSize = largeTile
		}
	}
	size := len(best)
	if p.hasMethod() {
		size++
	}
	if rawSize <= size {
		dst = append(dst, 1)
		for k := range len(p.pix) / depth {
			if p.isValid(k) {
				dst = appendValue(dst, p.pix[k*depth:][:depth])
			}
		}
		return dst
	}
	dst = append(dst, 0)
	if p.hasMethod() {
		dst = append(dst, method)
	}
	return append(dst, best...)
}

// packHuffman returns the samples of 8 bits as Huffman codes, and the method. The result is nil if this is not possible.
func (p *plane[T]) packHuffman() (data []byte, method byte) {
	depth, offset := int(p.Depth), p.offset()
	// The two methods use the samples or the differences. The differences are in a different order.
	symbols := [2][]uint8{make([]uint8, 0, len(p.pix)), make([]uint8, 0, len(p.pix))}
	for i, v := range p.pix {
		if p.isValid(i / depth) {
			symbols[0] = append(symbols[0], uint8(int(v)+offset))
		}
	}
	for z := range depth {
		var previous T
		for k, i := 0, z; i < len(p.pix); k, i = k+1, i+depth {
			if p.isValid(k) {
				v := p.pix[i]
				symbols[1] = append(symbols[1], uint8(int(v-p.predicted(k%int(p.Columns), k, i, previous))+offset))
				previous = v
			}
		}
	}
	for i, list := range symbols {
		histogram := make([]int, 256)
		for _, v := range list {
			histogram[v]++
		}
		codes := newCodes(histogram)
		if codes == nil {
			continue
		}
		size := 0
		for v, n := range histogram {
			size += n * codes[v].length
		}
		table := codes.append(nil)
		if size = len(table) + (size+31)/32*4 + 4; data != nil && len(data) <= size {
			continue
		}
		w := wordWriter{out: slices.Grow(table, size-len(table))}
		for _, v := range list {
			w.put(codes[v].bits, codes[v].length)
		}
		w.flush()
		data, method = append(w.out, 0, 0, 0, 0), []byte{methodHuffman, methodDeltaHuffman}[i]
	}
	return data, method
}

// packTiles returns the samples as tiles.
//
// Parameters:
//   - size: the width and the height of a tile.
func (p *plane[T]) packTiles(size int) []byte {
	var dst []byte
	positions, values, numbers := make([]int, 0, size*size), make([]T, 0, size*size), make([]uint32, size*size)
	p.tiles(size, func(t tile) error {
		positions, values = p.positions(t, positions), values[:0]
		for _, i := range positions {
			values = append(values, p.pix[i])
		}
		dst = p.appendTile(dst, t, values, numbers)
		return nil
	})
	return dst
}

// maxPacked returns the highest number that the writer puts into an array. A tile with a larger range has no compression.
func (p *plane[T]) maxPacked() float64 {
	if p.Type.Size() < 4 {
		return 1<<15 - 1
	}
	return 1<<30 - 1
}

// appendTile adds a tile with the method that gives the smallest result.
//
// Parameters:
//   - dst: the data.
//   - t: the position of the tile.
//   - values: the samples of the tile that have a value.
//   - buffer: memory for the numbers of the tile.
func (p *plane[T]) appendTile(dst []byte, t tile, values []T, buffer []uint32) []byte {
	flags := byte(t.x0 >> 3 & 15 << tileCheck)
	var low, high T
	if len(values) > 0 {
		low, high = slices.Min(values), slices.Max(values)
	}
	if low == 0 && high == 0 {
		return append(dst, flags|tileZero)
	}
	start, rawSize := len(dst), 1+len(values)*p.Type.Size()
	isRaw := low != high && (p.Type >= Float32 || float64(high)-float64(low) > p.maxPacked())
	if !isRaw {
		reduction, number := reduce(p.Type, float64(low))
		flags |= byte(reduction << tileReduction)
		if low == high {
			dst = append(append(dst, flags|tileEqual), number...)
		} else {
			dst = append(append(dst, flags|tilePacked), number...)
			dst = p.appendNumbers(dst, values, low, buffer)
		}
		if len(dst)-start < rawSize {
			return dst
		}
	}
	return appendValue(append(dst[:start], byte(t.x0>>3&15<<tileCheck)|tileRaw), values)
}

// appendNumbers adds an array with the differences between the samples of a tile and the lowest sample.
//
// Parameters:
//   - dst: the data.
//   - values: the samples.
//   - low: the lowest sample.
//   - buffer: memory for the numbers.
func (p *plane[T]) appendNumbers(dst []byte, values []T, low T, buffer []uint32) []byte {
	numbers := buffer[:len(values)]
	equal := 0
	var previous T
	for i, v := range values {
		numbers[i] = uint32(int64(v) - int64(low))
		if v == previous && (i > 0 || p.valid == nil) { // The C++ program compares the first sample with 0 if there is no mask.
			equal++
		}
		previous = v
	}
	// A table can only be better if many samples are equal to the previous one.
	if len(values) > 4 && 2*equal > len(values) && slices.Max(numbers) > 1 {
		if table := appendTable(dst, numbers); table != nil {
			return table
		}
	}
	return appendArray(dst, numbers)
}

// reduce finds the smallest type that can have a number without loss. It returns the position in [reductions] and the bytes.
//
// Parameters:
//   - t: the type of the samples.
//   - v: the number.
func reduce(t Type, v float64) (reduction int, number []byte) {
	list := reductions[t]
	for i := len(list) - 1; i > 0; i-- {
		if number, exact := convert(list[i], v); exact {
			return i, number
		}
	}
	number, _ = convert(t, v)
	return 0, number
}

// convert changes a number to the bytes of a type. It also tells if the type has the exact value.
//
// Parameters:
//   - t: the type.
//   - v: the number.
func convert(t Type, v float64) (number []byte, exact bool) {
	var word uint64
	switch t {
	case Float32:
		f := float32(v)
		word, exact = uint64(math.Float32bits(f)), float64(f) == v
	case Float64:
		word, exact = math.Float64bits(v), true
	default:
		if v < math.MinInt32 || v > math.MaxUint32 {
			return nil, false
		}
		i := int64(v)
		size := 8 * t.Size()
		word, exact = uint64(i), float64(i) == v
		if t == Uint8 || t == Uint16 || t == Uint32 {
			exact = exact && i >= 0 && bits.Len64(uint64(i)) <= size
		} else {
			exact = exact && i >= -1<<(size-1) && i < 1<<(size-1)
		}
	}
	return binary.LittleEndian.AppendUint64(nil, word)[:t.Size()], exact
}

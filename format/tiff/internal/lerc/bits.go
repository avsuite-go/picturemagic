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

// Changed in 2026 by the PictureMagic authors: ported to Go from BitStuffer2.cpp in LERC 4.0.0.

package lerc

import (
	"encoding/binary"
	"math/bits"
	"slices"
)

// These are the parts of the first byte of an array of numbers.
const (
	bitsMask   = 0x1f // The number of bits of an element.
	hasTable   = 0x20 // The array has positions in a table.
	countShift = 6    // 0, 1 or 2 tells that the number of elements has 4, 2 or 1 bytes.
)

// wordReader reads groups of bits from words of 32 bits. The first group is in the high bits of a word.
type wordReader struct {
	src  []byte
	bits uint64 // The next bits, from the high bit.
	n    int    // The number of bits in the field bits. A negative number tells that the reader is after the end of the data.
	used int    // The number of bits that the caller used.
}

// peek returns the next bits, but it does not move the position. After the end of the data, the bits are 0.
//
// Parameters:
//   - n: the number of bits, from 1 to 32.
func (r *wordReader) peek(n int) uint32 {
	if r.n < n && len(r.src) >= 4 {
		r.bits |= uint64(binary.LittleEndian.Uint32(r.src)) << (32 - r.n)
		r.n += 32
		r.src = r.src[4:]
	}
	return uint32(r.bits >> (64 - n))
}

// skip moves the position. It returns an error if the data end before the new position.
//
// Parameters:
//   - n: the number of bits. The caller got them with peek.
func (r *wordReader) skip(n int) error {
	r.bits <<= n
	r.n -= n
	r.used += n
	if r.n < 0 {
		return ErrCorrupt
	}
	return nil
}

// wordWriter writes groups of bits into words of 32 bits. The first group is in the high bits of a word.
type wordWriter struct {
	out  []byte
	bits uint64 // The bits that are not in the field out. The last one is the low bit.
	n    int
}

// put writes the low bits of a value.
//
// Parameters:
//   - v: the value. Its other bits must be 0.
//   - n: the number of bits, from 0 to 32.
func (w *wordWriter) put(v uint32, n int) {
	w.bits = w.bits<<n | uint64(v)
	if w.n += n; w.n >= 32 {
		w.n -= 32
		w.out = binary.LittleEndian.AppendUint32(w.out, uint32(w.bits>>w.n))
	}
}

// flush completes the last word.
func (w *wordWriter) flush() {
	if w.n > 0 {
		w.put(0, 32-w.n)
	}
}

// unpack reads numbers with a constant number of bits.
//
// Parameters:
//   - r: the data. The function moves its position.
//   - dst: the numbers.
//   - n: the number of bits of a number, from 1 to 31.
//   - version: the version of the format. The versions before 3 have the first number in the high bits of a word.
func unpack(r *reader, dst []uint32, n, version int) error {
	src, err := r.take((len(dst)*n + 7) / 8)
	if err != nil {
		return err
	}
	if version < 3 {
		// The last word does not have its low bytes if they are not necessary.
		if tail := len(src) % 4; tail != 0 {
			end := len(src) - tail
			words := make([]byte, end+4)
			copy(words, src[:end])
			copy(words[end+4-tail:], src[end:])
			src = words
		}
		words := wordReader{src: src}
		for i := range dst {
			dst[i] = words.peek(n)
			if err := words.skip(n); err != nil {
				return err
			}
		}
		return nil
	}
	var acc uint64
	have, mask := 0, uint64(1)<<n-1
	for i := range dst {
		for have < n {
			if len(src) >= 4 {
				acc |= uint64(binary.LittleEndian.Uint32(src)) << have
				src = src[4:]
				have += 32
			} else {
				acc |= uint64(src[0]) << have
				src = src[1:]
				have += 8
			}
		}
		dst[i] = uint32(acc & mask)
		acc >>= n
		have -= n
	}
	return nil
}

// pack adds numbers with a constant number of bits to the data. The first number is in the low bits.
//
// Parameters:
//   - dst: the data.
//   - values: the numbers.
//   - n: the number of bits of a number.
func pack(dst []byte, values []uint32, n int) []byte {
	var acc uint64
	have := 0
	for _, v := range values {
		acc |= uint64(v) << have
		for have += n; have >= 8; have -= 8 {
			dst = append(dst, byte(acc))
			acc >>= 8
		}
	}
	if have > 0 {
		dst = append(dst, byte(acc))
	}
	return dst
}

// readArray reads an array of numbers.
//
// Parameters:
//   - r: the data. The function moves its position.
//   - buffer: memory for the numbers. The result uses a part of it, thus its length is the maximum number of elements.
//   - version: the version of the format.
func readArray(r *reader, buffer []uint32, version int) ([]uint32, error) {
	first, err := r.take(1)
	if err != nil {
		return nil, err
	}
	sizes := [4]int{4, 2, 1, 0}
	size, err := r.take(sizes[first[0]>>countShift])
	if err != nil || len(size) == 0 {
		return nil, ErrCorrupt
	}
	var word [4]byte
	copy(word[:], size)
	count := binary.LittleEndian.Uint32(word[:])
	if count == 0 || uint64(count) > uint64(len(buffer)) {
		return nil, ErrCorrupt
	}
	n, dst := int(first[0]&bitsMask), buffer[:count]
	if first[0]&hasTable == 0 {
		if n == 0 {
			clear(dst)
			return dst, nil
		}
		return dst, unpack(r, dst, n, version)
	}
	length, err := r.take(1)
	if err != nil || length[0] < 2 || n == 0 {
		return nil, ErrCorrupt
	}
	var table [256]uint32 // The first value of a table is always 0, and it is not in the data.
	last := int(length[0]) - 1
	if err := unpack(r, table[1:last+1], n, version); err != nil {
		return nil, err
	}
	if err := unpack(r, dst, bits.Len(uint(last)), version); err != nil {
		return nil, err
	}
	for i, v := range dst {
		if int(v) > last {
			return nil, ErrCorrupt
		}
		dst[i] = table[v]
	}
	return dst, nil
}

// appendStart adds the first byte and the number of elements of an array to the data.
//
// Parameters:
//   - dst: the data.
//   - n: the number of bits of an element, and the flag for a table.
//   - count: the number of elements.
func appendStart(dst []byte, n, count int) []byte {
	switch {
	case count < 1<<8:
		return append(dst, byte(n|2<<countShift), byte(count))
	case count < 1<<16:
		return binary.LittleEndian.AppendUint16(append(dst, byte(n|1<<countShift)), uint16(count))
	}
	return binary.LittleEndian.AppendUint32(append(dst, byte(n)), uint32(count))
}

// appendArray adds an array of numbers to the data. The number of bits of the largest number must be less than 32.
//
// Parameters:
//   - dst: the data.
//   - values: the numbers.
func appendArray(dst []byte, values []uint32) []byte {
	n := bits.Len32(slices.Max(values))
	return pack(appendStart(dst, n, len(values)), values, n)
}

// appendTable adds an array as positions in a table of its different numbers. It returns nil if the result is not smaller than the
// result of [appendArray].
//
// Parameters:
//   - dst: the data.
//   - values: the numbers. The smallest one must be 0, and there must be less than 256 different numbers.
func appendTable(dst []byte, values []uint32) []byte {
	table := slices.Clone(values)
	slices.Sort(table)
	table = slices.Compact(table)
	last := len(table) - 1
	n, indexBits := bits.Len32(table[last]), bits.Len(uint(last))
	if 1+(last*n+7)/8+(len(values)*indexBits+7)/8 >= (len(values)*n+7)/8 {
		return nil
	}
	indexes := make([]uint32, len(values))
	for i, v := range values {
		k, _ := slices.BinarySearch(table, v)
		indexes[i] = uint32(k)
	}
	dst = append(appendStart(dst, n|hasTable, len(values)), byte(len(table)))
	return pack(pack(dst, table[1:], n), indexes, indexBits)
}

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

package pcl

import (
	"bytes"
	"encoding/binary"
)

// These are the methods to compress the rows of a picture.
const (
	methodNone = iota
	methodRuns
	methodPackBits
	methodDelta
	_
	methodBlock   // The data has many rows, with their own methods.
	methodReplace = 9
)

// maxRow is the largest number of bytes in a row.
const maxRow = 1 << 17

// unpackRow decompresses a row. If the data is not complete, the result has only the bytes before the error.
//
// Parameters:
//   - method: the method.
//   - data: the compressed row.
//   - before: the row before it. Some methods have only the differences. The function does not change it.
func unpackRow(method int, data, before []byte) []byte {
	switch method {
	case methodRuns:
		var row []byte
		for ; len(data) >= 2 && len(row) < maxRow; data = data[2:] {
			row = append(row, bytes.Repeat(data[1:2], int(data[0])+1)...)
		}
		return row
	case methodPackBits:
		row, _ := unpackBits(data, maxRow)
		return row
	case methodDelta:
		return unpackDelta(data, before)
	case methodReplace:
		return unpackReplace(data, before)
	}
	return data[:min(len(data), maxRow)]
}

// unpackBits decompresses data with the method PackBits. It also returns the data that remains.
//
// Parameters:
//   - data: the compressed data.
//   - limit: the function stops when the result has this number of bytes.
func unpackBits(data []byte, limit int) (row, rest []byte) {
	for len(data) > 0 && len(row) < limit {
		n := int(int8(data[0]))
		data = data[1:]
		switch {
		case n >= 0:
			n = min(n+1, len(data))
			row = append(row, data[:n]...)
			data = data[n:]
		case n > -128 && len(data) > 0:
			row = append(row, bytes.Repeat(data[:1], 1-n)...)
			data = data[1:]
		}
	}
	return row, data
}

// extended reads the bytes that continue a number, if its first part has the largest value. The bytes end with one that is not 255.
//
// Parameters:
//   - first: the first part.
//   - most: the largest value of the first part.
//   - data: the bytes after the first part. The function removes those that it reads.
func extended(first, most int, data *[]byte) int {
	for more := first == most; more && len(*data) > 0; {
		more = (*data)[0] == 255
		first += int((*data)[0])
		*data = (*data)[1:]
	}
	return first
}

// place puts bytes in a row, and makes the row longer if this is necessary.
//
// Parameters:
//   - row: the row.
//   - at: the position of the first byte.
//   - part: the bytes.
func place(row []byte, at int, part []byte) []byte {
	if at+len(part) > maxRow {
		return row
	}
	if missing := at + len(part) - len(row); missing > 0 {
		row = append(row, make([]byte, missing)...)
	}
	copy(row[at:], part)
	return row
}

// unpackDelta decompresses a row that has only the differences from the row before it.
//
// Parameters:
//   - data: the differences. Each part has not more than eight new bytes.
//   - before: the row before it.
func unpackDelta(data, before []byte) []byte {
	row := bytes.Clone(before)
	for at := 0; len(data) > 0; {
		count, skip := int(data[0]>>5)+1, int(data[0]&31)
		data = data[1:]
		at += extended(skip, 31, &data)
		count = min(count, len(data))
		row = place(row, at, data[:count])
		at, data = at+count, data[count:]
	}
	return row
}

// unpackReplace decompresses a row with the method for differences that can repeat one byte.
//
// Parameters:
//   - data: the differences.
//   - before: the row before it.
func unpackReplace(data, before []byte) []byte {
	row := bytes.Clone(before)
	for at := 0; len(data) > 0 && at < maxRow; {
		b := int(data[0])
		data = data[1:]
		if b&0x80 == 0 {
			at += extended(b>>3&15, 15, &data)
			count := min(extended(b&7, 7, &data)+1, len(data))
			row = place(row, at, data[:count])
			at, data = at+count, data[count:]
			continue
		}
		at += extended(b>>5&3, 3, &data)
		count := min(extended(b&31, 31, &data)+2, maxRow)
		if len(data) == 0 {
			break
		}
		row = place(row, at, bytes.Repeat(data[:1], count))
		at, data = at+count, data[1:]
	}
	return row
}

// unpackBlock decompresses many rows with different methods.
//
// Parameters:
//   - data: the rows. Each one has its method and a number.
//   - before: the row before them.
//   - add: receives a row. It returns false to stop.
func unpackBlock(data, before []byte, add func(row []byte) bool) {
	const empty, same = 4, 5
	for len(data) >= 3 {
		method, size := int(data[0]), int(binary.BigEndian.Uint16(data[1:]))
		data = data[3:]
		switch method {
		case empty, same:
			if method == empty {
				before = nil
			}
			for range size {
				if !add(before) {
					return
				}
			}
		case methodNone, methodRuns, methodPackBits, methodDelta:
			size = min(size, len(data))
			before = unpackRow(method, data[:size], before)
			data = data[size:]
			if !add(before) {
				return
			}
		default:
			return
		}
	}
}

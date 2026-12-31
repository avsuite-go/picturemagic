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

package postscript

import "io"

// These are the codes and the limits of the method LZW.
const (
	lzwClear = 256
	lzwEnd   = 257
	lzwFirst = 258
	lzwBits  = 9
	lzwWide  = 12
)

// newLZW makes the filter LZWDecode.
//
// Parameters:
//   - source: the compressed bytes.
//   - early: 1 if the codes get one more bit one code earlier than necessary, or 0.
func newLZW(source byteReader, early int) io.Reader {
	// A text is a known text and one more byte.
	var table [1 << lzwWide]struct {
		before      int
		first, last byte
		length      int
	}
	for i := range lzwClear {
		table[i].first, table[i].last, table[i].length = byte(i), byte(i), 1
	}
	var bits uint32
	var space []byte // The place for a text. The reader copies the text before it asks for the next one.
	have, width, next, previous := 0, lzwBits, lzwFirst, -1
	return &groups{next: func() ([]byte, error) {
		for have < width {
			c, err := source.ReadByte()
			if err != nil {
				return nil, io.EOF
			}
			bits = bits<<8 | uint32(c)
			have += 8
		}
		have -= width
		code := int(bits>>have) & (1<<width - 1)
		switch code {
		case lzwClear:
			width, next, previous = lzwBits, lzwFirst, -1
			return nil, nil
		case lzwEnd:
			return nil, io.EOF
		}
		if code > next || code == next && previous < 0 || code >= lzwFirst && previous < 0 {
			return nil, ErrIO
		}
		if previous >= 0 && next < len(table) {
			c := code
			if code == next {
				c = previous // The text starts with its own first byte.
			}
			table[next].before, table[next].length = previous, table[previous].length+1
			table[next].first, table[next].last = table[previous].first, table[c].first
			if next++; next+early >= 1<<width && width < lzwWide {
				width++
			}
		} else if code == next {
			return nil, ErrIO
		}
		if table[code].length > len(space) {
			space = make([]byte, 2*table[code].length)
		}
		text := space[:table[code].length]
		for i, c := len(text)-1, code; i >= 0; i-- {
			text[i] = table[c].last
			c = table[c].before
		}
		previous = code
		return text, nil
	}}
}

// predicted adds the predictor of the filters LZWDecode and FlateDecode.
//
// Parameters:
//   - r: the decompressed bytes.
//   - parameters: the settings of the filter, or nil.
func predicted(r io.Reader, parameters *Dict) (io.Reader, error) {
	predictor := parameters.Integer("Predictor", 1)
	if predictor < 2 {
		return r, nil
	}
	colors, depth := parameters.Integer("Colors", 1), parameters.Integer("BitsPerComponent", 8)
	columns := parameters.Integer("Columns", 1)
	if colors < 1 || colors > 64 || depth < 1 || depth > 16 || columns < 1 || columns > maxString/64 {
		return nil, ErrRangeCheck
	}
	step, size := max(colors*depth/8, 1), (colors*depth*columns+7)/8
	above, row := make([]byte, size), make([]byte, size)
	return &groups{next: func() ([]byte, error) {
		kind := byte(0)
		if predictor >= 10 { // The predictors of PNG. Each row selects its own.
			var start [1]byte
			if _, err := io.ReadFull(r, start[:]); err != nil {
				return nil, err
			}
			kind = start[0]
		}
		if n, err := io.ReadFull(r, row); n == 0 {
			return nil, err
		}
		if predictor == 2 {
			if depth != 8 {
				return nil, ErrRangeCheck
			}
			for i := step; i < size; i++ {
				row[i] += row[i-step]
			}
			return append([]byte(nil), row...), nil
		}
		for i := range row {
			var left, corner int
			if i >= step {
				left, corner = int(row[i-step]), int(above[i-step])
			}
			row[i] += estimate(kind, left, int(above[i]), corner)
		}
		above, row = row, above
		return append([]byte(nil), above...), nil
	}}, nil
}

// estimate returns the value that a predictor of PNG expects for a byte.
//
// Parameters:
//   - kind: the number of the predictor.
//   - left, above, corner: the adjacent bytes.
func estimate(kind byte, left, above, corner int) byte {
	switch kind {
	case 1:
		return byte(left)
	case 2:
		return byte(above)
	case 3:
		return byte((left + above) / 2)
	case 4:
		distance := func(v int) int { return max(left+above-corner-v, v-left-above+corner) }
		if distance(left) <= distance(above) && distance(left) <= distance(corner) {
			return byte(left)
		}
		if distance(above) <= distance(corner) {
			return byte(above)
		}
		return byte(corner)
	}
	return 0
}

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

// Changed: ported to Go from coders/wbinfo.c in ImageMagick 7.1.2-39.

package wbinfo

import (
	"bytes"
	"fmt"
	"math/bits"

	"github.com/avsuite-go/picturemagic/format"
)

// maxBits is the largest number of bits in a line of a NewIcon.
const maxBits = maxSide * maxSide * 16

// bitReader reads bits from the first bit of a byte to the last bit.
type bitReader struct {
	data     []byte
	position int // The number of bits before the next bit.
	size     int // The number of bits.
}

// has tells if there are n more bits.
func (r *bitReader) has(n int) bool { return r.position+n <= r.size }

// next returns the next n bits, with n not larger than 8. Call [bitReader.has] first.
func (r *bitReader) next(n int) byte {
	i := r.position / 8
	word := uint16(r.data[i]) << 8
	if i+1 < len(r.data) {
		word |= uint16(r.data[i+1])
	}
	word <<= r.position % 8
	r.position += n
	return byte(word >> (16 - n))
}

// newIcons reads the lines of text with settings for the program, and the pictures in these lines.
func (r *reader) newIcons() error {
	size := r.Big32() // The size of a table with one address for each line, and a last address.
	count := int(max(size/4, 1) - 1)
	if r.Short() || count > maxLines || count > r.Left()/4 {
		return fmt.Errorf("lines: %w", format.ErrCorrupt)
	}
	var pictures [2][][]byte
	for range count {
		line, err := r.text()
		if err != nil || len(line) == 0 {
			return fmt.Errorf("line: %w", format.ErrCorrupt)
		}
		line, _, _ = bytes.Cut(line, []byte{0})
		for i, name := range []string{"IM1=", "IM2="} {
			if data, found := bytes.CutPrefix(line, []byte(name)); found {
				pictures[i] = append(pictures[i], data)
			}
		}
	}
	for _, lines := range pictures {
		if err := r.newIcon(lines); err != nil {
			return err
		}
	}
	return nil
}

// newIcon reads a picture from lines of text. It ignores a damaged picture.
func (r *reader) newIcon(lines [][]byte) error {
	const start = 5
	if len(lines) == 0 || len(lines[0]) < start {
		return nil
	}
	for _, line := range lines {
		if countBits(line) > maxBits {
			return nil
		}
	}
	header := lines[0][:start]
	for _, c := range header[1:] {
		if c < '!' {
			return nil
		}
	}
	width, height := int(header[1]-'!'), int(header[2]-'!')
	count := int(header[3]-'!')<<6 + int(header[4]-'!')
	if min(width, height, count) == 0 || count > 256 {
		return nil
	}
	first := readLine(lines[0][start:])
	if !first.has(count * 24) {
		return nil
	}
	// Each line has a whole number of pixels, and then some bits that have no function.
	depth := max(bits.Len(uint(count-1)), 1)
	pixels := make([]byte, 0, width*height)
	for _, line := range lines[1:] {
		if len(pixels) == cap(pixels) {
			break
		}
		for b := readLine(line); b.has(depth) && len(pixels) < cap(pixels); {
			pixels = append(pixels, b.next(depth))
		}
	}
	if len(pixels) < cap(pixels) {
		return nil
	}
	transparent := -1
	if header[0] == 'B' {
		transparent = 0
	}
	return r.add(width, height, pixels, colors(first.data[:count*3]...), transparent)
}

// lastValue is the last character that is a value of 7 bits. Each subsequent character is a number of values that are zero.
const lastValue = 208

// countBits returns the number of bits in a line.
func countBits(line []byte) int {
	count := 0
	for _, c := range line {
		switch {
		case c > lastValue:
			count += 7 * int(c-lastValue)
		case c >= ' ':
			count += 7
		}
	}
	return count
}

// readLine changes the characters of a line into bits.
func readLine(line []byte) *bitReader {
	r := &bitReader{size: countBits(line)}
	r.data = make([]byte, r.size/8+2)
	position := 0
	for _, c := range line {
		if c < ' ' {
			continue
		}
		if c > lastValue {
			position += 7 * int(c-lastValue)
			continue
		}
		value := uint16(c - ' ')
		if c > 159 { // The values from 80 are after the characters that are not visible.
			value = uint16(c - 81)
		}
		word := value << (9 - position%8)
		r.data[position/8] |= byte(word >> 8)
		r.data[position/8+1] |= byte(word)
		position += 7
	}
	return r
}

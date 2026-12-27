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

// Changed: ported to Go from coders/gif.c in ImageMagick 7.1.2-39.

package gif

import "github.com/avsuite-go/picturemagic/format"

// Limits of the LZW compression.
const (
	maxBits  = 12           // The largest size of a code.
	maxCodes = 1 << maxBits // The largest number of codes.
	maxBlock = 255          // The largest number of bytes in a block of the file.
)

// expander reads the compressed color numbers of one image.
//
// Each code is a color, or the color sequence of an older code with one more color. The package lzw of the
// standard library is not sufficient, because damaged files must give the same result as in ImageMagick.
type expander struct {
	src     *format.Source
	block   []byte // The bytes of the block that are not in the variable bits.
	bits    uint32
	count   int // The number of bits in the variable bits.
	size    int // The number of bits of a color.
	width   int // The number of bits of a code.
	next    int // The next new code.
	started bool
	first   uint16 // The first color of the last sequence.
	last    int    // The last code.
	prefix  [maxCodes]uint16
	color   [maxCodes]uint16 // The last color of each sequence.
	stack   [maxCodes + 2]uint16
}

// newExpander returns a reader.
//
// Parameters:
//   - src: the file, at the position of the first block.
//   - size: the number of bits of a color, not more than [maxBits].
func newExpander(src *format.Source, size int) *expander {
	e := &expander{src: src, size: size}
	for i := range 1 << size {
		e.color[i] = uint16(i)
	}
	e.reset()
	return e
}

// reset removes all sequences.
func (e *expander) reset() {
	e.width, e.next, e.started = e.size+1, 1<<e.size+2, false
}

// code reads the next code. The second result is false at the end of the data.
func (e *expander) code() (int, bool) {
	for e.count < e.width {
		if len(e.block) == 0 {
			size, _ := e.src.Byte()
			if e.block = e.src.Next(int(size)); len(e.block) == 0 {
				return 0, false
			}
		}
		e.bits |= uint32(e.block[0]) << e.count
		e.block = e.block[1:]
		e.count += 8
	}
	code := e.bits & (1<<e.width - 1)
	e.bits >>= e.width
	e.count -= e.width
	return int(code), true
}

// sequence reads one code and returns its colors in the reverse order. The result is empty at the end of the image, and also if the
// data is damaged.
func (e *expander) sequence() []uint16 {
	clearCode := 1 << e.size
	code, more := e.code()
	for more && code == clearCode {
		e.reset()
		code, more = e.code()
	}
	if !more || code == clearCode+1 {
		return nil
	}
	if !e.started {
		// The first code is always one color.
		e.started, e.last, e.first = true, code, uint16(code)
		e.stack[0] = e.first
		return e.stack[:1]
	}
	n, value := 0, code
	if code >= e.next { // The sequence of this code is not complete: it is the last sequence and its first color.
		e.stack[0], n, value = e.first, 1, e.last
	}
	for ; value >= clearCode; n++ {
		if value >= maxCodes || n > maxCodes {
			return nil
		}
		e.stack[n] = e.color[value]
		value = int(e.prefix[value])
	}
	e.first = e.color[value]
	e.stack[n] = e.first
	if e.next < maxCodes {
		e.prefix[e.next], e.color[e.next] = uint16(e.last), e.first
		if e.next++; e.next >= 1<<e.width && e.width < maxBits {
			e.width++
		}
	}
	e.last = code
	return e.stack[:n+1]
}

// expand reads the color numbers of an image. The result tells if all numbers are there and correct.
//
// Parameters:
//   - dst: receives one number for each pixel.
//   - colors: the number of colors in the palette, not more than 256.
func (e *expander) expand(dst []byte, colors int) bool {
	for len(dst) > 0 {
		reversed := e.sequence()
		if len(reversed) == 0 {
			return false
		}
		for i := len(reversed) - 1; i >= 0 && len(dst) > 0; i-- {
			if int(reversed[i]) >= colors {
				return false
			}
			dst[0] = byte(reversed[i])
			dst = dst[1:]
		}
	}
	return true
}

// tableBits selects the size of the table in [compressor]. The table is four times as large as necessary, to prevent long searches.
const tableBits = maxBits + 2

// compressor writes the compressed color numbers of one image.
type compressor struct {
	out   []byte // The file.
	start int    // The position of the size byte of the current block.
	bits  uint64
	count int // The number of bits in the variable bits.
	size  int // The number of bits of a color.
	width int // The number of bits of a code.
	next  int // The next new code.
	// table finds the code for a sequence and its next color. An element has the sequence (12 bits), the color (8 bits) and the code
	// (12 bits). A code is never 0, thus the element 0 is empty.
	table [1 << tableBits]uint32
}

// compress adds the compressed color numbers to a file. The codes are the same as those of ImageMagick.
//
// Parameters:
//   - out: the file.
//   - numbers: one color number for each pixel, in the order of the file. There must be one or more.
//   - size: the number of bits of a color, from 2 to 8.
func compress(out, numbers []byte, size int) []byte {
	clearCode := 1 << size
	c := compressor{out: append(out, 0), start: len(out), size: size, width: size + 1, next: clearCode + 2}
	c.write(clearCode)
	last := int(numbers[0])
search:
	for _, number := range numbers[1:] {
		key := uint32(last)<<8 | uint32(number)
		i := key * 0x9E3779B1 >> (32 - tableBits)
		for ; c.table[i] != 0; i = (i + 1) % (1 << tableBits) {
			if c.table[i]>>maxBits == key {
				last = int(c.table[i] % maxCodes)
				continue search
			}
		}
		c.write(last)
		if c.next < maxCodes {
			c.table[i] = key<<maxBits | uint32(c.next)
			c.next++
		} else {
			clear(c.table[:])
			c.next = clearCode + 2
			c.write(clearCode)
			c.width = size + 1
		}
		last = int(number)
	}
	c.write(last)
	c.write(clearCode + 1)
	return c.end()
}

// write adds one code.
func (c *compressor) write(code int) {
	c.bits |= uint64(code) << c.count
	c.count += c.width
	for ; c.count >= 8; c.count -= 8 {
		c.add(byte(c.bits))
		c.bits >>= 8
	}
	if c.next >= 1<<c.width && c.width < maxBits {
		c.width++
	}
}

// add adds one byte, and starts a new block when the current block is full.
func (c *compressor) add(b byte) {
	c.out = append(c.out, b)
	if len(c.out)-c.start > maxBlock {
		c.out[c.start] = maxBlock
		c.start = len(c.out)
		c.out = append(c.out, 0)
	}
}

// end writes the remaining bits and the empty block after the last block. It returns the file.
func (c *compressor) end() []byte {
	if c.count > 0 {
		c.add(byte(c.bits))
	}
	if size := len(c.out) - c.start - 1; size > 0 {
		c.out[c.start] = byte(size)
		c.out = append(c.out, 0)
	}
	return c.out
}

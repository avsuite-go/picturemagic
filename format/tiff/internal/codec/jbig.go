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
	"encoding/binary"
	"fmt"

	"github.com/avsuite-go/picturemagic/format"
)

// The code in this file comes from the recommendations ITU-T T.82 (the format), T.81 (the arithmetic decoder), and T.88 (the numbers
// of the contexts). It contains no code from other programs.

// These are the options at the start of the data.
const (
	jbigTwoRows   = 0x40 // The context uses the current row and one previous row, and not two.
	jbigNewHeight = 0x20 // A marker can make the image shorter.
	jbigTypical   = 0x08 // A row can have a mark that it is equal to the previous one.
	jbigTables    = 0x07 // The options for the prediction between resolutions.
	jbigOwnTable  = 0x06 // The data have a table for this prediction.
)

// jbigTableSize is the number of bytes of the table for the prediction.
const jbigTableSize = 1728

// These are the markers after the byte 0xff.
const (
	jbigStuffed   = 0x00 // The byte 0xff is a part of the compressed data.
	jbigEnd       = 0x02 // The end of a stripe.
	jbigEndReset  = 0x03 // The end of a stripe. The next stripe does not use data from this one.
	jbigHeight    = 0x05
	jbigMovePixel = 0x06
	jbigComment   = 0x07
)

// jbigHeader is the start of the data.
type jbigHeader struct {
	FirstLayer, LastLayer, Planes, _ uint8
	Width, Height, StripeRows        uint32
	MaxX, MaxY                       uint8 // The maximum distance of the adaptive pixel.
	Order, Options                   uint8
}

// arithmeticState is one state of the estimation of a probability.
type arithmeticState struct {
	interval uint16 // The interval of the less probable value.
	less     uint8  // The next state after the less probable value. The bit 0x80 tells that the two values change their functions.
	more     uint8  // The next state after the more probable value.
}

// arithmeticStates is the table of the recommendations for the estimation.
var arithmeticStates = [113]arithmeticState{
	{0x5a1d, 129, 1}, {0x2586, 14, 2}, {0x1114, 16, 3}, {0x080b, 18, 4}, {0x03d8, 20, 5}, {0x01da, 23, 6}, {0x00e5, 25, 7},
	{0x006f, 28, 8}, {0x0036, 30, 9}, {0x001a, 33, 10}, {0x000d, 35, 11}, {0x0006, 9, 12}, {0x0003, 10, 13},
	{0x0001, 12, 13}, {0x5a7f, 143, 15}, {0x3f25, 36, 16}, {0x2cf2, 38, 17}, {0x207c, 39, 18}, {0x17b9, 40, 19},
	{0x1182, 42, 20}, {0x0cef, 43, 21}, {0x09a1, 45, 22}, {0x072f, 46, 23}, {0x055c, 48, 24}, {0x0406, 49, 25},
	{0x0303, 51, 26}, {0x0240, 52, 27}, {0x01b1, 54, 28}, {0x0144, 56, 29}, {0x00f5, 57, 30}, {0x00b7, 59, 31},
	{0x008a, 60, 32}, {0x0068, 62, 33}, {0x004e, 63, 34}, {0x003b, 32, 35}, {0x002c, 33, 9}, {0x5ae1, 165, 37},
	{0x484c, 64, 38}, {0x3a0d, 65, 39}, {0x2ef1, 67, 40}, {0x261f, 68, 41}, {0x1f33, 69, 42}, {0x19a8, 70, 43},
	{0x1518, 72, 44}, {0x1177, 73, 45}, {0x0e74, 74, 46}, {0x0bfb, 75, 47}, {0x09f8, 77, 48}, {0x0861, 78, 49},
	{0x0706, 79, 50}, {0x05cd, 48, 51}, {0x04de, 50, 52}, {0x040f, 50, 53}, {0x0363, 51, 54}, {0x02d4, 52, 55},
	{0x025c, 53, 56}, {0x01f8, 54, 57}, {0x01a4, 55, 58}, {0x0160, 56, 59}, {0x0125, 57, 60}, {0x00f6, 58, 61},
	{0x00cb, 59, 62}, {0x00ab, 61, 63}, {0x008f, 61, 32}, {0x5b12, 193, 65}, {0x4d04, 80, 66}, {0x412c, 81, 67},
	{0x37d8, 82, 68}, {0x2fe8, 83, 69}, {0x293c, 84, 70}, {0x2379, 86, 71}, {0x1edf, 87, 72}, {0x1aa9, 87, 73},
	{0x174e, 72, 74}, {0x1424, 72, 75}, {0x119c, 74, 76}, {0x0f6b, 74, 77}, {0x0d51, 75, 78}, {0x0bb6, 77, 79},
	{0x0a40, 77, 48}, {0x5832, 208, 81}, {0x4d1c, 88, 82}, {0x438e, 89, 83}, {0x3bdd, 90, 84}, {0x34ee, 91, 85},
	{0x2eae, 92, 86}, {0x299a, 93, 87}, {0x2516, 86, 71}, {0x5570, 216, 89}, {0x4ca9, 95, 90}, {0x44d9, 96, 91},
	{0x3e22, 97, 92}, {0x3824, 99, 93}, {0x32b4, 99, 94}, {0x2e17, 93, 86}, {0x56a8, 223, 96}, {0x4f46, 101, 97},
	{0x47e5, 102, 98}, {0x41cf, 103, 99}, {0x3c3d, 104, 100}, {0x375e, 99, 93}, {0x5231, 105, 102}, {0x4c0f, 106, 103},
	{0x4639, 107, 104}, {0x415e, 103, 99}, {0x5627, 233, 106}, {0x50e7, 108, 107}, {0x4b85, 109, 103}, {0x5597, 110, 109},
	{0x504f, 111, 107}, {0x5a10, 238, 111}, {0x5522, 112, 109}, {0x59eb, 240, 111},
}

// arithmeticDecoder reads bits that have an estimated probability.
type arithmeticDecoder struct {
	src      []byte
	code     uint32 // The high 16 bits are the position in the interval.
	interval uint32
	have     int         // The number of bits in the low part of code that are from src.
	states   [1024]uint8 // For each context, the number of the state. The bit 0x80 is the more probable value.
}

// start starts with new data, but it keeps the probabilities.
//
// Parameters:
//   - src: the data.
func (d *arithmeticDecoder) start(src []byte) {
	d.src, d.interval, d.have = src, 1<<16, 0
	d.code = d.next() << 24
	d.code |= d.next() << 16
}

// next returns the next byte. After the end of the data, the bytes are 0.
func (d *arithmeticDecoder) next() uint32 {
	if len(d.src) == 0 {
		return 0
	}
	v := d.src[0]
	d.src = d.src[1:]
	return uint32(v)
}

// bit reads one bit.
//
// Parameters:
//   - context: the number of the probability.
func (d *arithmeticDecoder) bit(context int) uint8 {
	state := d.states[context]
	entry := &arithmeticStates[state&0x7f]
	value, size := state>>7, uint32(entry.interval)
	d.interval -= size
	var isLess bool
	if d.code>>16 < d.interval {
		if d.interval >= 0x8000 {
			return value
		}
		isLess = d.interval < size // The two values change their intervals if the first one is smaller.
	} else {
		isLess = d.interval >= size
		d.code -= d.interval << 16
		d.interval = size
	}
	if isLess {
		d.states[context] = state&0x80 ^ entry.less
		value ^= 1
	} else {
		d.states[context] = state&0x80 | entry.more
	}
	for d.interval < 0x8000 {
		if d.have == 0 {
			d.code |= d.next() << 8
			d.have = 8
		}
		d.interval <<= 1
		d.code <<= 1
		d.have--
	}
	return value
}

// jbigMargin is the number of white pixels at each side of a row. It is the maximum distance of the adaptive pixel.
const jbigMargin = 128

// jbigDecoder has the data that stay valid from one row to the next one.
type jbigDecoder struct {
	arithmeticDecoder
	width    int
	twoRows  bool
	typical  bool      // The rows have marks.
	unequal  uint8     // 1 tells that the previous row is not equal to the one before it.
	rows     [3][]byte // The current row and the two previous ones, with one byte for each pixel.
	distance int       // The distance of the adaptive pixel to the left. 0 is for its standard position in the previous row.
}

// reset removes all knowledge of the previous rows.
func (d *jbigDecoder) reset() {
	d.states = [1024]uint8{}
	d.unequal, d.distance = 1, 0
	for i := range d.rows {
		d.rows[i] = make([]byte, d.width+2*jbigMargin)
	}
}

// row reads the next row into the first element of rows.
func (d *jbigDecoder) row() {
	d.rows[0], d.rows[1], d.rows[2] = d.rows[2], d.rows[0], d.rows[1]
	if d.typical {
		// These are the contexts for the mark in T.82, with the numbers of T.88.
		context := 0x0e5
		if d.twoRows {
			context = 0x195
		}
		d.unequal ^= d.bit(context) ^ 1
		if d.unequal == 0 {
			copy(d.rows[0], d.rows[1])
			return
		}
	}
	row, above, top := d.rows[0], d.rows[1], d.rows[2]
	adaptive, offset := above, 2
	if d.distance > 0 {
		adaptive, offset = row, -d.distance
	}
	// In a context, the oldest row has the high bits, and the pixel before the current one has the low bit. The variables have the
	// pixels of one row. Thus each step of the loop only adds one pixel to each of them.
	const start = jbigMargin
	current := 0
	if d.twoRows {
		// Five pixels of the previous row, the adaptive pixel, and four pixels of the current row.
		previous := int(above[start])
		for x := start; x < start+d.width; x++ {
			previous = previous<<1&0x1f | int(above[x+1])
			row[x] = d.bit(previous<<5 | int(adaptive[x+offset])<<4 | current)
			current = current<<1&0xf | int(row[x])
		}
		return
	}
	// Three pixels of the oldest row, four pixels of the previous row, the adaptive pixel, and two pixels of the current row.
	previous, oldest := int(above[start]), int(top[start])
	for x := start; x < start+d.width; x++ {
		previous = previous<<1&0xf | int(above[x+1])
		oldest = oldest<<1&0x7 | int(top[x+1])
		row[x] = d.bit(oldest<<7 | previous<<3 | int(adaptive[x+offset])<<2 | current)
		current = current<<1&0x3 | int(row[x])
	}
}

// jbigStripe is a stripe of the compressed data.
type jbigStripe struct {
	data     []byte // The data for the arithmetic decoder.
	reset    bool   // The next stripe does not use data from this one.
	moveRow  int    // The row of the stripe where the distance of the adaptive pixel changes, or -1.
	distance int
}

// nextStripe finds the end of a stripe and reads the markers before it.
//
// Parameters:
//   - src: the data. The function returns the data after the stripe.
//   - h: the header. A marker can change its height.
func nextStripe(src []byte, h *jbigHeader) (stripe jbigStripe, rest []byte, err error) {
	stripe.moveRow = -1
	for len(src) >= 2 && src[0] == 0xff {
		size := 2
		switch src[1] {
		case jbigStuffed, jbigEnd, jbigEndReset:
			size = 0
		case jbigHeight:
			size = 6
		case jbigMovePixel:
			size = 8
		case jbigComment:
			if len(src) >= 6 {
				size = 6 + int(binary.BigEndian.Uint32(src[2:]))
			}
		default:
			return stripe, nil, corrupt("a marker of the JBIG data")
		}
		if size == 0 {
			break
		}
		if size > len(src) || size < 6 {
			return stripe, nil, errShort
		}
		value := binary.BigEndian.Uint32(src[2:])
		switch src[1] {
		case jbigHeight:
			if h.Options&jbigNewHeight == 0 || value > h.Height {
				return stripe, nil, corrupt("the new height of the JBIG data")
			}
			h.Height = value
		case jbigMovePixel:
			stripe.moveRow, stripe.distance = int(value), int(src[6])
			if src[7] != 0 {
				return stripe, nil, fmt.Errorf("JBIG data with an adaptive pixel in another row: %w", format.ErrUnsupported)
			}
			if stripe.distance > min(int(h.MaxX), jbigMargin-1) || stripe.distance == 1 || stripe.distance == 2 {
				return stripe, nil, corrupt("the adaptive pixel of the JBIG data")
			}
		}
		src = src[size:]
	}
	end := 0
	for {
		i := bytes.IndexByte(src[end:], 0xff)
		if i < 0 || end+i+1 >= len(src) {
			return stripe, nil, errShort
		}
		if end += i; src[end+1] != jbigStuffed {
			break
		}
		end += 2
	}
	switch src[end+1] {
	case jbigEnd:
	case jbigEndReset:
		stripe.reset = true
	default:
		return stripe, nil, corrupt("the end of the JBIG data")
	}
	stripe.data = bytes.ReplaceAll(src[:end], []byte{0xff, jbigStuffed}, []byte{0xff})
	return stripe, src[end+2:], nil
}

// decodeJBIG reads black and white pixels. It reads files with one resolution and one bit for each pixel.
//
// Parameters:
//   - b: the block. As in the C library, the bits of the data are in the opposite order if Reversed is false.
//   - dst: the pixels.
//   - src: the compressed data.
func decodeJBIG(b *Block, dst, src []byte) error {
	if !b.Reversed {
		src = reverse(src)
	}
	var h jbigHeader
	size := binary.Size(h)
	if len(src) < size {
		return errShort
	}
	if _, err := binary.Decode(src[:size], binary.BigEndian, &h); err != nil {
		return err
	}
	src = src[size:]
	rows := len(dst) / b.RowBytes
	if b.Bits != 1 || b.Samples != 1 || h.LastLayer != 0 || h.Planes != 1 {
		return fmt.Errorf("JBIG data with several resolutions or planes: %w", format.ErrUnsupported)
	}
	if h.FirstLayer != 0 || int64(h.Width) != int64(b.Width) || h.StripeRows == 0 ||
		int64(h.Height) > int64(rows) && h.Options&jbigNewHeight == 0 {
		return corrupt("the size of the JBIG data")
	}
	if h.Options&jbigTables == jbigOwnTable {
		if len(src) < jbigTableSize {
			return errShort
		}
		src = src[jbigTableSize:]
	}
	d := jbigDecoder{width: b.Width, twoRows: h.Options&jbigTwoRows != 0, typical: h.Options&jbigTypical != 0}
	d.reset()
	for y := 0; uint32(y) < min(uint32(rows), h.Height); {
		stripe, rest, err := nextStripe(src, &h)
		if err != nil {
			return err
		}
		src = rest
		d.start(stripe.data)
		for i := 0; i < int(h.StripeRows) && uint32(y) < min(uint32(rows), h.Height); i, y = i+1, y+1 {
			if i == stripe.moveRow {
				d.distance = stripe.distance
			}
			d.row()
			packBits(dst[y*b.RowBytes:][:b.RowBytes], d.rows[0][jbigMargin:][:b.Width])
		}
		if stripe.reset {
			d.reset()
		}
	}
	return nil
}

// packBits puts eight pixels into each byte. The first pixel is in the high bit.
//
// Parameters:
//   - dst: the bytes, which must be 0.
//   - row: the pixels, with one byte for each of them.
func packBits(dst, row []byte) {
	for i, v := range row {
		dst[i/8] |= v << (7 - i%8)
	}
}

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

// Changed: ported to Go from coders/bmp.c and coders/dib.c in ImageMagick 7.1.2-39.

package bmp

import "github.com/avsuite-go/picturemagic/format"

// expander reads the run-length compression.
//
// A pair of bytes has a count and a color. If the count is 0, the second byte is a command: 0 is the end of a row, 1 is the end of
// the image, 2 moves the position, and all others are the number of colors that follow without compression.
type expander struct {
	*format.Source
	width, height int
	half          bool // Each color has 4 bits, and not 8.
	strict        bool // Use the rules of DIB, which refuses more files but accepts an image that ends too soon.
}

// expand returns one color number for each pixel, in the order of the file. The second result tells if the data is correct.
func (e *expander) expand() ([]byte, bool) {
	pixels := make([]byte, e.width*e.height)
	p, x := 0, 0
	for y := 0; y < e.height && p < len(pixels); {
		count, more := e.Byte()
		if !more {
			break
		}
		value, more := e.Byte()
		if !more {
			break
		}
		if count > 0 {
			n := min(int(count), len(pixels)-p)
			e.fill(pixels[p:p+n], value)
			p, x = p+n, x+n
			continue
		}
		switch value {
		case 0:
			x = 0
			y++
			p = y * e.width
		case 1:
			return pixels, e.strict || p >= len(pixels)
		case 2:
			move := e.Next(2)
			if move == nil {
				return nil, false
			}
			x, y = x+int(move[0]), y+int(move[1])
			if e.strict && (y >= e.height || x >= e.width) {
				return nil, false
			}
			p = min(y*e.width+x, len(pixels))
		default:
			n := min(int(value), len(pixels)-p)
			if !e.copy(pixels[p : p+n]) {
				return nil, false
			}
			p, x = p+n, x+n
		}
	}
	// ImageMagick reads the mark for the end of the last row or of the image, but does not examine it.
	e.Next(2)
	return pixels, p >= len(pixels)
}

// fill writes a run of pixels.
//
// Parameters:
//   - dst: the pixels.
//   - value: the color, or two colors with 4 bits that alternate.
func (e *expander) fill(dst []byte, value byte) {
	pair := [2]byte{value, value}
	if e.half {
		pair = [2]byte{value >> 4, value & 15}
	}
	for i := range dst {
		dst[i] = pair[i&1]
	}
}

// copy reads pixels that have no compression. The number of bytes in the file is even. The result tells if the file has all bytes.
func (e *expander) copy(dst []byte) bool {
	size := len(dst)
	if e.half {
		size = (size + 1) / 2
	}
	src := e.Next(size)
	if src == nil {
		return false
	}
	if e.half {
		for i := range dst {
			dst[i] = src[i/2] >> (4 - i%2*4) & 15
		}
	} else {
		copy(dst, src)
	}
	if size%2 != 0 {
		e.Next(1)
	}
	return true
}

// compress returns the pixels with run-length compression, with 8 bits for each color.
//
// Parameters:
//   - pixels: the color numbers in the order of the file.
//   - width: the number of pixels in a row.
//   - stride: the number of bytes in a row.
func compress(pixels []byte, width, stride int) []byte {
	const longest = 255
	var out []byte
	for ; len(pixels) >= stride; pixels = pixels[stride:] {
		for row := pixels[:width]; len(row) > 0; {
			n := 1
			for n < len(row) && n < longest && row[n] == row[0] {
				n++
			}
			out = append(out, byte(n), row[0])
			row = row[n:]
		}
		out = append(out, 0, 0)
	}
	return append(out, 0, 1)
}

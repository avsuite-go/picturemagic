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

// Changed: ported to Go from coders/wpg.c in ImageMagick 7.1.2-39.

package wpg

import (
	"github.com/avsuite-go/picturemagic/format/internal/indexed"
	"github.com/avsuite-go/picturemagic/format/internal/rows"
	"github.com/avsuite-go/picturemagic/raster"
)

// trueColor is the number of bits for pixels without a palette.
const trueColor = 24

// canvas is a picture that receives its bytes from left to right and from top to bottom.
type canvas struct {
	*raster.Image
	bits    int
	painter *indexed.Painter // It is nil for pixels without a palette.
	buffer  []byte           // The bytes of the current row. After the end of a row, it has the bytes of the last row.
	numbers []byte           // The numbers of the colors in a row.
	x, y    int              // The position of the next byte.
}

// full tells if the picture has all rows.
func (c *canvas) full() bool { return c.y >= c.Height() }

// put adds bytes. It ignores the bytes after the end of the picture.
//
// Parameters:
//   - data: the bytes.
func (c *canvas) put(data ...byte) {
	for len(data) > 0 && !c.full() {
		n := copy(c.buffer[c.x:], data)
		data = data[n:]
		if c.x += n; c.x == len(c.buffer) {
			c.x = 0
			c.paint()
		}
	}
}

// repeat adds a byte several times.
//
// Parameters:
//   - b: the byte.
//   - count: the number of bytes.
func (c *canvas) repeat(b byte, count int) {
	for range count {
		c.put(b)
	}
}

// paint writes the bytes in the buffer to the next row.
func (c *canvas) paint() {
	if c.full() {
		return
	}
	if c.painter == nil {
		rows.RGB.Read(c.Image, c.y, c.buffer)
	} else {
		indexed.Unpack(c.numbers, c.buffer, c.bits)
		indexed.Paint(c.painter, c.Row(c.y), c.numbers)
	}
	c.y++
}

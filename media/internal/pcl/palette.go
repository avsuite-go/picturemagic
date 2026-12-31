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
	"encoding/binary"
	"math"
	"slices"
)

// These are the color spaces of a palette. The package uses the other spaces of the language as RGB.
const (
	spaceRGB = 0
	spaceCMY = 1
)

// These are the ways to encode the pixels of a picture.
const (
	indexByPlane = iota
	indexByPixel
	colorByPlane
	colorByPixel
)

// palette has the colors for pictures and texts, and tells how the pixels of pictures select them.
type palette struct {
	list      [][3]byte // It has a color for each combination of the bits.
	space     int
	encoding  int
	bits      int        // The number of bits of an index.
	low, high [3]float64 // The values of the components for the smallest and the largest intensity.
	fixed     bool       // The document cannot change the colors.
	gray      bool       // The page has only levels of gray.
}

// newPalette makes a palette with the usual colors.
//
// Parameters:
//   - space: the color space.
//   - bits: the number of bits of an index. The value 0 selects a palette with white and black.
func newPalette(space, bits int) palette {
	p := palette{space: space, bits: max(bits, 1), high: [3]float64{math.MaxUint8, math.MaxUint8, math.MaxUint8}}
	p.list = make([][3]byte, 1<<p.bits)
	switch {
	case bits <= 1:
		p.list[0] = white
	case bits == 2 && space == spaceRGB:
		p.list = [][3]byte{black, {255, 0, 0}, {0, 255, 0}, white}
	case bits == 2:
		p.list = [][3]byte{white, {0, 255, 255}, {255, 0, 255}, black}
	default:
		for i := range min(len(p.list), 8) {
			for c := range 3 {
				if (i>>c&1 != 0) == (space == spaceRGB) {
					p.list[i][c] = math.MaxUint8
				}
			}
		}
	}
	return p
}

// inkPalette returns the palette for four planes: black, cyan, magenta and yellow.
func inkPalette() palette {
	p := newPalette(spaceCMY, 4)
	colors := newPalette(spaceCMY, 3).list
	for i := range p.list {
		p.list[i] = colors[i>>1]
		if i&1 != 0 {
			p.list[i] = black
		}
	}
	p.fixed = true
	return p
}

// readPalette reads the command "Configure Image Data".
//
// Parameters:
//   - data: the color space, the encoding of the pixels, the numbers of bits, and possibly the limits of the components.
func readPalette(data []byte) (palette, bool) {
	const short, long = 6, 18
	if len(data) < short || data[1] > colorByPixel {
		return palette{}, false
	}
	space, encoding, bits := spaceRGB, int(data[1]), int(data[2])
	if data[0] == spaceCMY {
		space = spaceCMY
	}
	if encoding == colorByPlane || encoding == colorByPixel {
		bits = 8 // The palette is only for texts and rectangles.
	}
	if bits < 1 || bits > 8 {
		return palette{}, false
	}
	p := newPalette(space, bits)
	if encoding == colorByPlane {
		p.list = newPalette(space, 3).list
	}
	p.encoding = encoding
	for c := range 3 {
		if n := data[3+c]; n >= 1 && n <= 16 {
			p.high[c] = math.Ldexp(1, int(n)) - 1
		}
	}
	if len(data) >= long && data[0] <= 2 {
		for c := range 3 {
			high, low := int16(binary.BigEndian.Uint16(data[6+2*c:])), int16(binary.BigEndian.Uint16(data[12+2*c:]))
			if high != low {
				p.high[c], p.low[c] = float64(high), float64(low)
			}
		}
	}
	return p, true
}

// at returns a color of the palette. As in a printer, only the last bits of a number that is too large are important.
func (p *palette) at(index int) [3]byte {
	return p.shown(p.list[index&(len(p.list)-1)])
}

// shown changes a color to gray if the page has only levels of gray.
func (p *palette) shown(c [3]byte) [3]byte {
	if p.gray {
		v := byte((299*int(c[0]) + 587*int(c[1]) + 114*int(c[2]) + 500) / 1000)
		return [3]byte{v, v, v}
	}
	return c
}

// put changes a color of the palette.
//
// Parameters:
//   - index: the number of the color.
//   - components: the values in the units of the document.
func (p *palette) put(index int, components [3]float64) {
	if p.fixed || index >= len(p.list) {
		return
	}
	p.list = slices.Clone(p.list) // Other settings can have the same list.
	for c, v := range components {
		v = min(max((v-p.low[c])/(p.high[c]-p.low[c]), 0), 1)
		if p.space == spaceCMY {
			v = 1 - v
		}
		p.list[index][c] = byte(math.Round(v * math.MaxUint8))
	}
}

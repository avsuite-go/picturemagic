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

// Changed: ported to Go from coders/png.c in ImageMagick 7.1.2-39.

package png

import (
	"math"
	"slices"

	"github.com/avsuite-go/picturemagic/raster"
)

// These are the positions in a [pixel].
const (
	red = iota
	green
	blue
	alpha
)

// pixel has red, green, blue and alpha.
type pixel [4]float32

// isGray tells if the three color components are equal.
func (p *pixel) isGray() bool { return p[red] == p[green] && p[red] == p[blue] }

// isBlackOrWhite tells if the first component has the lowest or the highest intensity.
func (p *pixel) isBlackOrWhite() bool { return p[red] == 0 || p[red] == raster.Max }

// sameColor tells if two pixels are equal without their alpha.
func (p *pixel) sameColor(q *pixel) bool {
	return p[red] == q[red] && p[green] == q[green] && p[blue] == q[blue]
}

// pixelReader gives the pixels of an image. The image can have one or three color channels, and possibly has no alpha channel.
type pixelReader struct {
	m       *raster.Image
	offsets [4]int // The position of each component in a pixel of the image. It is negative for a missing alpha channel.
	size    int    // The number of samples of a pixel.
	round   bool   // Round the samples to 8 bits.
}

// newPixelReader returns a reader for an image.
//
// Parameters:
//   - m: the image.
//   - round: tells that the reader rounds the samples to 8 bits.
func newPixelReader(m *raster.Image, round bool) pixelReader {
	r := pixelReader{m: m, size: len(m.Channels()), round: round}
	r.offsets[red], r.offsets[green], r.offsets[blue] = m.ColorOffsets()
	r.offsets[alpha] = m.Offset(raster.Alpha)
	return r
}

// sample returns a sample of the image, which is possibly rounded.
func (r *pixelReader) sample(v float32) float32 {
	if r.round {
		return raster.From8(uint8(raster.ToRange(v, math.MaxUint8)))
	}
	return v
}

// read sets a pixel from the samples of the image. It does not change alpha if the image has no alpha channel.
//
// Parameters:
//   - p: the result.
//   - samples: the samples. The first one is the start of a pixel.
func (r *pixelReader) read(p *pixel, samples []float32) {
	for i, o := range r.offsets {
		if o >= 0 {
			p[i] = r.sample(samples[o])
		}
	}
}

// each calls a function for the pixels of the image, until the function returns false. It ignores a pixel that is equal to the
// pixel before it, because adjacent pixels are frequently equal.
func (r *pixelReader) each(visit func(p *pixel) bool) {
	p := pixel{alpha: raster.Max}
	for y := range r.m.Height() {
		row := r.m.Row(y)
		for x := 0; x < len(row); x += r.size {
			if x > 0 && slices.Equal(row[x:x+r.size], row[x-r.size:x]) {
				continue
			}
			r.read(&p, row[x:])
			if !visit(&p) {
				return
			}
		}
	}
}

// slots is the number of elements in the hash table of a [colorTable]. It is a power of 2.
const slots = 1 << 10

// colorTable has different pixels in the order in which the program adds them.
type colorTable struct {
	pixels []pixel
	hash   [slots]uint16 // The number of a pixel plus 1, or 0.
	last   int           // The number of the last pixel that a function found.
}

// find returns the number of a pixel. If the pixel is not in the table, the second result is false, and the first result is the
// position in the hash table for it.
func (t *colorTable) find(p *pixel) (number int, found bool) {
	if t.last < len(t.pixels) && t.pixels[t.last] == *p {
		return t.last, true // Adjacent pixels are frequently equal.
	}
	h := uint32(0)
	for _, v := range p {
		h = (h ^ math.Float32bits(v+0)) * 0x9e3779b1 // The addition changes the negative zero to zero.
		h ^= h >> 15
	}
	for h %= slots; t.hash[h] != 0; h = (h + 1) % slots {
		if i := int(t.hash[h]) - 1; t.pixels[i] == *p {
			t.last = i
			return i, true
		}
	}
	return int(h), false
}

// add adds a pixel, if it is not in the table.
func (t *colorTable) add(p *pixel) {
	if h, found := t.find(p); !found {
		t.pixels = append(t.pixels, *p)
		t.hash[h] = uint16(len(t.pixels))
	}
}

// full tells that the table has too many pixels for a palette. The program then does not add more.
func (t *colorTable) full() bool { return len(t.pixels) > largestPalette }

// largestPalette is the highest number of colors in a palette.
const largestPalette = 256

// colorCount has the different colors of an image. It selects the type of the file.
type colorCount struct {
	transparent, partial, opaque colorTable // The colors by their alpha value: 0, a value in between, and the highest value.

	color   bool // There is a color that is not gray.
	shades  bool // There is a color that is not black or white.
	palette bool // The number of colors is sufficiently small for a palette.
}

// countColors examines all pixels of one image or of several images.
func countColors(readers ...*pixelReader) *colorCount {
	c := &colorCount{}
	for _, r := range readers {
		c.add(r)
	}
	c.palette = len(c.transparent.pixels)+len(c.partial.pixels)+len(c.opaque.pixels) <= largestPalette
	return c
}

// add examines the pixels of an image.
func (c *colorCount) add(r *pixelReader) {
	hasAlpha := r.offsets[alpha] >= 0
	r.each(func(p *pixel) bool {
		t := &c.opaque
		switch p[alpha] {
		case raster.Max:
		case 0:
			t = &c.transparent
		default:
			t = &c.partial
		}
		if !t.full() {
			t.add(p)
		}
		if !c.color && !p.isGray() {
			c.color, c.shades = true, true
		}
		c.shades = c.shades || !p.isBlackOrWhite()
		// The other pixels cannot change the result if there are already too many colors.
		return hasAlpha || !c.color || !t.full()
	})
}

// table returns all colors. The colors that are not opaque are first, because the chunk tRNS then needs fewer elements.
func (c *colorCount) table() *colorTable {
	t := &colorTable{}
	for _, part := range []*colorTable{&c.transparent, &c.partial, &c.opaque} {
		for i := range part.pixels {
			t.add(&part.pixels[i])
		}
	}
	return t
}

// notOpaque returns the number of colors that are not opaque.
func (c *colorCount) notOpaque() int { return len(c.transparent.pixels) + len(c.partial.pixels) }

// oneTransparent tells if a file can have the transparent pixels without an alpha channel. This is possible if there is one
// transparent color, and no other pixel has it.
func (c *colorCount) oneTransparent() bool {
	if len(c.transparent.pixels) != 1 || len(c.partial.pixels) != 0 {
		return false
	}
	for i := range c.opaque.pixels {
		if c.opaque.pixels[i].sameColor(&c.transparent.pixels[0]) {
			return false
		}
	}
	return true
}

// grayDepth returns the number of bits that is sufficient for all colors if they are gray: 1, 2, 4 or 8.
func (c *colorCount) grayDepth(colors *colorTable) int {
	depth := 1
	if len(colors.pixels) > 16 {
		return 8
	}
	for _, p := range colors.pixels {
		// A value with less bits is correct if the 8 bits are the same bits again and again.
		for v := raster.To8(p[red]); depth < 8 && v != v>>(8-depth)*uint8(255/raster.DepthMax(depth)); {
			depth *= 2
		}
	}
	return depth
}

// fits8 tells if 8 bits are sufficient for the colors of all pixels and for the background.
func fits8(r *pixelReader) bool {
	fits := func(v float32) bool { return raster.From8(raster.To8(v)) == v }
	if b := r.m.Background; !fits(b.Red) || !fits(b.Green) || !fits(b.Blue) {
		return false
	}
	result := true
	r.each(func(p *pixel) bool {
		result = fits(p[red]) && fits(p[green]) && fits(p[blue])
		return result
	})
	return result
}

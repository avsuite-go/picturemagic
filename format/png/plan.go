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
	"fmt"
	"math"

	"github.com/avsuite-go/picturemagic/raster"
)

// plan tells how the writer stores the pixels.
type plan struct {
	header
	colors      *colorTable // The palette, or nil.
	transparent []byte      // The contents of the chunk tRNS, or nil.
	background  []byte      // The contents of the chunk bKGD, or nil.
}

// makePlan selects the smallest type and depth that do not lose data, or those that the user wants.
//
// Parameters:
//   - readers: the readers for the pixels. The images have the same size and the same channels.
//   - s: the settings.
//   - depth: the number of bits that is sufficient for the samples, 8 or 16.
func makePlan(readers []*pixelReader, s *settings, depth int) (*plan, error) {
	r := readers[0]
	p := &plan{header: header{width: r.m.Width(), height: r.m.Height(), interlaced: s.interlaced}}
	if s.depth != 0 {
		depth = s.depth
	}
	want := s.colorType
	if depth < 8 && (want == typeRGB || want == typeRGBA) {
		return nil, fmt.Errorf("the type %d with %d bits: %w", want, depth, errChoice)
	}
	if want == typeRGBA {
		p.colorType, p.depth = want, max(depth, 8)
		p.setBackground(r.m)
		return p, nil
	}
	c := countColors(readers...)
	if s.excluded["trns"] && c.notOpaque() > 0 { // Only an alpha channel can then keep the transparent pixels.
		c.palette = false
		want = typeGrayAlpha
	}
	if want == typePalette && !c.palette {
		return nil, fmt.Errorf("a palette with more than %d colors: %w", largestPalette, errChoice)
	}
	switch table := want == typeGray && c.palette && !c.color && depth <= 8 && usesTable(r.m); {
	case table:
		p.grayTable(r.m, c, s.depth)
	case want == typeGray, want == typeRGB, want == typeGrayAlpha:
		p.colorType, p.depth = want, depth
		if c.color {
			p.colorType |= bitColor
		}
		if p.colorType != typeGray {
			p.depth = max(depth, 8)
		} else if depth < 8 {
			p.depth = max(depth, c.grayDepth(c.table()))
		}
		if p.colorType&bitAlpha == 0 && c.notOpaque() > 0 {
			p.setTransparent(c.firstTransparent())
		}
	case want == typePalette:
		p.usePalette(c, s.depth)
		if !s.indexed { // ImageMagick writes the alpha values only for the names of the formats.
			p.transparent = nil
		}
	default:
		p.chooseType(c, r.offsets[alpha] >= 0, depth, s.depth)
	}
	if p.colorType == typePalette && p.depth > 8 {
		return nil, fmt.Errorf("a palette with %d bits: %w", p.depth, errChoice)
	}
	p.setBackground(r.m)
	return p, nil
}

// chooseType selects the type and the depth from the colors of the image.
//
// Parameters:
//   - c: the colors.
//   - hasAlpha: tells that the image has an alpha channel.
//   - depth: the number of bits that is sufficient.
//   - wanted: the number of bits that the user wants, or 0.
func (p *plan) chooseType(c *colorCount, hasAlpha bool, depth, wanted int) {
	if c.color {
		p.colorType = typeRGB
	}
	if !c.palette {
		if hasAlpha {
			p.colorType |= bitAlpha
		}
		if p.depth = max(depth, 8); p.colorType == typeGray && !c.shades {
			p.depth = max(1, wanted)
		}
		return
	}
	single := c.oneTransparent()
	if c.notOpaque() > 0 && !single {
		p.colorType |= bitAlpha
	}
	if p.colorType != typeGray || c.shades || hasAlpha {
		p.depth = depth
	}
	if p.depth = max(p.depth, wanted, 1); p.colorType != typeGray {
		p.depth = max(p.depth, 8)
	}
	switch {
	case !c.color:
		if p.depth <= 8 {
			p.depth = 8
			if colors := c.table(); p.colorType == typeGray {
				p.depth = max(c.grayDepth(colors), wanted)
			}
		}
	case p.depth <= 8:
		if wanted != 0 {
			wanted = p.depth
		}
		p.usePalette(c, wanted)
		return
	}
	if single {
		p.setTransparent(c.firstTransparent().shortened(p.depth))
	}
}

// usePalette selects a palette. The number of bits is as small as possible, or that which the user wants.
//
// Parameters:
//   - c: the colors.
//   - wanted: the number of bits that the user wants, or 0.
func (p *plan) usePalette(c *colorCount, wanted int) {
	p.colorType, p.colors = typePalette, c.table()
	p.depth = 1
	for 1<<p.depth < len(p.colors.pixels) {
		p.depth *= 2
	}
	p.depth = max(p.depth, wanted)
	for _, color := range p.colors.pixels[:c.notOpaque()] {
		p.transparent = append(p.transparent, raster.To8(color[alpha]))
	}
}

// firstTransparent returns the first transparent color, or black if there is none.
func (c *colorCount) firstTransparent() pixel {
	if len(c.transparent.pixels) == 0 {
		return pixel{}
	}
	return c.transparent.pixels[0]
}

// shortened returns the color of a table for a file with a depth.
func (p pixel) shortened(depth int) pixel {
	for i, v := range p {
		n := raster.To16(v)
		if depth <= 8 {
			n &= math.MaxUint8
		}
		p[i] = float32(n)
	}
	return p
}

// usesTable tells if ImageMagick has a table of colors for an image. It then selects the depth from the table, even if the user
// wants the type gray, and it does not decrease the number of colors.
func usesTable(m *raster.Image) bool {
	return m.Has(raster.Index) || m.Space.IsGray() && (m.Depth < 8 || m.Depth == 8 && !m.Has(raster.Alpha))
}

// grayTable selects the depth for a gray image that has a table of colors.
//
// Parameters:
//   - m: the image.
//   - c: the colors.
//   - wanted: the number of bits that the user wants, or 0.
func (p *plan) grayTable(m *raster.Image, c *colorCount, wanted int) {
	p.depth = c.grayDepth(c.table())
	for !m.Has(raster.Index) && p.depth < m.Depth { // The table has all gray levels of the depth.
		p.depth *= 2
	}
	p.depth = max(p.depth, wanted)
	if c.notOpaque() > 0 {
		p.setTransparent(c.firstTransparent().shortened(p.depth))
	}
}

// setTransparent sets the color of the transparent pixels for a file without a palette.
func (p *plan) setTransparent(color pixel) {
	var values []uint16
	for _, v := range color[:1+p.colorType&bitColor] {
		value := uint16(max(0, min(v, raster.Max)))
		if p.depth == 8 {
			value &= math.MaxUint8 // The two bytes of a sample with 8 bits are equal.
		}
		values = append(values, value)
	}
	if p.depth < 8 {
		high := raster.DepthMax(p.depth)
		values[0] = uint16(float64(high)/math.MaxUint8*float64(values[0]) + .5)
		if uint64(values[0]) > high { // The user wants fewer bits than necessary.
			return
		}
	}
	p.transparent = put16(values...)
}

// stored returns the integer in the file for a sample.
func (p *plan) stored(v float32) uint16 {
	if p.depth == 16 {
		return raster.To16(v)
	}
	return uint16(raster.To8(v) >> (8 - p.depth))
}

// setBackground sets the background. It is the color for programs that cannot show transparent pixels.
func (p *plan) setBackground(m *raster.Image) {
	b := &m.Background
	switch {
	case p.colorType == typePalette:
		for i := range p.colors.pixels {
			if c := (&pixel{b.Red, b.Green, b.Blue}); c.sameColor(&p.colors.pixels[i]) {
				p.background = []byte{byte(i)}
				return
			}
		}
	case p.colorType&bitColor != 0:
		p.background = put16(p.stored(b.Red), p.stored(b.Green), p.stored(b.Blue))
	case p.depth >= 8:
		p.background = put16(p.stored(b.Green))
	default:
		high := float64(raster.DepthMax(p.depth))
		light := raster.To16(float32(raster.Luma(b.Red, b.Green, b.Blue) + .5))
		p.background = put16(uint16(high / raster.Max * float64(light)))
	}
}

// palette returns the contents of the chunk PLTE.
func (p *plan) palette() (data []byte) {
	for i := range p.colors.pixels {
		for _, v := range p.colors.pixels[i][:alpha] {
			data = append(data, raster.To8(v))
		}
	}
	return data
}

// packer returns a function that writes the rows of the file without a filter. The function uses its own memory, thus each
// goroutine needs a different function.
func (p *plan) packer(r *pixelReader) packer {
	sources := map[uint8][]int{
		typeGray: r.offsets[:1], typeRGB: r.offsets[:3], typeGrayAlpha: {r.offsets[red], r.offsets[alpha]}, typeRGBA: r.offsets[:],
	}[p.colorType]
	m := r.m
	switch {
	case p.colorType == typePalette:
		colors, line := *p.colors, make([]byte, p.width)
		return func(dst []byte, from pass, y int) {
			row, n := m.Row(from.y+y*from.stepY), 0
			color := pixel{alpha: raster.Max}
			for x := from.x; x < p.width; x += from.stepX {
				r.read(&color, row[x*r.size:])
				i, _ := colors.find(&color)
				line[n] = byte(i)
				n++
			}
			packBits(dst, line[:n], p.depth)
		}
	case p.depth < 8:
		line := make([]byte, p.width)
		return func(dst []byte, from pass, y int) {
			row, n := m.Row(from.y+y*from.stepY), 0
			for x := from.x; x < p.width; x += from.stepX {
				line[n] = byte(p.stored(row[x*r.size+sources[0]]))
				n++
			}
			packBits(dst, line[:n], p.depth)
		}
	case p.depth == 16:
		return func(dst []byte, from pass, y int) {
			row, step := m.Row(from.y+y*from.stepY), 2*len(sources)
			for i, source := range sources {
				for at, x := 2*i, from.x; x < p.width; at, x = at+step, x+from.stepX {
					v := uint16(raster.Max)
					if source >= 0 {
						v = raster.To16(row[x*r.size+source])
					}
					dst[at], dst[at+1] = byte(v>>8), byte(v)
				}
			}
		}
	default:
		return func(dst []byte, from pass, y int) {
			row, step := m.Row(from.y+y*from.stepY), len(sources)
			for i, source := range sources {
				for at, x := i, from.x; x < p.width; at, x = at+step, x+from.stepX {
					if dst[at] = 255; source >= 0 {
						dst[at] = raster.To8(row[x*r.size+source])
					}
				}
			}
		}
	}
}

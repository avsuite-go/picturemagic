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

	"github.com/avsuite-go/picturemagic/media/internal/shape"
)

// These are the colors that have a special function.
var (
	white = [3]byte{math.MaxUint8, math.MaxUint8, math.MaxUint8}
	black = [3]byte{}
)

// drawing has the settings for colors and patterns.
type drawing struct {
	colors        palette
	stack         []palette
	foreground    [3]byte
	component     [3]float64 // The values for the next color of the palette.
	sourceOpaque  bool       // The white pixels of pictures hide the page.
	patternOpaque bool       // The white pixels of patterns hide the page.
	operation     int        // The number of the logical operation between the page, the source and the pattern.
	pattern       pattern    // The pattern for texts, pictures and lines.
	patternID     int
	reference     *shape.Point // The position of the first pixel of the patterns on the PDF page, or nil for the usual one.
	size          shape.Point  // The size of the next rectangle.
}

// pattern selects a pattern.
type pattern struct {
	kind int // One of the constants below.
	id   int
}

// These are the kinds of patterns.
const (
	solid = iota
	whiteOnly
	shade
	hatch
	stored
	current // Only for rectangles.
)

// usualOperation paints the pixels of the pattern where the source is black.
const usualOperation = 252

// newDrawing returns the settings at the start of a document.
func newDrawing() drawing {
	return drawing{colors: newPalette(spaceRGB, 0), operation: usualOperation}
}

// operate changes a color with a logical operation. The second result is false if the operation does not change the page.
//
// An operation has a bit for each combination of the pattern, the source and the page. The source is black for all painted pixels.
//
// Parameters:
//   - operation: the number of the operation.
//   - i: the color.
func operate(operation int, i ink) (ink, bool) {
	const patternBit, pageBit = 4, 1
	result := func(pattern, page int) bool { return operation>>(pattern*patternBit+page*pageBit)&1 != 0 }
	light, dark := result(1, 0), result(0, 0)
	switch {
	case !result(1, 0) && result(1, 1) && !result(0, 0) && result(0, 1):
		return i, false
	case light != result(1, 1) || dark != result(0, 1): // A PDF file has no such operations.
		return i, true
	}
	if i.tile != nil {
		return i, true
	}
	for c, v := range i.color {
		switch {
		case light && dark:
			i.color[c] = math.MaxUint8
		case !light && !dark:
			i.color[c] = 0
		case dark:
			i.color[c] = math.MaxUint8 - v
		}
	}
	return i, true
}

// tile is a pattern of the document. Its pixels are bits for the current color, or colors.
type tile struct {
	width, height int
	resolution    shape.Point // The number of pixels in an inch.
	bits          []byte      // The value 1 for each pixel with the current color.
	colors        [][3]byte   // It is nil if the pattern has only bits.
	permanent     bool
}

// shades has the largest number for each level of gray, and the part of the area that is black.
var shades = []struct {
	id   int
	part float64
}{{2, 0.02}, {10, 0.1}, {20, 0.15}, {35, 0.3}, {55, 0.45}, {80, 0.7}, {99, 0.9}}

// shadeOf returns the part of an area that is black.
//
// Parameters:
//   - id: the number of the shade, in percent.
func shadeOf(id int) float64 {
	for _, s := range shades {
		if id <= s.id {
			return s.part
		}
	}
	return 1
}

// hatchTile makes a pattern with lines.
//
// Parameters:
//   - id: the number of the pattern, from 1 to 6.
func hatchTile(id int) *tile {
	const size, thick = 16, 2
	t := &tile{width: size, height: size, resolution: shape.Pt(150, 150), bits: make([]byte, size*size)}
	for y := range size {
		for x := range size {
			across, down := y%size < thick, x%size < thick
			up, falling := (x+y)%size < thick+1, (x-y+size)%size < thick+1
			if [6]bool{across, down, up, falling, across || down, up || falling}[id-1] {
				t.bits[y*size+x] = 1
			}
		}
	}
	return t
}

// ink returns the color for a pattern.
//
// Parameters:
//   - q: the pattern.
//   - flat: the result is a color and not a pattern.
func (p *printer) ink(q pattern, flat bool) ink {
	i := ink{color: p.foreground, alpha: 1}
	switch q.kind {
	case whiteOnly:
		i.color = white
	case shade:
		return p.mix(i, shadeOf(q.id), p.patternOpaque)
	}
	if t := p.tileOf(q); t != nil && flat {
		return p.average(t, i, p.patternOpaque)
	} else if t != nil {
		at := p.reference
		if at == nil { // The usual position is the first one below the top margin.
			_, _, m := p.frame()
			corner := m.Apply(shape.Pt(0, p.top))
			at = &corner
		}
		return p.tileInk(t, i, *at, p.patternOpaque)
	}
	return i
}

// tileOf returns the pixels of a pattern, or nil if it has no pixels.
func (p *printer) tileOf(q pattern) *tile {
	switch {
	case q.kind == stored:
		return p.stored[q.id]
	case q.kind == hatch && q.id >= 1 && q.id <= 6:
		return hatchTile(q.id)
	}
	return nil
}

// mix returns a lighter color.
//
// Parameters:
//   - i: the color.
//   - part: the part of the area with this color.
//   - opaque: the other part is white. If it is false, this part is transparent.
func (s *sheet) mix(i ink, part float64, opaque bool) ink {
	if !opaque {
		i.alpha = part
		return i
	}
	for c, v := range i.color {
		i.color[c] = byte(math.Round(float64(v)*part + math.MaxUint8*(1-part)))
	}
	return i
}

// tileInk returns the color for a pattern with pixels.
//
// Parameters:
//   - t: the pattern.
//   - i: the color for the bits.
//   - at: the position of the first pixel on the PDF page.
//   - opaque: refer to [sheet.mix].
func (s *sheet) tileInk(t *tile, i ink, at shape.Point, opaque bool) ink {
	const visible = 4 // The smallest size of a pattern in pixels that has visible details.
	if min(float64(t.width)/t.resolution.X, float64(t.height)/t.resolution.Y)*points < visible*s.options.Pixel {
		return s.average(t, i, opaque)
	}
	i.tile, i.at, i.opaque = t, at, opaque
	return i
}

// paintTiles paints an area with a pattern.
//
// Parameters:
//   - area: the area on the PDF page.
//   - evenOdd: refer to [sheet.paint].
//   - i: the pattern.
func (s *sheet) paintTiles(area *shape.Path, evenOdd bool, i ink) error {
	const most = 1 << 23 // The largest number of pixels of the pattern in the area.
	t := i.tile
	m := shape.Matrix{points / t.resolution.X, 0, 0, -points / t.resolution.Y, i.at.X, i.at.Y}
	low, high := area.Box(shape.Identity)
	low, high = shape.Pt(max(low.X, 0), max(low.Y, 0)), shape.Pt(min(high.X, s.width), min(high.Y, s.height))
	// These are the first pixel, and the number of pixels, in each direction.
	left, top := math.Floor((low.X-i.at.X)/m[0]), math.Floor((high.Y-i.at.Y)/m[3])
	width, height := math.Ceil((high.X-low.X)/m[0])+1, math.Ceil((low.Y-high.Y)/m[3])+1
	if low.X >= high.X || low.Y >= high.Y {
		return nil
	}
	if !(width*height <= most) || !(math.Abs(left)+math.Abs(top) < 1e9) {
		return s.paint(area, evenOdd, s.average(t, i, i.opaque))
	}
	if err := s.spend(int(width * height)); err != nil {
		return err
	}
	before := s.area
	defer func() { s.area = before }()
	if err := s.limitTo(*area, evenOdd); err != nil {
		return err
	}
	// add paints all pixels with a color.
	add := func(color [3]byte, has func(k int) bool) error {
		column, row := positive(int(left), t.width), positive(int(top), t.height)
		var dots shape.Path
		dots.Dots(shape.Matrix{1, 0, 0, 1, left, top}.Then(m), int(width), int(height), func(x, y int) bool {
			return has((y+row)%t.height*t.width + (x+column)%t.width)
		})
		return s.paint(&dots, false, ink{color: color, alpha: 1})
	}
	if t.colors == nil {
		if i.opaque {
			if err := s.paint(area, evenOdd, ink{color: white, alpha: 1}); err != nil {
				return err
			}
		}
		return add(i.color, func(k int) bool { return t.bits[k] != 0 })
	}
	list := slices.Clone(t.colors)
	slices.SortFunc(list, func(a, b [3]byte) int { return slices.Compare(a[:], b[:]) })
	list = slices.Compact(list)
	const mostColors = 64
	if len(list) > mostColors {
		s.area = before
		return s.paint(area, evenOdd, s.average(t, i, i.opaque))
	}
	for _, color := range list {
		if i.opaque || color != white {
			if err := add(color, func(k int) bool { return t.colors[k] == color }); err != nil {
				return err
			}
		}
	}
	return nil
}

// positive returns the remainder of a division. The result is never negative.
func positive(a, b int) int { return (a%b + b) % b }

// average returns the average color of a pattern. Refer to [sheet.tileInk] for the parameters.
func (s *sheet) average(t *tile, i ink, opaque bool) ink {
	i.tile = nil
	count := 0
	if t.colors == nil {
		for _, b := range t.bits {
			count += int(b)
		}
	} else {
		sum := [3]int{}
		for _, color := range t.colors {
			if color == white {
				continue
			}
			count++
			for c, v := range color {
				sum[c] += int(v)
			}
		}
		for c := range sum {
			i.color[c] = byte(sum[c] / max(count, 1))
		}
	}
	return s.mix(i, float64(count)/float64(t.width*t.height), opaque)
}

// readTile reads a pattern from the document.
//
// Parameters:
//   - data: the header and the pixels.
func (p *printer) readTile(data []byte) *tile {
	const header, exact = 8, 20 // A pattern of the second kind has its own resolution.
	if len(data) < header {
		return nil
	}
	number := func(at int) int { return int(binary.BigEndian.Uint16(data[at:])) }
	t := &tile{width: number(6), height: number(4), resolution: shape.Pt(300, 300)}
	pixels := data[header:]
	if data[0] == exact && len(data) >= header+4 && number(8) > 0 && number(10) > 0 {
		t.resolution = shape.Pt(float64(number(8)), float64(number(10)))
		pixels = data[header+4:]
	}
	bits := 1
	if data[0] == 1 && data[2] == 8 {
		bits = 8
	}
	stride := (t.width*bits + 7) / 8
	const largest = 1 << 20
	if t.width == 0 || t.height == 0 || t.width*t.height > largest || stride*t.height > len(pixels) {
		return nil
	}
	if bits == 8 {
		t.colors = make([][3]byte, t.width*t.height)
		for i := range t.colors {
			t.colors[i] = p.colors.at(int(pixels[i]))
		}
		return t
	}
	t.bits = make([]byte, t.width*t.height)
	for y := range t.height {
		for x := range t.width {
			t.bits[y*t.width+x] = pixels[y*stride+x/8] >> (7 - x%8) & 1
		}
	}
	return t
}

// rectangle paints a rectangle at the cursor.
//
// Parameters:
//   - q: the pattern.
func (p *printer) rectangle(q pattern) error {
	if err := p.endUnderline(); err != nil {
		return err
	}
	width, height, m := p.frame()
	size := shape.Pt(min(p.size.X, width-p.at.X), min(p.size.Y, height-p.at.Y))
	if size.X <= 0 || size.Y <= 0 {
		return nil
	}
	i, visible := operate(p.operation, p.ink(q, false))
	if !visible {
		return nil
	}
	// A printer paints complete dots. Thus a thin line is not thinner than one of them.
	var area shape.Path
	area.Rectangle(m, p.at.X, p.at.Y, max(size.X, points/600.0), max(size.Y, points/600.0))
	return p.paint(&area, false, i)
}

// drawingCommands has the commands for colors, patterns and rectangles.
var drawingCommands = map[string]func(p *printer, c command) error{
	"*cA": func(p *printer, c command) error { p.size.X = math.Abs(c.value) * p.unit; return nil },
	"*cB": func(p *printer, c command) error { p.size.Y = math.Abs(c.value) * p.unit; return nil },
	"*cH": func(p *printer, c command) error { p.size.X = math.Abs(c.value) * decipoint; return nil },
	"*cV": func(p *printer, c command) error { p.size.Y = math.Abs(c.value) * decipoint; return nil },
	"*cG": func(p *printer, c command) error { p.patternID = c.integer(); return nil },
	"*cP": func(p *printer, c command) error {
		q := pattern{c.integer(), p.patternID}
		if q.kind == current {
			q = p.pattern
		}
		if q.kind > current {
			return nil
		}
		return p.rectangle(q)
	},
	"*cW": func(p *printer, c command) error {
		if t := p.readTile(c.data); t != nil {
			p.stored[p.patternID] = t
		}
		return nil
	},
	"*cQ": func(p *printer, c command) error {
		switch t := p.stored[p.patternID]; c.integer() {
		case 0:
			clear(p.stored)
		case 1:
			for id, t := range p.stored {
				if !t.permanent {
					delete(p.stored, id)
				}
			}
		case 2:
			delete(p.stored, p.patternID)
		case 4, 5:
			if t != nil {
				t.permanent = c.integer() == 5
			}
		}
		return nil
	},
	"*pR": func(p *printer, _ command) error {
		_, _, m := p.frame()
		at := m.Apply(p.at)
		p.reference = &at
		return nil
	},
	"*vN": func(p *printer, c command) error { p.sourceOpaque = c.value != 0; return nil },
	"*vO": func(p *printer, c command) error { p.patternOpaque = c.value != 0; return nil },
	"*vT": func(p *printer, c command) error {
		if kind := c.integer(); kind < current {
			p.pattern = pattern{kind, p.patternID}
		}
		return nil
	},
	"*vS": func(p *printer, c command) error { p.foreground = p.colors.at(c.integer()); return nil },
	"*vA": func(p *printer, c command) error { p.component[0] = c.value; return nil },
	"*vB": func(p *printer, c command) error { p.component[1] = c.value; return nil },
	"*vC": func(p *printer, c command) error { p.component[2] = c.value; return nil },
	"*vI": func(p *printer, c command) error {
		p.colors.put(c.integer(), p.component)
		p.component = [3]float64{}
		return nil
	},
	"*vW": func(p *printer, c command) error {
		if q, ok := readPalette(c.data); ok {
			p.colors = q
		}
		return nil
	},
	"*rU": func(p *printer, c command) error {
		space := spaceRGB
		if c.value < 0 {
			space = spaceCMY
		}
		switch planes := c.integer(); planes {
		case 1, 3:
			p.colors = newPalette(space, planes)
			if planes == 1 {
				p.colors = newPalette(spaceRGB, 0)
			}
			p.colors.fixed = true
		case 4:
			p.colors = inkPalette()
		}
		return nil
	},
	"*pP": func(p *printer, c command) error {
		const most = 50
		switch n := len(p.stack); {
		case c.value == 0 && n < most:
			p.stack = append(slices.Clip(p.stack), p.colors)
		case c.value == 1 && n > 0:
			p.colors, p.stack = p.stack[n-1], p.stack[:n-1]
		}
		return nil
	},
	"*lO": func(p *printer, c command) error { p.operation = c.integer() & 0xff; return nil },
	"&bM": func(p *printer, c command) error { p.colors.gray = c.value == 1; return nil },
}

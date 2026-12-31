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

// Changed: ported to Go from coders/wmf.c in ImageMagick 7.1.2-39. The functions of the library libwmf are new code.

package metafile

import (
	"encoding/base64"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/avsuite-go/picturemagic/draw"
	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/png" // The drawing contains its bitmaps as PNG.
	"github.com/avsuite-go/picturemagic/raster"
)

// These are the binary operations that are possible.
const (
	blackPen = 1
	noChange = 11
	copyPen  = 13
	whitePen = 16
)

// maxText is the largest size of the drawing.
const maxText = 1 << 28

// player does the records of a file. The result is a drawing in the language MVG with the positions of the image.
type player struct {
	*format.DecodeOptions
	context
	saved   []context
	objects []object
	page    draw.Affine // Changes positions on the page to positions on the image.
	size    draw.Point  // The size of the image.
	bounds  rectangle   // The area of all shapes.

	path      outline // The shapes between the start and the end of a path.
	isPath    bool    // The shapes become a part of the path.
	drawing   strings.Builder
	names     map[string]string // The names of the tiles for brushes, by their contents.
	isClipped bool              // The group for the current clip is open.
	fresh     bool              // The clip of the group is the current one.
}

// newPlayer returns a player.
//
// Parameters:
//   - o: the options of the reader.
//   - page: changes positions on the page to positions on the image.
//   - size: the size of the image.
func newPlayer(o *format.DecodeOptions, page draw.Affine, size draw.Point) *player {
	return &player{DecodeOptions: o, context: newContext(), page: page, size: size, names: map[string]string{}, fresh: true,
		bounds: rectangle{math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)}}
}

// line adds a line to the drawing.
func (p *player) line(text string, values ...any) {
	fmt.Fprintf(&p.drawing, text+"\n", values...)
}

// save keeps the settings.
func (p *player) save() {
	const largest = 1 << 12
	if len(p.saved) < largest {
		p.saved = append(p.saved, p.context)
	}
}

// restore returns to settings that the file saved.
//
// Parameters:
//   - number: the number of the settings, from 1. A negative number counts from the end.
func (p *player) restore(number int) {
	if number--; number < 0 {
		number += len(p.saved) + 1
	}
	if number >= 0 && number < len(p.saved) {
		p.context, p.saved, p.fresh = p.saved[number], p.saved[:number], false
	}
}

// matrix returns the matrix from the file to the image.
func (p *player) matrix() draw.Affine { return p.page.Times(p.mapping.matrix()) }

// setClip changes the area where the file can draw.
func (p *player) setClip(c clip) { p.clip, p.fresh = c, false }

// limit makes the clip smaller, to the area of some rectangles.
func (p *player) limit(list []rectangle) { p.setClip(p.clip.intersect(list)) }

// device returns the area of a rectangle in the file on the image. If the matrix turns the rectangle, the area is the box around it.
func (p *player) device(r rectangle) rectangle {
	a := p.matrix()
	corners := r.corners()
	first := a.Apply(corners[0])
	result := rectangle{first.X, first.Y, first.X, first.Y}
	for _, c := range corners[1:] {
		result.include(a.Apply(c))
	}
	return result
}

// begin starts a group for a shape. It returns false if the player only measures the shapes, or if nothing can be visible.
//
// Parameters:
//   - o: the outline of the shape on the image.
//   - margin: the width of the pen outside of the outline.
func (p *player) begin(o outline, margin float64) bool {
	o.each(func(at draw.Point) {
		if !math.IsNaN(at.X) && !math.IsNaN(at.Y) {
			p.bounds.include(draw.Point{X: at.X - margin, Y: at.Y - margin})
			p.bounds.include(draw.Point{X: at.X + margin, Y: at.Y + margin})
		}
	})
	if p.clip.polygons != nil && len(p.clip.polygons) == 0 || p.drawing.Len() > maxText {
		return false
	}
	if !p.fresh {
		p.openClip()
	}
	p.line("push graphic-context")
	return true
}

// end completes the group of a shape.
func (p *player) end() { p.line("pop graphic-context") }

// openClip starts a group for the shapes in the current clip.
func (p *player) openClip() {
	p.closeClip()
	p.fresh = true
	if p.clip.polygons == nil {
		return
	}
	var area outline
	for _, points := range p.clip.polygons {
		area = append(area, polygon(points, true)...)
	}
	name := "clip" + strconv.Itoa(len(p.names))
	p.names[name] = name
	p.line("push defs\npush clip-path \"%s\"\npush graphic-context\nclip-rule %s\npath \"%s\"\npop graphic-context\npop clip-path\npop defs",
		name, rule(p.clip.winding), area.text())
	p.line("push graphic-context\nclip-path \"url(#%s)\"", name)
	p.isClipped = true
}

// closeClip completes the group of a clip.
func (p *player) closeClip() {
	if p.isClipped {
		p.end()
		p.isClipped = false
	}
}

// centers moves areas by half a pixel. In a file, the integer positions are the corners of the pixels, but in the language MVG they are the
// centers. A line in a file is on the pixels, and then no change is necessary.
var centers = draw.Affine{SX: 1, SY: 1, TX: -0.5, TY: -0.5}

// rule returns the name of the rule for shapes that cross themselves.
func rule(winding bool) string {
	if winding {
		return "nonzero"
	}
	return "evenodd"
}

// shape draws an outline with the current pen and brush. Between the start and the end of a path, it only adds the outline to the path.
//
// Parameters:
//   - o: the outline, in units of the file.
//   - fill: use the brush.
//   - stroke: use the pen.
func (p *player) shape(o outline, fill, stroke bool) {
	if o = o.apply(p.matrix()); p.isPath {
		p.path = append(p.path, o...)
		return
	}
	p.paint(o, fill, stroke)
}

// paint draws an outline with the current pen and brush.
//
// Parameters:
//   - o: the outline on the image.
//   - fill: use the brush.
//   - stroke: use the pen.
func (p *player) paint(o outline, fill, stroke bool) {
	fill, stroke = fill && p.brush.style != noBrush, stroke && p.pen.style != noPen
	margin := 0.0
	if stroke {
		margin = p.pen.width * p.matrix().Scale() / 2
	}
	if len(o) == 0 || !fill && !stroke || p.operation == noChange || !p.begin(o, margin) {
		return
	}
	if !stroke {
		o = o.apply(centers)
	}
	if fill {
		p.line("fill-rule %s\nfill \"%s\"", rule(p.winding), p.fillName())
	} else {
		p.line("fill none")
	}
	if stroke {
		p.usePen()
	} else {
		p.line("stroke none")
	}
	p.line("path \"%s\"", o.text())
	p.end()
}

// ink returns the name of a color. A binary operation can replace the color.
func (p *player) ink(c color) string {
	switch p.operation {
	case blackPen:
		c = black
	case whitePen:
		c = white
	}
	return c.name(p.palette)
}

// usePen writes the settings of the pen.
func (p *player) usePen() {
	factor := p.matrix().Scale()
	width := max(p.pen.width*factor, 0.8) // A thinner line would be almost invisible.
	p.line("stroke \"%s\"\nstroke-width %s", p.ink(p.pen.color), number(width))
	caps, joins := []string{"round", "square", "butt"}, []string{"round", "bevel", "miter"}
	p.line("stroke-linecap %s\nstroke-linejoin %s", caps[min(p.pen.cap, 2)], joins[min(p.pen.join, 2)])
	lengths, size := dashes[p.pen.style], 1.0
	switch {
	case p.pen.style == userPen:
		lengths, size = p.pen.lengths, max(factor, 1e-3)
	case p.pen.isWide:
		size = max(width/3, 1)
	}
	if len(lengths) > 0 {
		texts := make([]string, len(lengths))
		for i, v := range lengths {
			texts[i] = number(max(v*size, 0.1))
		}
		p.line("stroke-dasharray %s", strings.Join(texts, ","))
	}
}

// fillName returns the color or the address of the tile for the brush.
func (p *player) fillName() string {
	switch p.brush.style {
	case hatchBrush:
		contents := ""
		if !p.isTransparent {
			contents = fmt.Sprintf("fill \"%s\"\nstroke none\nrectangle 0,0 8,8\n", p.ink(p.backColor))
		}
		contents += fmt.Sprintf("fill none\nstroke \"%s\"\nstroke-width 1\nstroke-antialias 0\n", p.ink(p.brush.color))
		for _, ends := range hatches[min(int(p.brush.hatch), len(hatches)-1)] {
			contents += "line " + ends + "\n"
		}
		return p.tile(contents, 8, 8)
	case tileBrush:
		if m := p.brush.tile; m != nil {
			if address, err := dataAddress(m); err == nil {
				size := fmt.Sprintf("%d,%d", m.Width(), m.Height())
				return p.tile(fmt.Sprintf("image Over 0,0 %s \"%s\"\n", size, address), m.Width(), m.Height())
			}
		}
		return p.ink(p.backColor)
	}
	return p.ink(p.brush.color)
}

// tile returns the address of a tile. The drawing has each tile only one time.
//
// Parameters:
//   - contents: the commands.
//   - width, height: the size in pixels.
func (p *player) tile(contents string, width, height int) string {
	name, found := p.names[contents]
	if !found {
		name = "tile" + strconv.Itoa(len(p.names))
		p.names[contents] = name
		p.line("push defs\npush pattern \"%s\" 0,0 %d,%d\npush graphic-context\n%spop graphic-context\npop pattern\npop defs", name, width, height, contents)
	}
	return "url(#" + name + ")"
}

// dataAddress returns an address that contains an image.
func dataAddress(m *raster.Image) (string, error) {
	var file strings.Builder
	encoder := base64.NewEncoder(base64.StdEncoding, &file)
	if err := format.Encode(encoder, []*raster.Image{m}, "PNG", nil); err != nil {
		return "", err
	}
	if err := encoder.Close(); err != nil {
		return "", err
	}
	return "data:image/png;base64," + file.String(), nil
}

// lineTo draws a line from the current position, and moves the position.
//
// Parameters:
//   - parts: the parts after the current position.
func (p *player) lineTo(parts ...part) {
	if len(parts) == 0 {
		return
	}
	if p.isPath {
		a := p.matrix()
		c := p.path.current(a.Apply(p.place))
		c.parts = append(c.parts, outline{{parts: parts}}.apply(a)[0].parts...)
	} else {
		p.paint(outline{{start: p.place, parts: parts}}.apply(p.matrix()), false, true)
	}
	last := parts[len(parts)-1]
	p.place = last[len(last)-1]
}

// moveTo moves the current position.
func (p *player) moveTo(to draw.Point) {
	if p.place = to; p.isPath {
		p.path = append(p.path, contour{start: p.matrix().Apply(to)})
	}
}

// These are the shapes from a part of an ellipse.
const (
	openArc = iota
	chordArc
	pieArc
)

// arc returns a part of an ellipse.
//
// Parameters:
//   - r: the box of the ellipse.
//   - from, to: positions on the lines from the center to the ends.
//   - clockwise: the direction for a y axis that goes down.
//   - kind: the type of the shape.
func (p *player) arc(r rectangle, from, to draw.Point, clockwise bool, kind int) outline {
	center := draw.Point{X: (r.left + r.right) / 2, Y: (r.top + r.bottom) / 2}
	radius := draw.Point{X: (r.right - r.left) / 2, Y: (r.bottom - r.top) / 2}
	angle := func(at draw.Point) float64 {
		return math.Atan2((at.Y-center.Y)/max(radius.Y, 1e-9), (at.X-center.X)/max(radius.X, 1e-9))
	}
	if a := p.matrix(); a.SX*a.SY < 0 { // The direction is that on the page.
		clockwise = !clockwise
	}
	first, last := angle(from), angle(to)
	if clockwise && last <= first {
		last += 2 * math.Pi
	} else if !clockwise && last >= first {
		last -= 2 * math.Pi
	}
	c := arc(center, radius, first, last)
	switch kind {
	case pieArc:
		c.parts = append(c.parts, part{center})
		c.closed = true
	case chordArc:
		c.closed = true
	}
	return outline{c}
}

// ellipse returns a full ellipse in a box.
func ellipse(r rectangle) outline {
	c := arc(draw.Point{X: (r.left + r.right) / 2, Y: (r.top + r.bottom) / 2}, draw.Point{X: (r.right - r.left) / 2, Y: (r.bottom - r.top) / 2},
		0, 2*math.Pi)
	c.closed = true
	return outline{c}
}

// area fills rectangles with a color or with the brush, without a line around them.
//
// Parameters:
//   - list: the areas on the image.
//   - ink: the brush.
func (p *player) area(list []rectangle, ink *brush) {
	var o outline
	for _, r := range list {
		o = append(o, polygon(r.corners(), true)...)
	}
	old := p.brush
	p.brush = ink
	p.paint(o, true, false)
	p.brush = old
}

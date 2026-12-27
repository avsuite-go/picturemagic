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

// Changed: ported to Go from SVGStartElement, SVGEndElement and SVGProcessStyleElement in coders/svg.c in ImageMagick 7.1.2-39.

package svg

import (
	"fmt"
	"math"
	"strings"
	"unicode/utf8"

	"github.com/avsuite-go/picturemagic/draw"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/internal/token"
	"github.com/avsuite-go/picturemagic/raster"
)

// resolution is the number of dots per inch. The type gives the results of the C program for the units, but a constant without a type does
// not.
var resolution = 96.0

const (
	epsilon   = 1e-12
	maxGlyphs = 65536 // The usual limit for the number of characters.
)

// box is an area.
type box struct{ x, y, width, height float64 }

// shape has the numbers of a circle, an ellipse or a radial gradient.
type shape struct{ cx, cy, major, minor, angle float64 }

// converter changes the elements of a file to commands in the language MVG.
type converter struct {
	strings.Builder
	read           func(name string) (*raster.Image, error)
	title, comment string

	text, offset, vertices string  // The values for the end of the current element.
	stopColor, address     *string // The value nil tells that there is no such attribute.
	bounds, view           box
	corner                 draw.Point // The radius of the corners of a rectangle.
	place                  draw.Point // The position of the text.
	shape                  shape
	from, to               draw.Point // The two ends of a line.
	fontSize               float64
	glyphs                 int // The number of characters that the texts can still have.

	charset string // The character set in the XML declaration.
	name    string // The name of the current element in lowercase letters, without its prefix.
	color   string // The value of the attribute "color" of the current element.
	style   bool   // The current value is from a style, and not from an attribute.
}

// newConverter returns a converter.
//
// Parameters:
//   - o: the options of the format.
//   - read: returns the image with a name. The converter uses it to make sure that the images are correct.
func newConverter(o *format.DecodeOptions, read func(string) (*raster.Image, error)) *converter {
	c := &converter{read: read, glyphs: maxGlyphs}
	if text, found := o.Defines.Get("size"); found {
		r := geometry.Rect{}
		geometry.Absolute(text, &r)
		c.bounds.width, c.bounds.height = float64(r.Width), float64(r.Height)
	}
	if text, found := o.Defines.Get("svg:max-text-glyphs"); found {
		c.glyphs = int(min(max(number.ParseSize(text), 0), math.MaxInt32))
		if strings.EqualFold(text, "unlimited") {
			c.glyphs = math.MaxInt
		}
	}
	return c
}

// line writes a command. Numbers have six digits.
//
// Parameters:
//   - text: the command, with the conversion "%v" for each value.
//   - values: the values.
func (c *converter) line(text string, values ...any) {
	for i, v := range values {
		if f, is := v.(float64); is {
			values[i] = number.Format(f, 6)
		}
	}
	fmt.Fprintf(c, text+"\n", values...)
}

// escaper puts a backslash before the characters that have a special function in quotation marks.
var (
	escaper = strings.NewReplacer(`\`, `\\`, `"`, `\"`)
	lines   = strings.NewReplacer("\n", " ", "\r", " ")
)

// escape returns a text for a position between quotation marks. Line ends become spaces.
func escape(text string) string { return lines.Replace(escaper.Replace(text)) }

// direction is the side of the image that gives the value of a percentage.
type direction int

const (
	horizontal direction = 1
	vertical   direction = -1
	diagonal   direction = 0
)

// length reads a number with a unit, such as "12px" or "50%".
//
// Parameters:
//   - text: the number.
//   - d: the side of the image for a percentage.
func (c *converter) length(text string, d direction) float64 {
	t := token.Reader{Rest: text}
	first := t.Next()
	v, _ := number.Parse(first)
	if strings.Contains(first, "%") {
		switch {
		case d == diagonal:
			return number.Hypot(v-c.view.width, v-c.view.height) / math.Sqrt2 / 100
		case d == horizontal && c.view.width >= epsilon:
			return c.view.width * v / 100
		case d == vertical && c.view.height >= epsilon:
			return c.view.height * v / 100
		}
		return 0
	}
	unit := strings.ToLower(t.Next())
	switch unit[:min(len(unit), 2)] {
	case "cm":
		return resolution / 2.54 * v
	case "mm":
		return resolution / 25.4 * v
	case "in":
		return resolution * v
	case "pc":
		return resolution / 6.0 * v
	case "em":
		return c.fontSize * v
	case "ex":
		return c.fontSize * v / 2
	}
	return v
}

// position reads the attributes that have a number. The second result is nil for other attributes.
//
// Parameters:
//   - name: the name of the attribute.
func (c *converter) position(name string) (direction, *float64) {
	switch name {
	case "x":
		return horizontal, &c.bounds.x
	case "y":
		return vertical, &c.bounds.y
	case "width":
		return horizontal, &c.bounds.width
	case "height":
		return vertical, &c.bounds.height
	case "x1":
		return horizontal, &c.from.X
	case "y1":
		return vertical, &c.from.Y
	case "x2":
		return horizontal, &c.to.X
	case "y2":
		return vertical, &c.to.Y
	case "cx":
		return horizontal, &c.shape.cx
	case "cy":
		return vertical, &c.shape.cy
	}
	return 0, nil
}

// encoding writes nothing at this position, because the command is after the start of the element "svg".
func (c *converter) encoding(name string) { c.charset = name }

// remark adds a comment to the property "svg:comment".
func (c *converter) remark(text string) {
	if c.comment != "" {
		text = "\n" + text
	}
	c.comment += text
}

// characters adds a text to the current element.
func (c *converter) characters(text string) { c.text += lines.Replace(removeComments(text)) }

// groups has the elements that have their own settings.
var groups = map[string]bool{
	"circle": true, "ellipse": true, "foreignobject": true, "g": true, "image": true, "line": true, "path": true, "polygon": true,
	"polyline": true, "rect": true, "svg": true, "text": true, "tspan": true, "use": true,
}

// push writes the start of a group.
//
// Parameters:
//   - kind: the kind of the group, such as "graphic-context".
//   - id: the name of the group, or an empty text.
func (c *converter) push(kind, id string) {
	if id == "" {
		c.line("push %v", kind)
	} else {
		c.line("push %v \"%v\"", kind, id)
	}
}

// start writes the commands for the start of an element.
//
// Parameters:
//   - name: the name of the element.
//   - attributes: the attributes.
func (c *converter) start(name string, attributes []attribute) error {
	switch strings.ToLower(name) {
	case "image", "pattern", "rect", "text", "use":
		c.bounds.x, c.bounds.y = 0, 0
	}
	id := ""
	for i := range attributes {
		a := &attributes[i]
		a.name, a.value = strings.ToLower(a.name), escape(a.value)
		d, v := c.position(a.name)
		switch {
		case v != nil:
			*v = c.length(a.value, d)
		case a.name == "fx":
			c.shape.major = c.length(a.value, horizontal)
		case a.name == "fy":
			c.shape.minor = c.length(a.value, vertical)
		case a.name == "r":
			c.shape.angle = c.length(a.value, diagonal)
		case a.name == "id":
			id = a.value
		}
	}
	c.name = local(name)
	if err := c.open(id); err != nil {
		return err
	}
	c.color = "none"
	style := ""
	for _, a := range attributes {
		if a.name == "style" {
			style = a.value
		} else {
			c.attribute(a.name, a.value)
		}
	}
	c.styles(style)
	if c.name == "svg" {
		c.canvas(len(attributes) > 0)
	}
	return nil
}

// local returns the name of an element in lowercase letters, without its prefix.
func local(name string) string {
	if _, after, found := strings.Cut(name, ":"); found {
		name = after
	}
	return strings.ToLower(name)
}

// open writes the start of the group for the current element.
//
// Parameters:
//   - id: the name of the element, or an empty text.
func (c *converter) open(id string) (err error) {
	s := &c.shape
	if c.name == "tspan" && c.text != "" {
		err = c.write(c.place)
	}
	if groups[c.name] {
		c.push("graphic-context", id)
	}
	switch c.name {
	case "clippath":
		c.line("push clip-path \"%v\"", id)
	case "defs":
		c.line("push defs")
	case "mask":
		c.line("push mask \"%v\"", id)
	case "symbol":
		c.push("symbol", id)
	case "lineargradient":
		c.line("push gradient \"%v\" linear %v,%v %v,%v", id, c.from.X, c.from.Y, c.to.X, c.to.Y)
	case "radialgradient":
		c.line("push gradient \"%v\" radial %v,%v %v,%v %v", id, s.cx, s.cy, s.major, s.minor, s.angle)
	case "pattern":
		c.line("push pattern \"%v\" %v,%v %v,%v", id, c.bounds.x, c.bounds.y, c.bounds.width, c.bounds.height)
	case "svg":
		c.line("compliance \"SVG\"\nfill \"black\"\nfill-opacity 1\nstroke \"none\"\nstroke-width 1\nstroke-opacity 1\nfill-rule nonzero")
	case "text":
		c.place = draw.Point{X: c.bounds.x, Y: c.bounds.y}
		c.bounds = box{}
	}
	return err
}

// canvas writes the size of the image, and the matrix from the units of the file to pixels.
//
// Parameters:
//   - sized: the element "svg" has attributes.
func (c *converter) canvas(sized bool) {
	if c.charset != "" {
		c.line("encoding \"%v\"", escape(c.charset))
	}
	if !sized {
		return
	}
	if c.view.width < epsilon || c.view.height < epsilon {
		c.view = c.bounds
	}
	pixels := func(v float64) float64 {
		if v < epsilon {
			return 0
		}
		return math.Floor(v + 0.5)
	}
	width, height := pixels(c.bounds.width), pixels(c.bounds.height)
	c.line("viewbox 0 0 %v %v", number.Format(width, 17), number.Format(height, 17))
	x, y := number.Reciprocal(c.view.width)*width, number.Reciprocal(c.view.height)*height
	left, top := 0.0, 0.0
	if c.view.x != 0 {
		left = -x * c.view.x
	}
	if c.view.y != 0 {
		top = -y * c.view.y
	}
	c.line("affine %v 0 0 %v %v %v", x, y, left, top)
}

// write writes the current text. It returns [ErrLimit] if the file has too many characters.
//
// Parameters:
//   - p: the position.
func (c *converter) write(p draw.Point) error {
	if c.glyphs -= utf8.RuneCountInString(c.text); c.glyphs < 0 {
		return ErrLimit
	}
	c.line("text %v,%v \"%v\"", p.X, p.Y, escaper.Replace(c.text))
	c.text = ""
	return nil
}

// end writes the commands for the end of an element. Most shapes are here, because the attributes must be before them.
//
// Parameters:
//   - name: the name of the element.
func (c *converter) end(name string) error {
	name = local(name)
	b, s := &c.bounds, &c.shape
	var err error
	switch name {
	case "circle":
		c.line("circle %v,%v %v,%v", s.cx, s.cy, s.cx, s.cy+s.minor)
	case "ellipse":
		if s.angle != 0 {
			s.major, s.minor = s.minor, s.major
		}
		c.line("ellipse %v,%v %v,%v 0,360", s.cx, s.cy, s.major, s.minor)
	case "line":
		c.line("line %v,%v %v,%v", c.from.X, c.from.Y, c.to.X, c.to.Y)
	case "path":
		c.line("path \"%v\"", c.vertices)
		c.vertices = ""
	case "polygon", "polyline":
		c.line("%v %v", name, strings.Join(numbers(c.vertices, false), " "))
		c.vertices = ""
	case "rect":
		c.rectangle()
	case "image":
		err = c.image()
	case "use":
		if b.x != 0 || b.y != 0 {
			c.line("translate %v,%v", b.x, b.y)
		}
		if c.address != nil {
			c.line("use \"url(%v)\"", *c.address)
		}
	case "text":
		if c.text != "" {
			c.text = strip(c.text)
			err = c.write(c.place)
		}
	case "tspan":
		if c.text != "" {
			err = c.write(draw.Point{X: b.x, Y: b.y})
		}
	case "clippath":
		c.line("pop clip-path")
	case "defs", "mask", "pattern", "symbol":
		c.line("pop %v", name)
	case "lineargradient", "radialgradient":
		c.line("pop gradient")
	case "desc":
		if c.text != "" {
			c.line("# %v", c.text)
		}
	case "title":
		if c.text != "" {
			c.title = c.text
		}
	case "stop":
		c.stop()
	case "style":
		c.classes()
	}
	if groups[name] {
		c.line("pop graphic-context")
	}
	c.text, c.shape, c.from, c.to = "", shape{}, draw.Point{}, draw.Point{}
	return err
}

// rectangle writes a rectangle, with round corners if it has a radius.
func (c *converter) rectangle() {
	b, r := &c.bounds, &c.corner
	switch {
	case r.X != 0 || r.Y != 0:
		if r.X == 0 {
			r.X = r.Y
		}
		if r.Y == 0 {
			r.Y = r.X
		}
		c.line("roundRectangle %v,%v %v,%v %v,%v", b.x, b.y, b.x+b.width, b.y+b.height, r.X, r.Y)
		*r = draw.Point{}
	case math.Abs(b.width-1) < epsilon && math.Abs(b.height-1) < epsilon:
		c.line("point %v,%v", b.x, b.y)
	default:
		c.line("rectangle %v,%v %v,%v", b.x, b.y, b.x+b.width, b.y+b.height)
	}
}

// image writes an image. It returns an error if the reader cannot read the image.
func (c *converter) image() error {
	if c.address == nil {
		return nil
	}
	name := *c.address
	if _, err := c.read(name); err != nil {
		return err
	}
	b := &c.bounds
	c.line("image Over %v,%v %v,%v \"%v\"", b.x, b.y, b.width, b.height, name)
	c.address = nil
	return nil
}

// stop writes a color of a gradient.
func (c *converter) stop() {
	color, offset := "none", "100%"
	if c.stopColor != nil {
		color = *c.stopColor
	}
	if list := numbers(c.offset, true); len(list) > 0 {
		offset = list[0]
	}
	c.line("stop-color \"%v\" %v", color, offset)
	c.offset = ""
}

// classes writes the styles in the element "style", such as ".name { fill: red }".
func (c *converter) classes() {
	list := divide(c.text, "{", "}")
	for i := 0; i+1 < len(list); i += 2 {
		c.line("push class \"%v\"", escape(strings.TrimPrefix(list[i], ".")))
		c.styles(list[i+1])
		c.line("pop class")
	}
}

// divide returns the parts between two separators, such as the names and the values in "fill:red;stroke:blue".
//
// Parameters:
//   - text: the text.
//   - first, second: the separators.
func divide(text, first, second string) (list []string) {
	for {
		i := strings.IndexAny(text, first+second)
		if i < 0 {
			return append(list, strip(text))
		}
		list = append(list, strip(text[:i]))
		text = text[i+1:]
	}
}

// strip removes comments, the spaces at the two ends, and quotation marks. Line ends become spaces.
func strip(text string) string {
	quote := func(text string, at int) bool { return text[at] == '\'' || text[at] == '"' }
	text = strings.TrimLeft(removeComments(text), token.Spaces)
	if text != "" && quote(text, 0) {
		text = text[1:]
	}
	text = strings.TrimRight(text, token.Spaces)
	if n := len(text); n > 1 && quote(text, n-1) {
		text = text[:n-1]
	}
	return lines.Replace(text)
}

// removeComments removes the parts of a text from "/*" to "*/".
func removeComments(text string) string {
	for {
		before, after, found := strings.Cut(text, "/*")
		if !found {
			return text
		}
		_, after, _ = strings.Cut(after, "*/")
		text = before + after
	}
}

// numbers returns the numbers at the start of a list, such as "1,2 3-4". It stops at the first text that is not a number.
//
// Parameters:
//   - text: the list.
//   - percent: a number can have a percent sign.
func numbers(text string, percent bool) (list []string) {
	const separators = "," + token.Spaces
	for {
		text = strings.TrimLeft(text, separators)
		n := decimal(text)
		if n == 0 {
			return list
		}
		if percent && n < len(text) && text[n] == '%' {
			n++
		}
		if n < len(text) && !strings.ContainsRune(separators+"+-.", rune(text[n])) {
			return list
		}
		list = append(list, text[:n])
		text = text[n:]
	}
}

// decimal returns the length of the number at the start of a text. The result is 0 if there is no complete number.
func decimal(text string) int {
	i := 0
	digits := func() bool {
		start := i
		for i < len(text) && text[i] >= '0' && text[i] <= '9' {
			i++
		}
		return i > start
	}
	sign := func() {
		if i < len(text) && (text[i] == '+' || text[i] == '-') {
			i++
		}
	}
	sign()
	found := digits()
	if i < len(text) && text[i] == '.' {
		i++
		found = digits() || found
	}
	if !found {
		return 0
	}
	if i < len(text) && text[i]|0x20 == 'e' {
		i++
		if sign(); !digits() {
			return 0
		}
	}
	return i
}

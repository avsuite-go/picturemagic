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

// Changed: ported to Go from SVGStartElement and SVGProcessStyleElement in coders/svg.c in ImageMagick 7.1.2-39.

package svg

import (
	"math"
	"strings"

	"github.com/avsuite-go/picturemagic/draw"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/internal/token"
)

// commands has the names of the commands for the attributes and the styles that do not change their value.
var commands = map[string]string{
	"clip-path": "clip-path", "clip-rule": "clip-rule", "clippathunits": "clip-units", "fillcolor": "fill", "fill-rule": "fill-rule",
	"fill-opacity": "fill-opacity", "font-family": "font-family", "font-stretch": "font-stretch", "font-style": "font-style",
	"font-weight": "font-weight", "kerning": "kerning", "letter-spacing": "letter-spacing", "mask": "mask", "opacity": "opacity",
	"stroke-dasharray": "stroke-dasharray", "stroke-linecap": "stroke-linecap", "stroke-linejoin": "stroke-linejoin",
	"stroke-miterlimit": "stroke-miterlimit", "stroke-opacity": "stroke-opacity", "text-align": "text-align", "text-anchor": "text-anchor",
}

// fontSizes has the names of the sizes.
var fontSizes = map[string]float64{
	"xx-small": 6.144, "x-small": 7.68, "small": 9.6, "medium": 12, "large": 14.4, "x-large": 17.28, "xx-large": 20.736,
}

// flag returns 1 for the value true, and 0 for the value false.
func flag(on bool) int {
	if on {
		return 1
	}
	return 0
}

// property writes the command for a value that an attribute and a style can have.
//
// Parameters:
//   - name: the name in lowercase letters.
//   - value: the value.
func (c *converter) property(name, value string) {
	if command, found := commands[name]; found {
		c.line("%v \"%v\"", command, value)
		return
	}
	switch name {
	case "fill", "stroke":
		switch {
		case strings.EqualFold(value, "currentColor"):
			value = c.color
		case c.style && strings.EqualFold(value, "#000000ff"):
			c.line("%v '#000000'", name)
			return
		}
		c.line("%v \"%v\"", name, value)
	case "font-size":
		size, named := fontSizes[strings.ToLower(value)]
		if !named || c.style {
			size = c.length(value, diagonal)
		}
		c.fontSize = size
		c.line("font-size %v", size)
	case "shape-rendering":
		c.line("stroke-antialias %v", flag(!strings.EqualFold(value, "crispEdges")))
	case "stop-color":
		c.stopColor = &value
	case "stroke-dashoffset", "stroke-width":
		c.line("%v %v", name, c.length(value, horizontal))
	case "text-decoration":
		switch value = strings.ToLower(value); value {
		case "underline", "line-through", "overline":
			c.line("decorate %v", value)
		}
	case "text-antialiasing":
		c.line("text-antialias %v", flag(strings.EqualFold(value, "true")))
	}
}

// attribute writes the command for an attribute, or keeps its value for the end of the element.
//
// Parameters:
//   - name: the name in lowercase letters.
//   - value: the value.
func (c *converter) attribute(name, value string) {
	if d, v := c.position(name); v != nil {
		*v = c.length(value, d)
		return
	}
	switch name {
	case "angle":
		c.line("angle %v", c.length(value, diagonal))
	case "class":
		t := token.Reader{Rest: value}
		if first := t.Next(); first == "" || first == "," && t.Next() == "" {
			value = "none"
		}
		c.line("class \"%v\"", value)
	case "color":
		c.color = value
	case "d", "points", "verts":
		c.vertices = value
	case "dx", "dy":
		c.shift(name, value)
	case "gradienttransform":
		c.transform(value, true)
	case "transform":
		c.transform(value, false)
	case "gradientunits":
		c.line("gradient-units \"%v\"", value)
	case "href", "xlink:href", "path":
		c.address = &value
	case "major":
		c.shape.major = c.length(value, horizontal)
	case "minor":
		c.shape.minor = c.length(value, vertical)
	case "offset":
		c.offset = value
	case "r":
		c.shape.major, c.shape.minor = c.length(value, horizontal), c.length(value, vertical)
	case "rotate":
		c.line("translate %v,%v", c.bounds.x, c.bounds.y)
		c.bounds.x, c.bounds.y = 0, 0
		c.line("rotate %v", c.length(value, diagonal))
	case "rx", "ry":
		c.radius(name, value)
	case "viewbox":
		c.viewBox(value)
	default:
		c.property(name, value)
	}
}

// shift moves the position of a text.
//
// Parameters:
//   - name: "dx" or "dy".
//   - value: the distance.
func (c *converter) shift(name, value string) {
	var x, y float64
	if name == "dx" {
		x = c.length(value, horizontal)
	} else {
		y = c.length(value, vertical)
	}
	c.bounds.x, c.bounds.y = c.bounds.x+x, c.bounds.y+y
	c.place.X, c.place.Y = c.place.X+x, c.place.Y+y
	switch {
	case c.name != "text":
	case name == "dx":
		c.line("translate %v,0.0", x)
	default:
		c.line("translate 0.0,%v", y)
	}
}

// radius keeps the radius of an ellipse or of the corners of a rectangle.
//
// Parameters:
//   - name: "rx" or "ry".
//   - value: the radius.
func (c *converter) radius(name, value string) {
	x, y := &c.corner.X, &c.corner.Y
	if c.name == "ellipse" {
		x, y = &c.shape.major, &c.shape.minor
	}
	if name == "rx" {
		*x = c.length(value, horizontal)
	} else {
		*y = c.length(value, vertical)
	}
}

// readNumbers reads a list with commas or spaces. A number that is not there or not correct is 0.
//
// Parameters:
//   - text: the list.
//   - numbers: the results.
func readNumbers(text string, numbers ...*float64) {
	t := token.Reader{Rest: text}
	*numbers[0], _ = number.Parse(t.Next()) // A comma before the first number is also a number, and its value is 0.
	for _, v := range numbers[1:] {
		*v, _ = t.Number()
	}
}

// viewBox keeps the area of the file that the image shows. The area is also the size of an image without a size.
//
// Parameters:
//   - value: the position and the size.
func (c *converter) viewBox(value string) {
	readNumbers(value, &c.view.x, &c.view.y, &c.view.width, &c.view.height)
	if c.bounds.width < epsilon {
		c.bounds.width = c.view.width
	}
	if c.bounds.height == 0 {
		c.bounds.height = c.view.height
	}
}

// styles writes the commands for a list of styles.
//
// Parameters:
//   - text: the styles, such as "fill:red;stroke:blue".
func (c *converter) styles(text string) {
	c.style, c.color = true, "none"
	defer func() { c.style = false }()
	list := divide(text, ":", ";")
	// The size of the font is first, because other values can depend on it.
	for i := 0; i+1 < len(list); i += 2 {
		if strings.EqualFold(list[i], "font-size") {
			c.property("font-size", list[i+1])
		}
	}
	for i := 0; i+1 < len(list); i += 2 {
		name, value := strings.ToLower(list[i]), escape(list[i+1])
		switch name {
		case "color":
			c.color = value
			c.line("currentColor \"%v\"", value)
		case "font":
			c.font(value)
		case "offset":
			c.line("offset %v", c.length(value, horizontal))
		default:
			c.property(name, value)
		}
	}
}

// font writes the commands for the style "font".
//
// Parameters:
//   - value: the font, such as "bold 12px Arial" or "12px Arial sans".
func (c *converter) font(value string) {
	fields := strings.Fields(value)
	if len(fields) < 3 {
		return
	}
	if c.length(fields[0], diagonal) == 0 {
		c.line("font-style \"%v\"", fields[0])
		fields = fields[1:]
	}
	c.line("font-size \"%v\"\nfont-family \"%v\"", fields[0], fields[1])
}

// transform writes the matrix for a list of operations.
//
// The function combines the parts of the matrices that turn and scale in the opposite order, as ImageMagick does it. The result is only
// different if the operations depend on their order, such as "rotate(30) skewX(10)".
//
// Parameters:
//   - text: the operations, such as "translate(3,4) rotate(30)".
//   - gradient: the operations are for a gradient. The two formats have small differences.
func (c *converter) transform(text string, gradient bool) {
	total := draw.Identity
	list := divide(text, "(", ")")
	for i := 0; i+1 < len(list); i += 2 {
		a := c.operation(strings.ToLower(list[i]), list[i+1], gradient)
		moved := total.Times(a)
		total = a.Times(total)
		total.TX, total.TY = moved.TX, moved.TY
	}
	c.line("affine %v %v %v %v %v %v", total.SX, total.RX, total.RY, total.SY, total.TX, total.TY)
}

// operation returns the matrix of one operation.
//
// Parameters:
//   - name: the name in lowercase letters.
//   - value: the numbers.
//   - gradient: the operation is for a gradient.
func (c *converter) operation(name, value string, gradient bool) draw.Affine {
	a := draw.Identity
	tangent := func(d direction) float64 { return math.Tan(math.Mod(c.length(value, d), 360) * math.Pi / 180) }
	x := c.length(value, horizontal)
	second, y := strings.IndexAny(value, ","+token.Spaces), x
	if second >= 0 {
		y = c.length(value[second+1:], vertical)
	}
	switch name {
	case "matrix":
		readNumbers(value, &a.SX, &a.RX, &a.RY, &a.SY, &a.TX, &a.TY)
	case "rotate":
		if gradient {
			return draw.Rotation(c.length(value, diagonal))
		}
		angle, center := 0.0, draw.Point{}
		readNumbers(value, &angle, &center.X, &center.Y)
		a = draw.Rotation(angle)
		p := a.Apply(center)
		a.TX, a.TY = center.X-(c.bounds.x+p.X), center.Y-(c.bounds.y+p.Y)
	case "scale":
		a.SX, a.SY = x, y
	case "skewx":
		a.RY = tangent(horizontal)
	case "skewy":
		a.RX = tangent(vertical)
	case "translate":
		if a.TX, a.TY = x, y; second < 0 && !gradient {
			a.TY = 0
		}
	}
	return a
}

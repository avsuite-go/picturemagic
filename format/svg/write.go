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

// Changed: ported to Go from WriteSVGImage in coders/svg.c in ImageMagick 7.1.2-39.

package svg

import (
	"bytes"
	"fmt"
	"math"
	"strings"

	"github.com/avsuite-go/picturemagic/draw"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/internal/token"
)

// styles has the names of the styles for the commands.
var styles = map[string]string{
	"clip-path": "clip-path", "currentcolor": "color", "mask": "mask", "clip-rule": "clip-rule", "clip-units": "clipPathUnits",
	"decorate": "text-decoration", "fill": "fill",
	"fill-opacity": "fill-opacity", "fill-rule": "fill-rule", "font-family": "font-family", "font-size": "font-size",
	"font-stretch": "font-stretch", "font-style": "font-style", "font-weight": "font-weight", "kerning": "kerning",
	"letter-spacing": "letter-spacing", "opacity": "opacity", "stroke": "stroke", "stroke-antialias": "stroke-antialias",
	"stroke-dashoffset": "stroke-dashoffset", "stroke-linecap": "stroke-linecap", "stroke-linejoin": "stroke-linejoin",
	"stroke-miterlimit": "stroke-miterlimit", "stroke-opacity": "stroke-opacity", "stroke-width": "stroke-width",
	"text-align": "text-align", "text-anchor": "text-anchor", "text-antialias": "text-antialias",
}

// blocks has the kinds of the command "push" that become an element.
var blocks = map[string]string{"clip-path": "clipPath", "defs": "defs", "mask": "mask", "pattern": "pattern", "symbol": "symbol"}

// classEnd is the end of the element for the command "push class".
const classEnd = " }</style>\n"

// xmlEscaper replaces the characters that have a special function in XML.
var xmlEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&apos;")

// group is an open group of the drawing.
type group struct {
	end   string // The end of the element.
	extra int    // The number of elements "g" in the group for settings that come after a shape.
}

// writer changes a drawing in the language MVG to SVG.
//
// In MVG, a setting can be at each position in a group. In SVG, a setting is only at the start of an element. Thus the writer keeps the
// settings until the next shape, and opens an element "g" for them.
type writer struct {
	*bytes.Buffer
	tokens token.Reader
	open   []group
	start  bool            // The start of the current group is not in the file yet.
	id     string          // The name of the current group.
	class  string          // The class of the current group.
	style  strings.Builder // The settings that are not in the file yet.
	matrix draw.Affine     // The change of the positions that is not in the file yet.

	gradient, units string // The start of the current gradient, and the kind of its positions.
	kind            string // The kind of the current gradient.
}

// writeDrawing writes a drawing.
//
// Parameters:
//   - b: the destination.
//   - text: the drawing in the language MVG.
//   - width, height: the size of the image.
func writeDrawing(b *bytes.Buffer, text string, width, height int) error {
	w := &writer{Buffer: b, tokens: token.Reader{Rest: text}, matrix: draw.Identity, open: []group{{}}}
	b.WriteString("<?xml version=\"1.0\" encoding=\"UTF-8\" standalone=\"no\"?>\n")
	fmt.Fprintf(b, "<svg width=\"%d\" height=\"%d\" xmlns=\"http://www.w3.org/2000/svg\">\n", width, height)
	for {
		w.tokens.Space()
		if strings.HasPrefix(w.tokens.Rest, "#") {
			line, rest, _ := strings.Cut(w.tokens.Rest, "\n")
			w.tokens.Rest = rest
			w.flush()
			b.WriteString("<desc>" + xmlEscaper.Replace(strings.TrimLeft(line[1:], token.Spaces)) + "</desc>\n")
			continue
		}
		name := w.tokens.Next()
		if name == "" {
			break
		}
		if !w.command(strings.ToLower(name)) {
			return fmt.Errorf("%q: %w", name, ErrCommand)
		}
	}
	if len(w.open) != 1 {
		return fmt.Errorf("the group is not closed: %w", ErrCommand)
	}
	w.flush()
	w.close()
	b.WriteString("</svg>\n")
	return nil
}

// line writes an element. Numbers have six digits.
//
// Parameters:
//   - text: the element, with the conversion "%v" for each value.
//   - values: the values.
func (w *writer) line(text string, values ...any) {
	for i, v := range values {
		switch v := v.(type) {
		case float64:
			values[i] = number.Format(v, 6)
		case string:
			values[i] = xmlEscaper.Replace(v)
		}
	}
	fmt.Fprintf(w, text+"\n", values...)
}

// flush writes the settings that are not in the file yet.
func (w *writer) flush() {
	if !w.start && w.style.Len() == 0 && w.class == "" && w.matrix == draw.Identity {
		return
	}
	if !w.start {
		w.open[len(w.open)-1].extra++
	}
	w.WriteString("<g")
	if w.id != "" {
		w.WriteString(" id=\"" + xmlEscaper.Replace(w.id) + "\"")
	}
	if w.class != "" {
		w.WriteString(" class=\"" + xmlEscaper.Replace(w.class) + "\"")
	}
	w.line(" style=\"%v\"%s>", w.style.String(), transformation(w.matrix))
	w.start, w.id, w.class, w.matrix = false, "", "", draw.Identity
	w.style.Reset()
}

// close writes the end of the current group.
func (w *writer) close() {
	last := w.open[len(w.open)-1]
	w.WriteString(strings.Repeat("</g>\n", last.extra) + last.end)
	w.open = w.open[:len(w.open)-1]
}

// attributes is a text that is already correct for XML.
type attributes []byte

// transformation returns the attribute "transform" for a matrix, or an empty text if the matrix changes nothing.
func transformation(a draw.Affine) attributes {
	is := func(v, w float64) bool { return math.Abs(v-w) < epsilon }
	moves, turns, scales := !is(a.TX, 0) || !is(a.TY, 0), !is(a.RX, 0) || !is(a.RY, 0), !is(a.SX, 1) || !is(a.SY, 1)
	text, values := "", []float64{a.SX, a.RX, a.RY, a.SY, a.TX, a.TY}
	switch {
	case !moves && !turns && !scales:
		return nil
	case !moves && !turns:
		text, values = "scale(%s)", []float64{a.SX, a.SY}
	case !moves && is(a.SX, a.SY) && is(a.RX, -a.RY) && math.Abs(float64(a.SX*a.SX)+float64(a.RX*a.RX)-1) < 2*epsilon:
		text, values = "rotate(%s)", []float64{180 / math.Pi * math.Atan2(a.RX, a.SX)}
	case !turns && !scales:
		text, values = "translate(%s)", []float64{a.TX, a.TY}
	default:
		text = "matrix(%s)"
	}
	list := make([]string, len(values))
	for i, v := range values {
		list[i] = number.Format(v, 6)
	}
	separator := ","
	if len(list) == 6 {
		separator = " "
	}
	return fmt.Appendf(nil, ` transform="`+text+`"`, strings.Join(list, separator))
}

// value reads the value of a setting. The reader of the tokens removes "url(#" from a name, and this function puts it back.
func (w *writer) value() string {
	const start = "url(#"
	raw := strings.TrimLeft(w.tokens.Rest, "\"'`{")
	text := w.tokens.Next()
	if len(raw) >= len(start) && strings.EqualFold(raw[:len(start)], start) {
		return start + text + ")"
	}
	return text
}

// number reads a number.
func (w *writer) number() float64 {
	v, _ := w.tokens.Number()
	return v
}

// command does one command of the drawing. The result is false if the format cannot have the command.
//
// Parameters:
//   - name: the name in lowercase letters.
func (w *writer) command(name string) bool {
	if style, found := styles[name]; found {
		w.style.WriteString(style + ":" + w.value() + ";")
		return true
	}
	a := draw.Identity
	switch name {
	case ";":
	case "class":
		w.class = w.tokens.Next()
	case "compliance", "encoding":
		w.tokens.Next()
	case "viewbox":
		for range 4 {
			w.number()
		}
	case "affine":
		for _, v := range [...]*float64{&a.SX, &a.RX, &a.RY, &a.SY, &a.TX, &a.TY} {
			*v = w.number()
		}
	case "rotate":
		a = draw.Rotation(w.number())
	case "scale":
		a.SX = w.number()
		a.SY = w.number()
	case "skewx":
		a.RY = math.Tan(w.number() * math.Pi / 180)
	case "skewy":
		a.RX = math.Tan(w.number() * math.Pi / 180)
	case "translate":
		a.TX = w.number()
		a.TY = w.number()
	case "stroke-dasharray":
		w.dashes()
	case "gradient-units":
		w.units = w.tokens.Next()
	case "stop-color":
		w.startGradient()
		color := w.tokens.Next()
		w.line("  <stop offset=\"%v\" stop-color=\"%v\" />", w.tokens.Next(), color)
	case "push":
		return w.push(strings.ToLower(w.tokens.Next()))
	case "pop":
		return w.pop(strings.ToLower(w.tokens.Next()))
	default:
		return w.shape(name)
	}
	w.matrix = w.matrix.Times(a)
	return true
}

// dashes adds the lengths of the lines and the gaps to the style.
func (w *writer) dashes() {
	if !w.tokens.IsNumber() {
		w.style.WriteString("stroke-dasharray:" + w.tokens.Next() + ";")
		return
	}
	w.style.WriteString("stroke-dasharray:")
	for w.tokens.IsNumber() {
		w.style.WriteString(w.tokens.Next() + " ")
		w.tokens.Comma()
		w.tokens.Space()
	}
	w.style.WriteString(";")
}

// push writes the start of a group. The result is false if the format cannot have the group.
//
// Parameters:
//   - kind: the kind of the group.
func (w *writer) push(kind string) bool {
	if len(w.open) == maxDepth {
		return false
	}
	w.flush()
	name := ""
	if kind != "defs" && w.tokens.Rest != "" && strings.IndexByte("\"'", w.tokens.Rest[0]) >= 0 || kind == "gradient" || kind == "clip-path" ||
		kind == "class" || kind == "pattern" || kind == "mask" {
		name = w.tokens.Next()
	}
	switch kind {
	case "graphic-context":
		w.start, w.id = true, name
		w.open = append(w.open, group{end: "</g>\n"})
		return true
	case "gradient":
		return w.readGradient(name)
	case "class":
		if name == "" || !strings.ContainsRune(".#", rune(name[0])) {
			name = "." + name
		}
		w.WriteString("<style>" + xmlEscaper.Replace(name) + " { ")
		w.open = append(w.open, group{end: classEnd})
		return true
	case "defs":
		w.line("<defs>")
	case "symbol":
		if name == "" {
			w.line("<symbol>")
			break
		}
		fallthrough
	case "clip-path", "mask":
		w.line("<%v id=\"%v\">", blocks[kind], name)
	case "pattern":
		var v [4]any
		for i := range v {
			v[i] = w.number()
		}
		w.line("<pattern id=\"%v\" x=\"%v\" y=\"%v\" width=\"%v\" height=\"%v\">", append([]any{name}, v[:]...)...)
	default:
		return false
	}
	w.open = append(w.open, group{end: "</" + blocks[kind] + ">\n"})
	return true
}

// readGradient reads the start of a gradient. The result is false if the kind of the gradient is not known.
//
// Parameters:
//   - name: the name of the gradient.
func (w *writer) readGradient(name string) bool {
	w.kind, w.units = strings.ToLower(w.tokens.Next()), "userSpaceOnUse"
	names := []string{"x1", "y1", "x2", "y2"}
	switch w.kind {
	case "linear":
	case "radial":
		names = []string{"cx", "cy", "fx", "fy", "r"}
	default:
		return false
	}
	w.gradient = "<" + w.kind + "Gradient id=\"" + xmlEscaper.Replace(name) + "\""
	for _, n := range names {
		w.gradient += " " + n + "=\"" + number.Format(w.number(), 6) + "\""
	}
	w.open = append(w.open, group{end: "</" + w.kind + "Gradient>\n"})
	return true
}

// startGradient writes the start of the current gradient, if it is not in the file yet.
func (w *writer) startGradient() {
	if w.gradient != "" {
		matrix := strings.Replace(string(transformation(w.matrix)), " transform", " gradientTransform", 1)
		w.WriteString(w.gradient)
		w.line(" gradientUnits=\"%v\"%s>", w.units, attributes(matrix))
		w.gradient, w.matrix = "", draw.Identity
	}
}

// pop writes the end of a group. The result is false if there is no such group.
//
// Parameters:
//   - kind: the kind of the group.
func (w *writer) pop(kind string) bool {
	end := "g"
	switch {
	case kind == "gradient":
		w.startGradient()
		end = w.kind + "Gradient"
	case kind == "class" && w.open[len(w.open)-1].end == classEnd:
		w.WriteString(xmlEscaper.Replace(w.style.String()))
		w.style.Reset()
		w.close()
		return true
	case kind != "graphic-context":
		end = blocks[kind]
	}
	if len(w.open) < 2 || w.open[len(w.open)-1].end != "</"+end+">\n" {
		return false
	}
	if w.start {
		w.flush()
	}
	w.matrix, w.class = draw.Identity, "" // The settings after the last shape have no effect.
	w.style.Reset()
	w.close()
	return true
}

// sizes has the number of positions of the shapes. For the value 0, the shape can have a different number.
var sizes = map[string]int{
	"circle": 2, "ellipse": 3, "image": 2, "line": 2, "path": 0, "point": 1, "polygon": 0, "polyline": 0, "rectangle": 2, "roundrectangle": 3,
	"text": 1, "use": 0,
}

// shape writes a shape. The result is false if the format cannot have the shape.
//
// Parameters:
//   - name: the name in lowercase letters.
func (w *writer) shape(name string) bool {
	size, known := sizes[name]
	if !known {
		return false
	}
	if name == "image" {
		w.tokens.Next() // The method that combines the images.
	}
	var p []draw.Point
	for w.tokens.IsNumber() {
		x := w.number()
		p = append(p, draw.Point{X: x, Y: w.number()})
		w.tokens.Comma()
		w.tokens.Space()
	}
	if size > 0 && len(p) != size {
		return false
	}
	w.flush()
	switch name {
	case "circle":
		w.line("  <circle cx=\"%v\" cy=\"%v\" r=\"%v\"/>", p[0].X, p[0].Y, number.Hypot(p[1].X-p[0].X, p[1].Y-p[0].Y))
	case "ellipse":
		w.line("  <ellipse cx=\"%v\" cy=\"%v\" rx=\"%v\" ry=\"%v\"/>", p[0].X, p[0].Y, p[1].X, p[1].Y)
		return p[2].X == 0 && p[2].Y == 360
	case "image":
		w.line("  <image x=\"%v\" y=\"%v\" width=\"%v\" height=\"%v\" href=\"%v\"/>", p[0].X, p[0].Y, p[1].X, p[1].Y, w.tokens.Next())
	case "line":
		w.line("  <line x1=\"%v\" y1=\"%v\" x2=\"%v\" y2=\"%v\"/>", p[0].X, p[0].Y, p[1].X, p[1].Y)
	case "path":
		w.line("  <path d=\"%v\"/>", w.tokens.Next())
	case "point":
		w.line("  <rect x=\"%v\" y=\"%v\" width=\"1\" height=\"1\"/>", p[0].X, p[0].Y)
	case "polyline":
		return w.points(name, p, 2)
	case "polygon":
		return len(p) > 2 && w.points(name, append(p, p[0]), 3)
	case "rectangle":
		w.line("  <rect x=\"%v\" y=\"%v\" width=\"%v\" height=\"%v\"/>", p[0].X, p[0].Y, p[1].X-p[0].X, p[1].Y-p[0].Y)
	case "roundrectangle":
		w.line("  <rect x=\"%v\" y=\"%v\" width=\"%v\" height=\"%v\" rx=\"%v\" ry=\"%v\"/>", p[0].X, p[0].Y, p[1].X-p[0].X, p[1].Y-p[0].Y,
			p[2].X, p[2].Y)
	case "text":
		w.line("  <text x=\"%v\" y=\"%v\">%v</text>", p[0].X, p[0].Y, w.tokens.Next())
	case "use":
		w.line("  <use href=\"#%v\"/>", w.tokens.Next())
	}
	return true
}

// points writes a shape with a list of positions. The result is false if there are not sufficient positions.
//
// Parameters:
//   - name: the name of the element.
//   - p: the positions.
//   - least: the smallest number of positions.
func (w *writer) points(name string, p []draw.Point, least int) bool {
	if len(p) < least {
		return false
	}
	start := "  <" + name + " points=\""
	w.WriteString(start)
	column := len(start)
	for _, q := range p {
		text := number.Format(q.X, 6) + "," + number.Format(q.Y, 6) + " "
		if column += len(text); column >= 80 {
			w.WriteString("\n    ")
			column = len(text) + 5
		}
		w.WriteString(text)
	}
	w.WriteString("\"/>\n")
	return true
}

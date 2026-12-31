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

// Changed: ported to Go from coders/pango.c in ImageMagick 7.1.2-39.

// Package pango makes images from texts with the markup of the library Pango, such as "pango:<b>bold</b> text". The name is PANGO.
//
// The file DETAILS.md gives the technical information.
package pango

import (
	"fmt"
	"math"
	"strings"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/draw"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/canvas"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/raster"
)

const (
	pointsInInch = 72
	usualDensity = 96 // The number of pixels in an inch.
)

func init() {
	format.Register(&format.Format{Name: "PANGO", Description: "Pango Markup Language", Single: true, PrefixOnly: true, Generate: generate})
}

// generic has fonts for the general names of fonts.
var generic = map[string]string{
	"":          "DejaVu Sans, Liberation Sans, Arial, Helvetica, Nimbus Sans, FreeSans, Segoe UI",
	"serif":     "DejaVu Serif, Liberation Serif, Times New Roman, Times, Nimbus Roman, FreeSerif",
	"monospace": "DejaVu Sans Mono, Liberation Mono, Courier New, Courier, Nimbus Mono PS, FreeMono",
}

// families adds the usual fonts to a list of fonts, because a computer can be without the others.
func families(list string) string {
	names := strings.Split(list, ",")
	last := strings.ToLower(strings.TrimSpace(names[len(names)-1]))
	if others, found := generic[last]; found {
		return strings.TrimPrefix(strings.Join(append(names[:len(names)-1], others), ", "), ", ")
	}
	return list + ", " + generic[""]
}

// text is a text that becomes an image.
type text struct {
	*format.DecodeOptions
	layout
	page          geometry.Rect // The margins.
	columns, rows int           // The size of the image. The value 0 tells that it is not known.
}

// define returns a setting of the format in lowercase letters, or an empty text.
func (t *text) define(name string) string {
	v, _ := t.Defines.Get("pango:" + name)
	return strings.ToLower(v)
}

// generate makes the image. It is the function [format.Format.Generate].
func generate(markup string, o *format.DecodeOptions) ([]*raster.Image, error) {
	if o.Typesetter == nil {
		return nil, fmt.Errorf("a text: %w", format.ErrUnsupported)
	}
	if o.Expand != nil {
		var err error
		if markup, err = o.Expand(markup); err != nil {
			return nil, err
		}
	}
	t := &text{DecodeOptions: o}
	if err := t.configure(); err != nil {
		return nil, err
	}
	base := style{scale: 1, weight: 400, slant: "normal"}
	base.describe(t.base.Text.Font)
	base.size = t.base.Text.Size
	pieces := []piece{{markup, &base}}
	if define := t.define("markup"); define == "" || format.IsTrue(define) {
		if parsed, err := parse(markup, base); err == nil {
			pieces = parsed
		} // As in the C program, a text that is not correct markup is a usual text.
	}
	if len(pieces) == 0 {
		pieces = []piece{{"", &base}}
	}
	if format.IsTrue(t.define("single-paragraph")) {
		for i := range pieces {
			pieces[i].text = strings.ReplaceAll(pieces[i].text, "\n", "\u2424")
		}
	}
	if err := t.set(pieces); err != nil {
		return nil, err
	}
	m, err := t.paint()
	if err != nil {
		return nil, err
	}
	m.Properties.Set("caption", markup)
	return []*raster.Image{m}, nil
}

// configure reads the settings of the user.
func (t *text) configure() error {
	s, _ := draw.ReadSettings(&t.Defines) // The C program ignores an incorrect matrix here.
	s.Typesetter, s.Affine = t.Typesetter, draw.Identity
	density := float64(usualDensity)
	if g, flags := geometry.Parse(s.Text.Density); flags.Has(geometry.HasWidth) && g.Rho > 0 {
		density = g.Rho
	}
	s.Text.Density = number.Format(density, 6)
	s.Text.Unhinted = t.define("hinting") == "none"
	t.layout = layout{base: s, scale: density / pointsInInch, fonts: map[*style]*font{}, align: "left", byWord: true}

	var size geometry.Rect
	if text, found := t.Defines.Get("size"); found {
		geometry.Absolute(text, &size)
	}
	if text, found := t.Defines.Get("page"); found {
		geometry.Absolute(text, &t.page)
	}
	pixels := func(v float64) float64 { return v * density / usualDensity }
	for _, side := range []struct {
		wanted, margin int
		length         *int
		limit          *float64
	}{{size.Width, t.page.X, &t.columns, &t.width}, {size.Height, t.page.Y, &t.rows, &t.height}} {
		if side.wanted <= 0 {
			continue
		}
		if *side.length = side.wanted - 2*side.margin; *side.length <= 0 {
			return fmt.Errorf("invalid geometry: the margins are larger than the image")
		}
		*side.limit = pixels(float64(*side.length))
	}

	indent, _ := number.Parse(t.define("indent"))
	t.indent, t.between = pixels(indent), pixels(s.Text.LineSpace)
	t.justify = format.IsTrue(t.define("justify"))
	if v := t.define("ellipsize"); v == "start" || v == "middle" || v == "end" {
		t.ellipsize = v
	}
	switch t.define("wrap") {
	case "char":
		t.byLetter, t.byWord = true, false
	case "word-char":
		t.byLetter = true
	}
	switch {
	case s.Text.Align == "center" || s.Text.Align == "right":
		t.align = s.Text.Align
	case s.Text.Align == "" && s.Gravity == geometry.Center:
		t.align = "center"
	}
	if s.Text.Direction == "righttoleft" && t.align != "center" {
		t.align = map[string]string{"left": "right", "right": "left"}[t.align]
	}
	if v := t.define("align"); v == "left" || v == "center" || v == "right" {
		t.align = v
	}
	return nil
}

// paint makes the image and draws the rows.
func (t *text) paint() (*raster.Image, error) {
	width, height := t.width, 0.0
	for i, r := range t.lines {
		width = max(width, r.indent+r.width)
		height += r.ascent + r.descent
		if i > 0 {
			height += t.between
		}
	}
	if t.columns == 0 {
		t.columns = int(math.Floor(width+0.5)) + 2*t.page.X
	}
	if t.rows == 0 {
		t.rows = int(math.Floor(height+0.5)) + 2*t.page.Y
	}
	m, err := canvas.Sized(canvas.Background(t.DecodeOptions), max(t.columns, 1), max(t.rows, 1), t.DecodeOptions)
	if err != nil {
		return nil, err
	}
	p := painter{color: t.base.Fill}
	y := float64(t.page.Y)
	for i := range t.lines {
		r := &t.lines[i]
		x := float64(t.page.X)
		switch t.align {
		case "center":
			x += (width - r.width) / 2
		case "right":
			x += width - r.width - r.indent
		default:
			x += r.indent
		}
		if t.justify && t.width > 0 {
			if err := t.stretch(r); err != nil {
				return nil, err
			}
		}
		for _, u := range r.runs {
			p.run(&u, x+u.x, y+r.ascent)
		}
		y += r.ascent + r.descent + t.between
	}
	s := t.base
	s.Text.Font, s.Text.Kerning, s.Text.WordSpace, s.Text.Undercolor, s.Text.Align, s.Text.Direction = "", 0, 0, raster.Color{}, "", ""
	s.Gravity, s.Stroke, s.StrokePattern = geometry.GravityUnknown, raster.Color{}, nil
	return draw.Commands(m, p.String(), s)
}

// through is the distance of the line through a text from its lower line, as a part of the size. Most fonts have this value.
const through = 0.258

// painter writes the commands that draw a text.
type painter struct {
	strings.Builder
	color raster.Color // The usual color.
}

// quoted puts a backslash before the characters that have a special function in quotation marks.
var quoted = strings.NewReplacer(`\`, `\\`, `"`, `\"`)

// line writes a command.
//
// Parameters:
//   - format: the text of the command, as in [fmt.Sprintf].
//   - values: the values for the text.
func (p *painter) line(format string, values ...any) {
	fmt.Fprintf(p, format, values...)
	p.WriteByte('\n')
}

// fill selects a color.
//
// Parameters:
//   - c: the color. The value nil selects the usual color.
func (p *painter) fill(c *raster.Color) {
	if c == nil {
		c = &p.color
	}
	spec := colors.Spec{Color: *c, Space: raster.SRGB, Depth: 16, HasAlpha: true}
	p.line("fill %s", spec.Hex())
}

// run draws the letters and the lines of a run.
//
// Parameters:
//   - u: the run.
//   - x, y: the position of the letters. The value y is the line on which they stand.
func (p *painter) run(u *run, x, y float64) {
	y -= u.rise
	box := func(top, height float64) {
		p.line("rectangle %s,%s %s,%s", short(x), short(top), short(x+u.width-1), short(top+height-1))
	}
	if u.style.background != nil {
		p.fill(u.style.background)
		box(y-u.Ascent, u.Ascent-u.Descent)
	}
	thick := max(1, math.Ceil(u.UnderlineWidth))
	below := y + math.Floor(-u.UnderlinePosition-u.UnderlineWidth/2)
	for _, one := range []struct {
		rule
		top float64
	}{{u.style.underline, below}, {u.style.overline, y - u.Ascent}, {u.style.strike, y - math.Ceil(u.Em.Y*through)}} {
		if one.line == noLine {
			continue
		}
		color := one.color
		if color == nil {
			color = u.style.color
		}
		p.fill(color)
		switch one.line {
		case wave:
			p.wave(x, one.top, u.width, thick)
		case low:
			box(y-u.Descent-thick, thick)
		case double:
			box(one.top+2*thick, thick)
			fallthrough
		default:
			box(one.top, thick)
		}
	}
	if strings.TrimSpace(u.text) == "" {
		return
	}
	p.fill(u.style.color)
	text := &u.settings.Text
	p.line("font-family \"%s\"\nfont-size %s\nfont-weight %d\nfont-style %s\nkerning %s", quoted.Replace(text.Family),
		short(text.Size), text.Weight, text.Style, short(u.spacing))
	if text.Stretch != "" {
		p.line("font-stretch %s", text.Stretch)
	}
	p.line("text %s,%s \"%s\"", short(x+u.spacing/2), short(y), quoted.Replace(u.text))
}

// wave draws a zigzag line.
//
// Parameters:
//   - x, y: the start.
//   - width: the length of the line.
//   - thick: its thickness.
func (p *painter) wave(x, y, width, thick float64) {
	p.WriteString("polygon")
	step := 2 * thick
	count := int(min(width/step, 1<<12))
	for i := 0; i <= count; i++ {
		fmt.Fprintf(p, " %s,%s", short(x+float64(i)*step), short(y+float64(i%2)*step))
	}
	for i := count; i >= 0; i-- {
		fmt.Fprintf(p, " %s,%s", short(x+float64(i)*step), short(y+float64(i%2)*step+thick))
	}
	p.WriteByte('\n')
}

// short returns a number with not more than three digits after the decimal point.
func short(v float64) string { return number.Format(math.Round(v*1000)/1000, 9) }

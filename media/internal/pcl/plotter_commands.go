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
	"math"

	"github.com/avsuite-go/picturemagic/media/internal/shape"
)

// labelState has the settings for the text of a drawing.
type labelState struct {
	fonts     [2]fontChoice
	shift     int         // Selects one of the fonts.
	direction shape.Point // The direction of the line. Its length is 1.
	size      shape.Point // The size of the letters in points, or 0 for the size of the font.
	slant     float64     // The tangent of the angle.
	origin    int         // The position of the text relative to the pen.
	end       byte        // The character after the text.
	space     shape.Point // Additional space, as a part of the size of a letter.
	start     shape.Point // The start of the line in plotter units.
	started   bool
}

// newLabelState returns the settings of the command "IN".
func newLabelState() labelState {
	font := fontChoice{fontSpec: fontSpec{set: setRoman8, pitch: 9, height: 11.5, typeface: familyLetterGothic}}
	return labelState{fonts: [2]fontChoice{font, font}, direction: shape.Pt(1, 0), origin: 1, end: 3}
}

// cell returns the size of the space for a letter in points.
func (g *plotter) cell() (width, height float64) {
	c := &g.label.fonts[g.label.shift]
	c.find(&g.library)
	width, height = c.column, c.height*1.33
	if s := g.label.size; s.X != 0 && s.Y != 0 {
		width, height = s.X*1.5, s.Y*2
	}
	return width * (1 + g.label.space.X), height * (1 + g.label.space.Y)
}

// advance moves the pen from its position in the direction of the text.
//
// Parameters:
//   - at: the position in plotter units.
//   - along, up: the distances in points.
func (g *plotter) advance(at shape.Point, along, up float64) shape.Point {
	d := g.label.direction
	return shape.Pt(at.X+(along*d.X-up*d.Y)/plotterUnit, at.Y+(along*d.Y+up*d.X)/plotterUnit)
}

// writeLabel draws a text.
//
// Parameters:
//   - text: the text.
func (g *plotter) writeLabel(text []byte) error {
	if err := g.flush(); err != nil {
		return err
	}
	back, ok := g.user.Invert()
	if !ok {
		return nil
	}
	l := &g.label
	if !l.started {
		l.start, l.started = g.user.Apply(g.pen), true
	}
	_, height := g.cell()
	for len(text) > 0 {
		n := 0
		for n < len(text) && text[n] >= ' ' {
			n++
		}
		if n > 0 {
			if err := g.writeLine(codes(g.reading, text[:n]), back); err != nil {
				return err
			}
			text = text[n:]
			continue
		}
		switch at := g.user.Apply(g.pen); text[0] {
		case '\r':
			g.pen = back.Apply(l.start)
		case '\n':
			l.start = g.advance(l.start, 0, -height)
			g.pen = back.Apply(g.advance(at, 0, -height))
		case '\b':
			width, _ := g.cell()
			g.pen = back.Apply(g.advance(at, -width, 0))
		case 0x0e, 0x0f:
			l.shift = int(0x0f - text[0])
		}
		text = text[1:]
	}
	return nil
}

// writeLine draws the letters of one line.
//
// Parameters:
//   - list: the codes of the letters.
//   - back: changes plotter units to those of the user.
func (g *plotter) writeLine(list []int, back shape.Matrix) error {
	l := &g.label
	c := &l.fonts[l.shift]
	font := c.find(&g.library)
	const capital = 0.7 // The height of a capital letter for the size 1.
	stretch := shape.Pt(1, 1)
	if l.size.X != 0 && l.size.Y != 0 {
		stretch = shape.Pt(l.size.X*1.5/max(c.column, 0.01), l.size.Y/(c.height*capital))
		if c.proportional {
			stretch.X = l.size.X / (c.height * capital * 0.75)
		}
	}
	var area shape.Path
	at := 0.0
	for _, code := range list {
		s, found := font.letter(code)
		step := s.advance
		if !found || !c.proportional || code == ' ' {
			step = c.column
		}
		if found {
			m := s.matrix.Then(shape.Matrix{stretch.X, 0, 0, -stretch.Y, at, 0}) // From here, the positions increase to the top.
			area.Add(s.path, m.Then(shape.Matrix{1, 0, l.slant, 1, 0, 0}))
		}
		at += step * stretch.X * (1 + l.space.X)
	}
	// The numbers of the positions are 1 to 9, from the lower left to the upper right. The numbers from 11 have a distance to the pen.
	height := c.height * capital * stretch.Y
	column, row := (l.origin%10-1)/3, (l.origin%10-1)%3
	left, down := -at*float64(column)/2, -height*float64(row)/2
	if l.origin > 10 {
		left += height / 2 * float64(1-column)
		down += height / 2 * float64(1-row)
	}
	d := l.direction
	pen := g.user.Apply(g.pen)
	from := g.advance(pen, left, down)
	m := shape.Matrix{d.X, d.Y, -d.Y, d.X, 0, 0}.Then(shape.Matrix{1 / plotterUnit, 0, 0, 1 / plotterUnit, from.X, from.Y}).Then(g.paperMatrix())
	var path shape.Path
	path.Add(&area, m)
	if column == 0 {
		g.pen = back.Apply(g.advance(pen, at, 0))
	}
	return g.within(func() error { return g.paint(&path, false, g.ink(pattern{})) })
}

// setFont is the commands "SD" and "AD".
//
// Parameters:
//   - index: selects the first or the second font.
//   - v: pairs of the number of a property and its value.
func (g *plotter) setFont(index int, v []float64) {
	c := &g.label.fonts[index]
	if len(v) == 0 {
		*c = newLabelState().fonts[0]
	}
	c.change(func(s *fontSpec) {
		for ; len(v) >= 2; v = v[2:] {
			switch value := v[1]; int(v[0]) {
			case 1:
				s.set = int(math.Abs(value))
			case 2:
				s.proportional = value != 0
			case 3:
				s.pitch = math.Abs(value)
			case 4:
				s.height = math.Abs(value)
			case 5:
				s.style = int(math.Abs(value))
			case 6:
				s.weight = int(value)
			case 7:
				s.typeface = int(math.Abs(value))
			}
		}
	})
}

// turnLabel is the commands "DI" and "DR".
//
// Parameters:
//   - v: the two parts of the direction, or nothing for a horizontal text.
//   - x, y: the units.
func (g *plotter) turnLabel(v []float64, x, y float64) {
	g.label.direction, g.label.started = shape.Pt(1, 0), false
	if len(v) >= 2 {
		if size := math.Hypot(v[0]*x, v[1]*y); size > 0 {
			g.label.direction = shape.Pt(v[0]*x/size, v[1]*y/size)
		}
	}
}

// plotTexts has the commands with a text. They read it from the program.
var plotTexts map[string]func(g *plotter, r *plotReader) error

func init() {
	plotTexts = map[string]func(g *plotter, r *plotReader) error{
		"LB": func(g *plotter, r *plotReader) error { return g.writeLabel(r.until(g.label.end, g.label.end)) },
		"PE": func(g *plotter, r *plotReader) error { g.encoded(r.until(';', ';')); return nil },
		"CO": func(_ *plotter, r *plotReader) error {
			if r.until('"', ';'); len(r.data) > 0 {
				r.until('"', ';')
			}
			return nil
		},
		"DT": func(g *plotter, r *plotReader) error {
			g.label.end = 3
			if len(r.data) > 0 && r.data[0] != ';' {
				g.label.end, r.data = r.data[0], r.data[1:]
			}
			r.numbers()
			return nil
		},
		"SM": func(_ *plotter, r *plotReader) error { r.until(';', ';'); return nil },
	}
}

// at returns a parameter, or a different value if the command does not have it.
//
// Parameters:
//   - v: the parameters.
//   - i: the number of the parameter.
//   - usual: the other value.
func at(v []float64, i int, usual float64) float64 {
	if i < len(v) {
		return v[i]
	}
	return usual
}

// dashes has the patterns of lines in percent: the lengths of lines and spaces.
var dashes = [][]float64{nil, {0, 100}, {50, 50}, {70, 30}, {80, 10, 0, 10}, {70, 10, 10, 10}, {50, 10, 10, 10, 10, 10},
	{70, 10, 0, 10, 0, 10}, {50, 10, 0, 10, 10, 10, 0, 10}}

// box returns the command for a rectangle.
//
// Parameters:
//   - fill: paints the area. If it is false, the command paints only the edge.
//   - relative: the parameters are the size. If it is false, they are the opposite corner.
func box(fill, relative bool) func(g *plotter, v []float64) error {
	return func(g *plotter, v []float64) error {
		if len(v) < 2 {
			return nil
		}
		size := shape.Pt(v[0], v[1])
		if !relative {
			size = shape.Pt(size.X-g.pen.X, size.Y-g.pen.Y)
		}
		return g.closed(fill, func(path *shape.Path) { path.Rectangle(g.user, g.pen.X, g.pen.Y, size.X, size.Y) })
	}
}

// wedge returns the command for a part of a circle with its center.
//
// Parameters:
//   - fill: refer to [box].
func wedge(fill bool) func(g *plotter, v []float64) error {
	return func(g *plotter, v []float64) error {
		if len(v) < 3 {
			return nil
		}
		start := v[1]
		if v[0] < 0 {
			start += 180
		}
		return g.closed(fill, func(path *shape.Path) {
			if math.Abs(v[2]) < 360 {
				path.Move(g.user.Apply(g.pen))
			}
			path.Arc(g.user, g.pen, math.Abs(v[0]), start, start+min(max(v[2], -360), 360))
			path.CloseLine()
		})
	}
}

// line returns a command that first paints the current line, because it changes the properties of the pen.
func line(change func(g *plotter, v []float64)) func(g *plotter, v []float64) error {
	return func(g *plotter, v []float64) error {
		err := g.flush()
		change(g, v)
		return err
	}
}

// plotCommands has the commands with numbers.
var plotCommands map[string]func(g *plotter, v []float64) error

func init() {
	plotCommands = map[string]func(g *plotter, v []float64) error{
		"IN": line(func(g *plotter, _ []float64) { g.initialize() }),
		"DF": line(func(g *plotter, _ []float64) {
			low, high, pen, rotation := g.low, g.high, g.user.Apply(g.pen), g.rotation
			g.initialize()
			g.low, g.high, g.pen, g.rotation = low, high, pen, rotation
		}),
		"PU": func(g *plotter, v []float64) error { g.down = false; g.moves(v, g.relative); return nil },
		"PD": func(g *plotter, v []float64) error { g.down = true; g.moves(v, g.relative); return nil },
		"PA": func(g *plotter, v []float64) error {
			if g.relative = false; len(v) > 1 {
				g.moves(v, false)
			}
			g.label.started = false
			return nil
		},
		"PR": func(g *plotter, v []float64) error {
			if g.relative = true; len(v) > 1 {
				g.moves(v, true)
			}
			g.label.started = false
			return nil
		},
		"SP": line(func(g *plotter, v []float64) { g.color = int(math.Abs(at(v, 0, 0))) }),
		"PW": line(func(g *plotter, v []float64) {
			if len(v) == 0 {
				clear(g.widths)
				return
			}
			if len(v) > 1 {
				g.widths[int(v[1])] = math.Abs(v[0])
				return
			}
			for i := range max(len(g.colors.list), g.color+1) {
				if i <= 256 {
					g.widths[i] = math.Abs(v[0])
				}
			}
			g.widths[g.color] = math.Abs(v[0])
		}),
		"WU": line(func(g *plotter, v []float64) { g.wide = at(v, 0, 0) == 1; clear(g.widths) }),
		"NP": line(func(g *plotter, v []float64) {
			bits := 1
			for count := int(at(v, 0, 8)); bits < 8 && 1<<bits < count; {
				bits++
			}
			g.colors = newPalette(spaceRGB, bits)
			// The pens have the usual colors of a plotter, and not those of a picture.
			for i, c := range [][3]byte{white, black, {255, 0, 0}, {0, 255, 0}, {255, 255, 0}, {0, 0, 255}, {255, 0, 255}, {0, 255, 255}} {
				if i < len(g.colors.list) {
					g.colors.list[i] = c
				}
			}
		}),
		"PC": line(func(g *plotter, v []float64) {
			if len(v) >= 4 && v[0] >= 0 {
				g.colors.put(int(v[0]), [3]float64{v[1], v[2], v[3]})
			}
		}),
		"CR": line(func(g *plotter, v []float64) {
			for i := range 3 {
				low, high := at(v, 2*i, 0), at(v, 2*i+1, math.MaxUint8)
				if low != high {
					g.colors.low[i], g.colors.high[i] = low, high
				}
			}
		}),
		"LT": line(func(g *plotter, v []float64) {
			g.dash = nil
			if len(v) == 0 {
				return
			}
			if kind := int(math.Abs(v[0])); kind < len(dashes) {
				g.dash = dashes[kind]
				if v[0] == 0 {
					g.dash = dashes[1]
				}
			}
			g.dashSize = math.Abs(at(v, 1, g.dashSize))
			if len(v) > 2 {
				g.dashExact = v[2] == 1
			}
		}),
		"LA": line(func(g *plotter, v []float64) {
			if len(v) == 0 {
				g.nib = shape.Pen{Miter: 5}
			}
			for ; len(v) >= 2; v = v[2:] {
				switch kind := int(v[1]); int(v[0]) {
				case 1:
					g.nib.Cap = map[int]int{2: 2, 3: 1, 4: 1}[kind]
				case 2:
					g.nib.Join = map[int]int{3: 1, 4: 1, 5: 2, 6: 2}[kind]
				case 3:
					g.nib.Miter = max(v[1], 1)
				}
			}
		}),
		"SV": line(func(g *plotter, v []float64) {
			kinds := map[int]int{1: shade, 21: hatch, 22: stored}
			g.screen = pattern{kinds[int(at(v, 0, 0))], int(at(v, 1, 0))}
		}),
		"FT": func(g *plotter, v []float64) error {
			g.fillKind, g.fillValue = int(at(v, 0, 1)), [2]float64{at(v, 1, 0), at(v, 2, 0)}
			return nil
		},
		"TR": func(g *plotter, v []float64) error { g.sourceOpaque = at(v, 0, 1) == 0; return nil },
		"MC": func(g *plotter, v []float64) error {
			g.operation = int(at(v, 1, usualOperation)) & 0xff
			if at(v, 0, 0) == 0 {
				g.operation = usualOperation
			}
			return nil
		},
		"IP": func(g *plotter, v []float64) error {
			size := shape.Pt(g.high.X-g.low.X, g.high.Y-g.low.Y)
			switch {
			case len(v) >= 4:
				g.low, g.high = shape.Pt(v[0], v[1]), shape.Pt(v[2], v[3])
			case len(v) >= 2:
				g.low = shape.Pt(v[0], v[1])
				g.high = shape.Pt(v[0]+size.X, v[1]+size.Y)
			default:
				g.low, g.high = shape.Point{}, g.limits()
			}
			return nil
		},
		"IR": func(g *plotter, v []float64) error {
			limits := g.limits()
			g.low = shape.Pt(limits.X*at(v, 0, 0)/100, limits.Y*at(v, 1, 0)/100)
			g.high = shape.Pt(limits.X*at(v, 2, 100)/100, limits.Y*at(v, 3, 100)/100)
			return nil
		},
		"IW": line(func(g *plotter, v []float64) {
			if g.window = nil; len(v) >= 4 {
				g.window = &[2]shape.Point{g.user.Apply(shape.Pt(v[0], v[1])), g.user.Apply(shape.Pt(v[2], v[3]))}
			}
		}),
		"SC": func(g *plotter, v []float64) error { g.scale(v); return nil },
		"RO": line(func(g *plotter, v []float64) { g.rotation = int(math.Abs(at(v, 0, 0))/90) % 4 }),
		"PS": line(func(g *plotter, v []float64) {
			if g.standalone && !g.Marked && at(v, 0, 0) > 0 {
				width := v[0] * plotterUnit
				size := paper{at(v, 1, v[0]) * plotterUnit, width} // The first number is the length of the paper in the direction of the lines.
				if longest := 200.0 * points; size.width > longest || size.height > longest {
					return
				}
				g.sheet.width, g.sheet.height = size.height, size.width
				g.initialize()
			}
		}),
		"PG": func(g *plotter, _ []float64) error {
			if err := g.flush(); err != nil || !g.Marked || !g.standalone {
				return err
			}
			return g.finishPage()
		},
		"AA": func(g *plotter, v []float64) error {
			if len(v) >= 3 {
				g.arc(shape.Pt(v[0], v[1]), v[2])
			}
			return nil
		},
		"AR": func(g *plotter, v []float64) error {
			if len(v) >= 3 {
				g.arc(shape.Pt(g.pen.X+v[0], g.pen.Y+v[1]), v[2])
			}
			return nil
		},
		"AT": func(g *plotter, v []float64) error {
			if len(v) >= 4 {
				g.arcThrough(shape.Pt(v[0], v[1]), shape.Pt(v[2], v[3]))
			}
			return nil
		},
		"RT": func(g *plotter, v []float64) error {
			if len(v) >= 4 {
				g.arcThrough(shape.Pt(g.pen.X+v[0], g.pen.Y+v[1]), shape.Pt(g.pen.X+v[2], g.pen.Y+v[3]))
			}
			return nil
		},
		"CI": func(g *plotter, v []float64) error {
			if len(v) > 0 {
				path, radius := g.target(), math.Abs(v[0])
				path.Move(g.user.Apply(shape.Pt(g.pen.X+radius, g.pen.Y)))
				path.Arc(g.user, g.pen, radius, 0, 360)
				path.CloseLine()
			}
			return nil
		},
		"BZ": func(g *plotter, v []float64) error { g.curves(v, false); return nil },
		"BR": func(g *plotter, v []float64) error { g.curves(v, true); return nil },
		"RA": box(true, false),
		"RR": box(true, true),
		"EA": box(false, false),
		"ER": box(false, true),
		"WG": wedge(true),
		"EW": wedge(false),
		"PM": func(g *plotter, v []float64) error {
			switch int(at(v, 0, 0)) {
			case 0:
				err := g.flush()
				g.polygon, g.polygonMode, g.before = &shape.Path{}, true, g.pen
				g.polygon.Move(g.user.Apply(g.pen))
				return err
			case 1:
				if g.polygonMode {
					g.polygon.CloseLine()
				}
			case 2:
				if g.polygonMode {
					g.polygon.CloseLine()
					g.polygonMode, g.pen = false, g.before
				}
			}
			return nil
		},
		"FP": func(g *plotter, v []float64) error {
			if g.polygon == nil || g.polygonMode {
				return nil
			}
			return g.fillArea(g.polygon, at(v, 0, 0) == 0)
		},
		"EP": func(g *plotter, _ []float64) error {
			if g.polygon == nil || g.polygonMode {
				return nil
			}
			if err := g.flush(); err != nil {
				return err
			}
			return g.stroke(g.polygon, g.ink(g.screen))
		},
		"SD": func(g *plotter, v []float64) error { g.setFont(0, v); return nil },
		"AD": func(g *plotter, v []float64) error { g.setFont(1, v); return nil },
		"SS": func(g *plotter, _ []float64) error { g.label.shift = 0; return nil },
		"SA": func(g *plotter, _ []float64) error { g.label.shift = 1; return nil },
		"SI": func(g *plotter, v []float64) error {
			g.label.size = shape.Pt(at(v, 0, 0)*10*millimeter, at(v, 1, 0)*10*millimeter)
			return nil
		},
		"SR": func(g *plotter, v []float64) error {
			width, height := math.Abs(g.high.X-g.low.X)*plotterUnit, math.Abs(g.high.Y-g.low.Y)*plotterUnit
			g.label.size = shape.Pt(at(v, 0, 0.75)/100*width, at(v, 1, 1.5)/100*height)
			return nil
		},
		"SL": func(g *plotter, v []float64) error { g.label.slant = min(max(at(v, 0, 0), -10), 10); return nil },
		"DI": func(g *plotter, v []float64) error { g.turnLabel(v, 1, 1); return nil },
		"DR": func(g *plotter, v []float64) error {
			g.turnLabel(v, g.high.X-g.low.X, g.high.Y-g.low.Y)
			return nil
		},
		"LO": func(g *plotter, v []float64) error {
			g.label.origin = 1
			if n := int(at(v, 0, 1)); n >= 1 && n <= 19 && n != 10 {
				g.label.origin = n
			}
			return nil
		},
		"ES": func(g *plotter, v []float64) error { g.label.space = shape.Pt(at(v, 0, 0), at(v, 1, 0)); return nil },
		"CP": func(g *plotter, v []float64) error {
			back, ok := g.user.Invert()
			if !ok {
				return nil
			}
			width, height := g.cell()
			pen := g.user.Apply(g.pen)
			if len(v) < 2 { // The same as a new line.
				if g.label.started {
					pen = g.label.start
				}
				v = []float64{0, -1}
			}
			g.pen = back.Apply(g.advance(pen, v[0]*width, v[1]*height))
			g.label.started = false
			return nil
		},
	}
}

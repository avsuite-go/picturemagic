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
	"strconv"

	"github.com/avsuite-go/picturemagic/media/internal/shape"
)

// plotterUnit is the unit of the language HP-GL/2 in points.
const plotterUnit = points / 1016.0

// plotter executes HP-GL/2 commands. It draws in a frame on the page. The vertical positions increase from the bottom to the top.
type plotter struct {
	*printer
	frameSize  shape.Point // The size of the frame, or 0 for the usual size.
	anchor     shape.Point // The position of the frame on the logical page.
	anchored   bool
	plotSize   shape.Point // The size of the drawing, which the frame makes smaller or larger, or 0.
	standalone bool        // The document has only HP-GL/2 commands. Then it can select the size of the paper.
	plotState
}

// plotState has the settings that the command "IN" changes to their first values.
type plotState struct {
	low, high   shape.Point // The positions P1 and P2 in plotter units.
	user        shape.Matrix
	rotation    int
	window      *[2]shape.Point // Limits the painted area. The unit is a plotter unit.
	pen         shape.Point     // The position in the units of the user.
	down        bool
	relative    bool
	line        shape.Path // The line that the pen draws now, in plotter units.
	polygon     *shape.Path
	polygonMode bool
	before      shape.Point // The position before the polygon.
	color       int         // The number of the pen.
	widths      map[int]float64
	wide        bool // The widths are parts of the distance between P1 and P2.
	nib         shape.Pen
	dash        []float64
	dashSize    float64
	dashExact   bool // The size of the dash is in millimeters.
	fillKind    int
	fillValue   [2]float64
	screen      pattern
	label       labelState
}

// newPlotter makes a plotter that draws on the pages of a printer.
func newPlotter(p *printer) *plotter { return &plotter{printer: p} }

// reset gives all settings their first values.
func (g *plotter) reset() {
	*g = plotter{printer: g.printer}
	g.initialize()
}

// newFrame selects the usual frame for a different paper.
func (g *plotter) newFrame() {
	g.anchored, g.frameSize, g.plotSize = false, shape.Point{}, shape.Point{}
	g.initialize()
}

// initialize is the command "IN".
func (g *plotter) initialize() {
	const usualWidth, usualDash = 0.35, 4
	g.plotState = plotState{user: shape.Identity, widths: map[int]float64{}, nib: shape.Pen{Width: usualWidth, Miter: 5}, color: 1,
		dashSize: usualDash, fillKind: 1, label: newLabelState()}
	g.high = g.limits()
}

// place returns the position of the frame on the logical page, and its size in points.
func (g *plotter) place() (at, size shape.Point) {
	width, height, _ := g.logicalPage()
	at, size = shape.Pt(0, points/2), g.frameSize
	if g.anchored {
		at = g.anchor
	}
	if size.X == 0 {
		size.X = width
	}
	if size.Y == 0 {
		size.Y = height - points
	}
	if g.standalone {
		at, size = shape.Point{}, shape.Pt(width, height)
	}
	return at, size
}

// limits returns the size of the frame in plotter units.
func (g *plotter) limits() shape.Point {
	_, size := g.place()
	if g.plotSize.X > 0 {
		size.X = g.plotSize.X
	}
	if g.plotSize.Y > 0 {
		size.Y = g.plotSize.Y
	}
	return shape.Pt(size.X/plotterUnit, size.Y/plotterUnit)
}

// paperMatrix returns the matrix that changes plotter units to positions on the PDF page.
func (g *plotter) paperMatrix() shape.Matrix {
	at, size := g.place()
	limits := g.limits()
	_, _, m := g.logicalPage()
	turn := [4]shape.Matrix{shape.Identity, {0, 1, -1, 0, limits.X, 0}, {-1, 0, 0, -1, limits.X, limits.Y}, {0, -1, 1, 0, 0, limits.Y}}[g.rotation]
	return turn.Then(shape.Matrix{size.X / limits.X, 0, 0, -size.Y / limits.Y, at.X, at.Y + size.Y}).Then(m)
}

// zoom returns the factor by which the frame changes the size of the drawing.
func (g *plotter) zoom() float64 {
	return math.Sqrt(math.Abs(g.paperMatrix().Determinant())) / plotterUnit
}

// enter is the PCL command that starts the language.
//
// Parameters:
//   - mode: tells where the pen starts.
//   - program: the HP-GL/2 commands.
func (g *plotter) enter(mode int, program []byte) error {
	if mode < 0 && !g.standalone {
		g.standalone = true
		g.initialize()
	}
	if mode == 1 || mode == 3 {
		inverse, ok := g.paperMatrix().Invert()
		back, ok2 := g.user.Invert()
		if ok && ok2 {
			_, _, m := g.frame()
			g.pen = back.Apply(inverse.Apply(m.Apply(g.at)))
		}
	}
	if err := g.run(program); err != nil {
		return err
	}
	return g.flush()
}

// leave is the PCL command that ends the language.
//
// Parameters:
//   - mode: tells where the cursor continues.
func (g *plotter) leave(mode int) {
	if mode != 1 {
		return
	}
	_, _, m := g.frame()
	if inverse, ok := m.Invert(); ok {
		g.at, g.moved = inverse.Apply(g.paperMatrix().Apply(g.user.Apply(g.pen))), true
	}
}

// plotReader reads the parameters of commands.
type plotReader struct{ data []byte }

// numbers returns the numbers up to the next command.
func (r *plotReader) numbers() (list []float64) {
	for len(r.data) > 0 {
		n := 0
		for n < len(r.data) && (r.data[n] >= '0' && r.data[n] <= '9' || r.data[n] == '.' || n == 0 && (r.data[n] == '-' || r.data[n] == '+')) {
			n++
		}
		if n > 0 {
			if v, err := strconv.ParseFloat(string(r.data[:n]), 64); err == nil {
				list = append(list, min(max(v, -1e9), 1e9))
			}
			r.data = r.data[n:]
			continue
		}
		if r.data[0] != ',' && r.data[0] > ' ' {
			break
		}
		r.data = r.data[1:]
	}
	if len(r.data) > 0 && r.data[0] == ';' {
		r.data = r.data[1:]
	}
	return list
}

// until returns the bytes before one of two bytes, and removes them and the byte after them.
func (r *plotReader) until(a, b byte) []byte {
	n := 0
	for n < len(r.data) && r.data[n] != a && r.data[n] != b {
		n++
	}
	part := r.data[:n]
	r.data = r.data[min(n+1, len(r.data)):]
	return part
}

// run executes HP-GL/2 commands.
func (g *plotter) run(program []byte) error {
	letter := func(b byte) bool { return b|0x20 >= 'a' && b|0x20 <= 'z' }
	r := &plotReader{program}
	for len(r.data) >= 2 {
		if !letter(r.data[0]) || !letter(r.data[1]) {
			r.data = r.data[1:]
			continue
		}
		name := string([]byte{r.data[0] &^ 0x20, r.data[1] &^ 0x20})
		r.data = r.data[2:]
		if run, found := plotTexts[name]; found {
			if err := run(g, r); err != nil {
				return err
			}
			continue
		}
		list := r.numbers()
		if run, found := plotCommands[name]; found {
			if err := run(g, list); err != nil {
				return err
			}
		}
		if len(g.line.Segments) > 1<<16 || g.polygon != nil && len(g.polygon.Segments) > 1<<20 {
			if err := g.flush(); err != nil {
				return err
			}
			if g.polygon != nil && len(g.polygon.Segments) > 1<<20 {
				return ErrSize
			}
		}
	}
	return nil
}

// target returns the path for new lines.
func (g *plotter) target() *shape.Path {
	if g.polygonMode {
		return g.polygon
	}
	return &g.line
}

// moveTo moves the pen. If the pen is down, it draws a line.
//
// Parameters:
//   - to: the position in the units of the user.
func (g *plotter) moveTo(to shape.Point) {
	path := g.target()
	if g.down {
		if from := g.user.Apply(g.pen); !path.Open || path.Current != from {
			path.Move(from)
		}
		path.Line(g.user.Apply(to))
	} else if g.polygonMode {
		path.Move(g.user.Apply(to))
	}
	g.pen = to
}

// moves moves the pen to many positions.
//
// Parameters:
//   - list: pairs of numbers.
//   - relative: the positions are relative to the last one.
func (g *plotter) moves(list []float64, relative bool) {
	if len(list) < 2 && g.down && !g.polygonMode { // The pen paints a dot.
		g.moveTo(g.pen)
	}
	for ; len(list) >= 2; list = list[2:] {
		to := shape.Pt(list[0], list[1])
		if relative {
			to = shape.Pt(g.pen.X+to.X, g.pen.Y+to.Y)
		}
		g.moveTo(to)
	}
}

// diagonal returns the distance between P1 and P2 in plotter units.
func (g *plotter) diagonal() float64 { return math.Hypot(g.high.X-g.low.X, g.high.Y-g.low.Y) }

// ink returns the color of the pen with a pattern.
func (g *plotter) ink(q pattern) ink {
	foreground := g.foreground
	g.foreground = g.colors.at(g.color)
	i := g.printer.ink(q, false)
	g.foreground = foreground
	return i
}

// width returns the width of the pen in points.
func (g *plotter) width() float64 {
	width, found := g.widths[g.color]
	if g.wide {
		if !found {
			width = 0.1
		}
		return width / 100 * g.diagonal() * plotterUnit * g.zoom()
	}
	if !found {
		width = 0.35
	}
	return width * millimeter * g.zoom()
}

// flush paints the lines of the pen.
func (g *plotter) flush() error {
	line := g.line
	g.line = shape.Path{}
	return g.stroke(&line, g.ink(g.screen))
}

// stroke paints a line.
//
// Parameters:
//   - line: the line in plotter units.
//   - with: the color.
func (g *plotter) stroke(line *shape.Path, with ink) error {
	if len(line.Segments) == 0 {
		return nil
	}
	if err := g.spend(100 * len(line.Segments)); err != nil {
		return err
	}
	pen := g.nib
	pen.Width = g.width()
	if len(g.dash) > 0 {
		size := g.dashSize * millimeter * g.zoom()
		if !g.dashExact {
			size = g.dashSize / 100 * g.diagonal() * plotterUnit * g.zoom()
		}
		pen.Dash = nil
		for _, v := range g.dash {
			pen.Dash = append(pen.Dash, v/100*size)
		}
	}
	pen = pen.Visible(1, g.options.Pixel)
	var path shape.Path
	path.Add(line, g.paperMatrix())
	return g.within(func() error { return g.paint(path.Outline(shape.Identity, &pen), false, with) })
}

// within paints in the frame and in the window.
//
// Parameters:
//   - paint: the function that paints.
func (g *plotter) within(paint func() error) error {
	before, m, limits := g.area, g.paperMatrix(), g.limits()
	defer func() { g.area = before }()
	if g.rotation%2 != 0 {
		limits.X, limits.Y = limits.Y, limits.X
	}
	rectangles := [][2]shape.Point{{{}, limits}}
	if g.window != nil {
		rectangles = append(rectangles, *g.window)
	}
	for _, r := range rectangles {
		var area shape.Path
		area.Rectangle(m, r[0].X, r[0].Y, r[1].X-r[0].X, r[1].Y-r[0].Y)
		if err := g.limitTo(area, false); err != nil {
			return err
		}
	}
	return paint()
}

// fillArea paints an area with the current pattern.
//
// Parameters:
//   - area: the area in plotter units.
//   - evenOdd: an area with an even number of lines around it is not a part of the path.
func (g *plotter) fillArea(area *shape.Path, evenOdd bool) error {
	if err := g.flush(); err != nil {
		return err
	}
	var path shape.Path
	path.Add(area, g.paperMatrix())
	return g.within(func() error {
		q := pattern{}
		switch id := int(g.fillValue[0]); g.fillKind {
		case 3, 4:
			if err := g.limitTo(path, evenOdd); err != nil {
				return err
			}
			return g.hatch(&path)
		case 10:
			q = pattern{shade, id}
		case 21:
			q = pattern{hatch, id}
		case 22:
			q = pattern{stored, id}
		}
		return g.paint(&path, evenOdd, g.ink(q))
	})
}

// hatch paints parallel lines.
//
// Parameters:
//   - area: contains the lines, on the PDF page.
func (g *plotter) hatch(area *shape.Path) error {
	const most = 2000
	spacing := g.fillValue[0] * math.Sqrt(math.Abs(g.user.Determinant())) * plotterUnit * g.zoom()
	if g.fillValue[0] == 0 {
		spacing = g.diagonal() / 100 * plotterUnit * g.zoom()
	}
	low, high := area.Box(shape.Identity)
	center := shape.Pt((low.X+high.X)/2, (low.Y+high.Y)/2)
	radius := math.Hypot(high.X-low.X, high.Y-low.Y) / 2
	spacing = max(math.Abs(spacing), 2*radius/most, 1e-3)
	pen := shape.Pen{Width: g.width()}
	pen = pen.Visible(1, g.options.Pixel)
	var lines shape.Path
	for turn := 0; turn < g.fillKind-2; turn++ {
		sin, cos := math.Sincos(g.fillValue[1]*math.Pi/180 + float64(turn)*math.Pi/2)
		for d := -math.Floor(radius/spacing) * spacing; d <= radius; d += spacing {
			at := shape.Pt(center.X-sin*d, center.Y+cos*d)
			lines.Move(shape.Pt(at.X-cos*radius, at.Y-sin*radius))
			lines.Line(shape.Pt(at.X+cos*radius, at.Y+sin*radius))
		}
	}
	return g.paint(lines.Outline(shape.Identity, &pen), false, g.ink(pattern{}))
}

// closed makes a figure and paints it.
//
// Parameters:
//   - fill: paints the area. If it is false, the function paints only its edge.
//   - add: adds the figure to a path, in plotter units.
func (g *plotter) closed(fill bool, add func(path *shape.Path)) error {
	var path shape.Path
	add(&path)
	g.polygon = &path
	if fill {
		return g.fillArea(&path, true)
	}
	if err := g.flush(); err != nil {
		return err
	}
	return g.stroke(&path, g.ink(g.screen))
}

// arc draws a part of a circle with the pen.
//
// Parameters:
//   - center: the center in the units of the user.
//   - sweep: the angle in degrees. A positive angle turns to the left.
func (g *plotter) arc(center shape.Point, sweep float64) {
	from := math.Atan2(g.pen.Y-center.Y, g.pen.X-center.X) * 180 / math.Pi
	radius := math.Hypot(g.pen.X-center.X, g.pen.Y-center.Y)
	sweep = min(max(sweep, -360), 360)
	sin, cos := math.Sincos((from + sweep) * math.Pi / 180)
	if g.down || g.polygonMode {
		path := g.target()
		if start := g.user.Apply(g.pen); !path.Open || path.Current != start {
			path.Move(start)
		}
		path.Arc(g.user, center, radius, from, from+sweep)
	}
	g.pen = shape.Pt(center.X+radius*cos, center.Y+radius*sin)
}

// arcThrough draws a part of a circle through three points.
//
// Parameters:
//   - middle, end: the second and the third point. The pen is at the first one.
func (g *plotter) arcThrough(middle, end shape.Point) {
	a, b, c := g.pen, middle, end
	d := 2 * (a.X*(b.Y-c.Y) + b.X*(c.Y-a.Y) + c.X*(a.Y-b.Y))
	if math.Abs(d) < 1e-9 {
		g.moveTo(end)
		return
	}
	square := func(p shape.Point) float64 { return p.X*p.X + p.Y*p.Y }
	center := shape.Pt((square(a)*(b.Y-c.Y)+square(b)*(c.Y-a.Y)+square(c)*(a.Y-b.Y))/d,
		(square(a)*(c.X-b.X)+square(b)*(a.X-c.X)+square(c)*(b.X-a.X))/d)
	angle := func(p shape.Point) float64 { return math.Atan2(p.Y-center.Y, p.X-center.X) * 180 / math.Pi }
	turn := func(from, to float64) float64 { return math.Mod(to-from+720, 360) }
	sweep := turn(angle(a), angle(c))
	if turn(angle(a), angle(b)) > sweep {
		sweep -= 360
	}
	g.arc(center, sweep)
	g.pen = end
}

// curves draws Bézier curves.
//
// Parameters:
//   - list: three positions for each curve.
//   - relative: the positions are relative to the start of the curve.
func (g *plotter) curves(list []float64, relative bool) {
	for ; len(list) >= 6; list = list[6:] {
		var points [3]shape.Point
		for i := range points {
			points[i] = shape.Pt(list[2*i], list[2*i+1])
			if relative {
				points[i] = shape.Pt(points[i].X+g.pen.X, points[i].Y+g.pen.Y)
			}
		}
		if g.down {
			path := g.target()
			if start := g.user.Apply(g.pen); !path.Open || path.Current != start {
				path.Move(start)
			}
			path.Curve(g.user.Apply(points[0]), g.user.Apply(points[1]), g.user.Apply(points[2]))
		}
		g.pen = points[2]
	}
}

// encoded is the command "PE", which has positions in a short notation.
//
// Parameters:
//   - data: the characters.
func (g *plotter) encoded(data []byte) {
	base, first, fraction := 64, byte(191), 0
	absolute, up := false, false
	// number reads a number. The last digit has a different range of characters.
	number := func() (float64, bool) {
		value, factor := 0.0, 1.0
		for i, b := range data {
			last := b >= first
			digit := int(b) - 63
			if last {
				digit = int(b) - int(first)
			} else if b < 63 {
				if b <= ' ' {
					continue
				}
				data = data[i:]
				return 0, false
			}
			value += float64(digit) * factor
			factor *= float64(base)
			if last {
				data = data[i+1:]
				half := math.Floor(value / 2)
				if math.Mod(value, 2) != 0 {
					half = -half
				}
				return half, true
			}
		}
		data = nil
		return 0, false
	}
	for len(data) > 0 {
		b := data[0]
		if b >= 63 {
			x, ok := number()
			y, ok2 := number()
			if !ok || !ok2 {
				continue
			}
			x, y = math.Ldexp(x, -fraction), math.Ldexp(y, -fraction)
			before := g.down
			g.down = !up
			g.moves([]float64{x, y}, !absolute)
			g.down = before
			absolute, up = false, false
			continue
		}
		data = data[1:]
		switch b {
		case '7':
			base, first = 32, 95
		case '<':
			up = true
		case '=':
			absolute = true
		case '>':
			if v, ok := number(); ok {
				fraction = int(min(max(v, -30), 30))
			}
		case ':':
			if v, ok := number(); ok {
				if g.flush() == nil {
					g.color = int(math.Abs(v))
				}
			}
		}
	}
	g.down = true
}

// scale is the command "SC". It selects the units of the user.
//
// Parameters:
//   - v: the smallest and the largest position in each direction, and possibly the kind.
func (g *plotter) scale(v []float64) {
	place := g.user.Apply(g.pen) // The pen stays at its place.
	g.user = shape.Identity
	if len(v) >= 4 {
		width, height := g.high.X-g.low.X, g.high.Y-g.low.Y
		kind := 0
		if len(v) > 4 {
			kind = int(v[4])
		}
		var x, y float64
		if kind == 2 { // The second number of each pair is a factor.
			x, y = v[1], v[3]
			g.user = shape.Matrix{x, 0, 0, y, g.low.X - v[0]*x, g.low.Y - v[2]*y}
		} else if v[0] != v[1] && v[2] != v[3] {
			x, y = width/(v[1]-v[0]), height/(v[3]-v[2])
			left, bottom := g.low.X, g.low.Y
			if kind == 1 {
				share := [2]float64{0.5, 0.5}
				if len(v) > 6 {
					share = [2]float64{v[5] / 100, v[6] / 100}
				}
				smaller := min(math.Abs(x), math.Abs(y))
				x, y = math.Copysign(smaller, x), math.Copysign(smaller, y)
				left += (width - x*(v[1]-v[0])) * share[0]
				bottom += (height - y*(v[3]-v[2])) * share[1]
			}
			g.user = shape.Matrix{x, 0, 0, y, left - v[0]*x, bottom - v[2]*y}
		}
	}
	inverse, ok := g.user.Invert()
	if !ok {
		g.user, inverse = shape.Identity, shape.Identity
	}
	g.pen = inverse.Apply(place)
}

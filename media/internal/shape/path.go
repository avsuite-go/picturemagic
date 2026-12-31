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

package shape

import (
	"math"
	"slices"
)

// Segment is a part of a path. The kinds have the letters of the operators in a PDF file.
type Segment struct {
	Kind   byte // The value 'm' starts a line, 'l' adds a straight line, 'c' adds a curve, and 'h' closes the line.
	Points [3]Point
}

// Ends returns the points of the segment. The last one is its end.
func (s *Segment) Ends() []Point {
	switch s.Kind {
	case 'c':
		return s.Points[:]
	case 'h':
		return nil
	}
	return s.Points[:1]
}

// Path is a list of lines in the coordinates of the page.
type Path struct {
	Segments []Segment
	Start    Point // The start of the current line.
	Current  Point // The current point.
	Open     bool  // There is a current point.
}

// Move starts a new line.
func (p *Path) Move(to Point) {
	if n := len(p.Segments); n > 0 && p.Segments[n-1].Kind == 'm' {
		p.Segments = p.Segments[:n-1]
	}
	p.Segments = append(p.Segments, Segment{'m', [3]Point{to}})
	p.Start, p.Current, p.Open = to, to, true
}

// resume starts a new line at the start of the line before it, if a program closed that line.
func (p *Path) resume() {
	if n := len(p.Segments); n > 0 && p.Segments[n-1].Kind == 'h' {
		p.Move(p.Current)
	}
}

// Line adds a straight Line.
func (p *Path) Line(to Point) {
	p.resume()
	p.Segments = append(p.Segments, Segment{'l', [3]Point{to}})
	p.Current = to
}

// Curve adds a Bézier Curve.
//
// Parameters:
//   - a, b: the control points.
//   - to: the end.
func (p *Path) Curve(a, b, to Point) {
	p.resume()
	p.Segments = append(p.Segments, Segment{'c', [3]Point{a, b, to}})
	p.Current = to
}

// CloseLine connects the end of the current line with its start.
func (p *Path) CloseLine() {
	if n := len(p.Segments); n > 0 && p.Segments[n-1].Kind != 'h' {
		p.Segments = append(p.Segments, Segment{Kind: 'h'})
		p.Current = p.Start
	}
}

// Polygon adds a closed line through some points.
func (p *Path) Polygon(points ...Point) {
	for i, q := range points {
		if i == 0 {
			p.Move(q)
		} else {
			p.Line(q)
		}
	}
	p.CloseLine()
}

// Rectangle adds a Rectangle.
//
// Parameters:
//   - m: changes the coordinates of the Rectangle to those of the page.
//   - x, y, width, height: the Rectangle.
func (p *Path) Rectangle(m Matrix, x, y, width, height float64) {
	p.Polygon(m.Apply(Point{x, y}), m.Apply(Point{x + width, y}), m.Apply(Point{x + width, y + height}), m.Apply(Point{x, y + height}))
}

// Dots adds an area that has a rectangle for each dot of a black and white picture. Adjacent dots become one rectangle.
//
// Parameters:
//   - m: changes the coordinates of the picture to those of the page. A dot has the size 1.
//   - width, height: the size of the picture.
//   - dark: tells if a dot is a part of the area.
func (p *Path) Dots(m Matrix, width, height int, dark func(x, y int) bool) {
	type run struct{ start, end, top int } // Adjacent dots, which can continue in the next rows.
	var open, row []run
	for y := range height + 1 {
		row = row[:0]
		for x := range width {
			if y == height || !dark(x, y) {
				continue
			}
			if last := len(row) - 1; last >= 0 && row[last].end == x {
				row[last].end++
			} else {
				row = append(row, run{x, x + 1, y})
			}
		}
		k := 0
		for _, o := range open { // The two lists have the same order.
			for k < len(row) && row[k].start < o.start {
				k++
			}
			if k < len(row) && row[k].start == o.start && row[k].end == o.end {
				row[k].top = o.top
				continue
			}
			p.Rectangle(m, float64(o.start), float64(o.top), float64(o.end-o.start), float64(y-o.top))
		}
		open, row = row, open
	}
}

// Add adds all lines of a different path.
//
// Parameters:
//   - other: the path.
//   - m: changes its coordinates.
func (p *Path) Add(other *Path, m Matrix) {
	for _, s := range other.Segments {
		q := [3]Point{m.Apply(s.Points[0]), m.Apply(s.Points[1]), m.Apply(s.Points[2])}
		switch s.Kind {
		case 'm':
			p.Move(q[0])
		case 'l':
			p.Line(q[0])
		case 'c':
			p.Curve(q[0], q[1], q[2])
		case 'h':
			p.CloseLine()
		}
	}
}

// Arc adds a part of a circle, with a line to its start if there is a current point.
//
// Parameters:
//   - m: changes the coordinates of the circle to those of the page.
//   - center, radius: the circle.
//   - from, to: the angles in degrees. If to is less than from, the direction is clockwise.
func (p *Path) Arc(m Matrix, center Point, radius, from, to float64) {
	at := func(angle float64) (position, tangent Point) {
		s, c := math.Sincos(angle)
		return Point{center.X + radius*c, center.Y + radius*s}, Point{-radius * s, radius * c}
	}
	const degree = math.Pi / 180
	from, to = from*degree, to*degree
	a, slope := at(from)
	if p.Open {
		p.Line(m.Apply(a))
	} else {
		p.Move(m.Apply(a))
	}
	n := math.Ceil(math.Abs(to-from)/(math.Pi/2) - 1e-9) // One curve can be a quarter of a circle.
	step := (to - from) / n
	reach := 4.0 / 3 * math.Tan(step/4)
	for i := range int(n) {
		b, next := at(from + float64(i+1)*step)
		p.Curve(m.Apply(Point{a.X + reach*slope.X, a.Y + reach*slope.Y}), m.Apply(Point{b.X - reach*next.X, b.Y - reach*next.Y}), m.Apply(b))
		a, slope = b, next
	}
}

// Box returns the smallest rectangle that contains the points of a path.
//
// Parameters:
//   - m: changes the coordinates of the path.
func (p *Path) Box(m Matrix) (low, high Point) {
	low, high = Point{math.Inf(1), math.Inf(1)}, Point{math.Inf(-1), math.Inf(-1)}
	for _, s := range p.Segments {
		for _, q := range s.Ends() {
			q = m.Apply(q)
			low = Point{min(low.X, q.X), min(low.Y, q.Y)}
			high = Point{max(high.X, q.X), max(high.Y, q.Y)}
		}
	}
	if low.X > high.X {
		return Point{}, Point{}
	}
	return low, high
}

// Flat returns the path with straight lines in the place of curves.
//
// Parameters:
//   - tolerance: the largest distance between a line and its curve.
func (p *Path) Flat(tolerance float64) *Path {
	f := &Path{}
	for _, s := range p.Segments {
		if s.Kind != 'c' {
			f.Add(&Path{Segments: []Segment{s}}, Identity)
			continue
		}
		a, b, c, d := f.Current, s.Points[0], s.Points[1], s.Points[2]
		bend := math.Hypot(a.X-2*b.X+c.X, a.Y-2*b.Y+c.Y) + math.Hypot(b.X-2*c.X+d.X, b.Y-2*c.Y+d.Y)
		n := int(min(max(math.Ceil(math.Sqrt(bend/tolerance)), 1), 200))
		for i := 1; i <= n; i++ {
			t := float64(i) / float64(n)
			u := 1 - t
			mix := func(a, b, c, d float64) float64 { return u*u*u*a + 3*u*u*t*b + 3*u*t*t*c + t*t*t*d }
			f.Line(Point{mix(a.X, b.X, c.X, d.X), mix(a.Y, b.Y, c.Y, d.Y)})
		}
	}
	return f
}

// Lines divides a path into its Lines.
func (p *Path) Lines() [][]Segment {
	var list [][]Segment
	for i, s := range p.Segments {
		if s.Kind == 'm' || i == 0 {
			list = append(list, nil)
		}
		n := len(list) - 1
		list[n] = append(list[n], s)
	}
	return list
}

// Reversed returns the path with the opposite direction of each line.
func (p *Path) Reversed() *Path {
	r := &Path{}
	for _, line := range p.Lines() {
		var points []Point
		var kinds []byte
		closed := false
		for _, s := range line {
			points = append(points, s.Ends()...)
			if s.Kind == 'h' {
				closed = true
			} else {
				kinds = append(kinds, s.Kind)
			}
		}
		slices.Reverse(points)
		slices.Reverse(kinds)
		if len(points) == 0 {
			continue
		}
		r.Move(points[0])
		points = points[1:]
		for _, kind := range kinds[:len(kinds)-1] {
			if kind == 'c' {
				r.Curve(points[0], points[1], points[2])
				points = points[3:]
			} else {
				r.Line(points[0])
				points = points[1:]
			}
		}
		if closed {
			r.CloseLine()
		}
	}
	return r
}

// Pen has the properties of the lines that a program paints. Its numbers have the units of the coordinates of the Pen.
type Pen struct {
	Width     float64
	Cap, Join int // The values of PostScript and PDF: 0 is a butt cap or a miter join, 1 is round, and 2 is a square cap or a bevel join.
	Miter     float64
	Dash      []float64 // The lengths of the dashes and of the spaces, or nil.
	DashStart float64
}

// Visible returns a pen for thin lines. The library draws them with the width of a pixel, and Ghostscript paints each quarter of a pixel
// that a line touches. Thus the lines of the new pen are a little wider, but not wider than a pixel.
//
// Parameters:
//   - scale: changes the units of the pen to those of the page.
//   - pixel: the size of a pixel on the page.
func (s Pen) Visible(scale, pixel float64) Pen {
	const more = 0.25
	width := s.Width * scale
	s.Width = max(width, min(width+more*pixel, pixel)) / scale
	return s
}

// stroker makes the area of a painted line. Each part of a line has its own shapes, and all shapes have the same direction. Thus the rule
// with the winding number gives the correct area.
type stroker struct {
	*Pen
	out    Path
	matrix Matrix // Changes the coordinates of the pen to those of the page.
	half   float64
}

// Outline returns the area that a pen paints along the path.
//
// Parameters:
//   - m: changes the coordinates of the pen to those of the page.
//   - s: has the properties of the pen.
func (p *Path) Outline(m Matrix, s *Pen) *Path {
	inverse, ok := m.Invert()
	if !ok {
		return &Path{}
	}
	flat := &Path{}
	flat.Add(p.Flat(0.05), inverse)
	w := stroker{Pen: s, matrix: m, half: s.Width / 2}
	for _, line := range flat.Lines() {
		var points []Point
		closed := false
		for _, part := range line {
			for _, q := range part.Ends() {
				if len(points) == 0 || points[len(points)-1] != q {
					points = append(points, q)
				}
			}
			closed = closed || part.Kind == 'h'
		}
		if closed && len(points) > 1 && points[0] != points[len(points)-1] {
			points = append(points, points[0])
		}
		if dashes := s.dashes(points); dashes != nil {
			for _, d := range dashes {
				w.line(d, false)
			}
		} else {
			w.line(points, closed)
		}
	}
	return &w.out
}

// maxDashes is the largest number of dashes in a line. With more dashes, the line is solid.
const maxDashes = 10000

// dashes divides a line with the pattern of the pen. The result is nil if the line is solid.
//
// Parameters:
//   - points: the line.
func (s *Pen) dashes(points []Point) [][]Point {
	period, length := 0.0, 0.0
	for _, v := range s.Dash {
		period += v
	}
	for i := range max(len(points)-1, 0) {
		length += math.Hypot(points[i+1].X-points[i].X, points[i+1].Y-points[i].Y)
	}
	if period <= 0 || length == 0 || length/period*float64(len(s.Dash)) > maxDashes {
		return nil
	}
	index := 0
	left := math.Mod(s.DashStart, 2*period)
	if left < 0 {
		left += 2 * period
	}
	for left >= s.Dash[index%len(s.Dash)] {
		left -= s.Dash[index%len(s.Dash)]
		index++
	}
	left = s.Dash[index%len(s.Dash)] - left // The length of the rest of the current dash or space.
	list := [][]Point{}
	current := []Point{points[0]}
	// end finishes a dash or a space at a position.
	end := func(at Point) {
		if index%2 == 0 {
			list = append(list, append(current, at))
		}
		index++
		left = s.Dash[index%len(s.Dash)]
		current = []Point{at}
	}
	for i := range len(points) - 1 {
		a, b := points[i], points[i+1]
		for distance := math.Hypot(b.X-a.X, b.Y-a.Y); ; distance = math.Hypot(b.X-a.X, b.Y-a.Y) {
			if distance <= left {
				left -= distance
				current = append(current, b)
				break
			}
			part := left / distance
			a = Point{a.X + (b.X-a.X)*part, a.Y + (b.Y-a.Y)*part}
			end(a)
		}
	}
	if index%2 == 0 && len(current) > 1 {
		list = append(list, current)
	}
	return list
}

// shape adds a polygon.
//
// Parameters:
//   - points: its corners in the coordinates of the pen. The function changes them.
func (w *stroker) shape(points ...Point) {
	area := 0.0
	for i, a := range points {
		b := points[(i+1)%len(points)]
		area += a.X*b.Y - a.Y*b.X
	}
	if area < 0 {
		slices.Reverse(points)
	}
	for i := range points {
		points[i] = w.matrix.Apply(points[i])
	}
	w.out.Polygon(points...)
}

// circle adds a circle with the size of the pen.
func (w *stroker) circle(at Point) {
	w.out.Open = false
	w.out.Arc(w.matrix, at, w.half, 0, 360)
	w.out.CloseLine()
}

// line adds the shapes for a line.
//
// Parameters:
//   - points: the ends of its straight parts.
//   - closed: the end of the line is its start.
func (w *stroker) line(points []Point, closed bool) {
	n := len(points)
	if n == 1 && w.Cap == 1 {
		w.circle(points[0])
	}
	for i := range max(n-1, 0) {
		a, b := points[i], points[i+1]
		if a == b {
			continue
		}
		along := Direction(a, b, w.half)
		if !closed && w.Cap != 0 && i == 0 {
			a = w.end(a, Point{-along.X, -along.Y})
		}
		if !closed && w.Cap != 0 && i == n-2 {
			b = w.end(b, along)
		}
		across := Point{-along.Y, along.X}
		w.shape(Point{a.X + across.X, a.Y + across.Y}, Point{b.X + across.X, b.Y + across.Y},
			Point{b.X - across.X, b.Y - across.Y}, Point{a.X - across.X, a.Y - across.Y})
		if i+2 < n {
			w.corner(points[i+1], along, points[i+2])
		} else if closed {
			w.corner(points[i+1], along, points[1])
		}
	}
}

// end adds the end of a line, and returns the position of its last corner.
//
// Parameters:
//   - at: the position.
//   - outward: the direction, with half of the width as its length.
func (w *stroker) end(at, outward Point) Point {
	if w.Cap == 1 {
		w.circle(at)
		return at
	}
	return Point{at.X + outward.X, at.Y + outward.Y}
}

// corner adds the shape between two parts of a line.
//
// Parameters:
//   - at: the position.
//   - along: the direction of the first part, with half of the width as its length.
//   - next: the end of the second part.
func (w *stroker) corner(at, along, next Point) {
	if w.Join == 1 {
		w.circle(at)
		return
	}
	if at == next {
		return
	}
	after := Direction(at, next, w.half)
	side := 1.0
	if along.X*after.Y-along.Y*after.X > 0 {
		side = -1
	}
	u, v := Point{-side * along.Y, side * along.X}, Point{-side * after.Y, side * after.X}
	list := []Point{at, {at.X + u.X, at.Y + u.Y}}
	sum := Point{u.X + v.X, u.Y + v.Y}
	// The length of the sum gives the angle: the miter is 2*half/|sum| times the width of the line.
	if size := math.Hypot(sum.X, sum.Y); w.Join == 0 && size > 0 && 2*w.half/size <= w.Miter {
		k := 2 * w.half * w.half / (size * size)
		list = append(list, Point{at.X + sum.X*k, at.Y + sum.Y*k})
	}
	w.shape(append(list, Point{at.X + v.X, at.Y + v.Y})...)
}

// Direction returns the direction from a to b.
//
// Parameters:
//   - a, b: two different points.
//   - length: the length of the result.
func Direction(a, b Point, length float64) Point {
	k := length / math.Hypot(b.X-a.X, b.Y-a.Y)
	return Point{(b.X - a.X) * k, (b.Y - a.Y) * k}
}

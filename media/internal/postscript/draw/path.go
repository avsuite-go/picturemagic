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

package draw

import (
	"math"
	"slices"
)

// segment is a part of a path. The kinds have the letters of the operators in a PDF file.
type segment struct {
	kind   byte // The value 'm' starts a line, 'l' adds a straight line, 'c' adds a curve, and 'h' closes the line.
	points [3]point
}

// ends returns the points of the segment. The last one is its end.
func (s *segment) ends() []point {
	switch s.kind {
	case 'c':
		return s.points[:]
	case 'h':
		return nil
	}
	return s.points[:1]
}

// path is a list of lines in the coordinates of the page.
type path struct {
	segments []segment
	start    point // The start of the current line.
	current  point // The current point.
	open     bool  // There is a current point.
}

// move starts a new line.
func (p *path) move(to point) {
	if n := len(p.segments); n > 0 && p.segments[n-1].kind == 'm' {
		p.segments = p.segments[:n-1]
	}
	p.segments = append(p.segments, segment{'m', [3]point{to}})
	p.start, p.current, p.open = to, to, true
}

// resume starts a new line at the start of the line before it, if a program closed that line.
func (p *path) resume() {
	if n := len(p.segments); n > 0 && p.segments[n-1].kind == 'h' {
		p.move(p.current)
	}
}

// line adds a straight line.
func (p *path) line(to point) {
	p.resume()
	p.segments = append(p.segments, segment{'l', [3]point{to}})
	p.current = to
}

// curve adds a Bézier curve.
//
// Parameters:
//   - a, b: the control points.
//   - to: the end.
func (p *path) curve(a, b, to point) {
	p.resume()
	p.segments = append(p.segments, segment{'c', [3]point{a, b, to}})
	p.current = to
}

// closeLine connects the end of the current line with its start.
func (p *path) closeLine() {
	if n := len(p.segments); n > 0 && p.segments[n-1].kind != 'h' {
		p.segments = append(p.segments, segment{kind: 'h'})
		p.current = p.start
	}
}

// polygon adds a closed line through some points.
func (p *path) polygon(points ...point) {
	for i, q := range points {
		if i == 0 {
			p.move(q)
		} else {
			p.line(q)
		}
	}
	p.closeLine()
}

// rectangle adds a rectangle.
//
// Parameters:
//   - m: changes the coordinates of the rectangle to those of the page.
//   - x, y, width, height: the rectangle.
func (p *path) rectangle(m matrix, x, y, width, height float64) {
	p.polygon(m.apply(point{x, y}), m.apply(point{x + width, y}), m.apply(point{x + width, y + height}), m.apply(point{x, y + height}))
}

// add adds all lines of a different path.
//
// Parameters:
//   - other: the path.
//   - m: changes its coordinates.
func (p *path) add(other *path, m matrix) {
	for _, s := range other.segments {
		q := [3]point{m.apply(s.points[0]), m.apply(s.points[1]), m.apply(s.points[2])}
		switch s.kind {
		case 'm':
			p.move(q[0])
		case 'l':
			p.line(q[0])
		case 'c':
			p.curve(q[0], q[1], q[2])
		case 'h':
			p.closeLine()
		}
	}
}

// arc adds a part of a circle, with a line to its start if there is a current point.
//
// Parameters:
//   - m: changes the coordinates of the circle to those of the page.
//   - center, radius: the circle.
//   - from, to: the angles in degrees. If to is less than from, the direction is clockwise.
func (p *path) arc(m matrix, center point, radius, from, to float64) {
	at := func(angle float64) (position, tangent point) {
		s, c := math.Sincos(angle)
		return point{center.x + radius*c, center.y + radius*s}, point{-radius * s, radius * c}
	}
	const degree = math.Pi / 180
	from, to = from*degree, to*degree
	a, slope := at(from)
	if p.open {
		p.line(m.apply(a))
	} else {
		p.move(m.apply(a))
	}
	n := math.Ceil(math.Abs(to-from)/(math.Pi/2) - 1e-9) // One curve can be a quarter of a circle.
	step := (to - from) / n
	reach := 4.0 / 3 * math.Tan(step/4)
	for i := range int(n) {
		b, next := at(from + float64(i+1)*step)
		p.curve(m.apply(point{a.x + reach*slope.x, a.y + reach*slope.y}), m.apply(point{b.x - reach*next.x, b.y - reach*next.y}), m.apply(b))
		a, slope = b, next
	}
}

// box returns the smallest rectangle that contains the points of a path.
//
// Parameters:
//   - m: changes the coordinates of the path.
func (p *path) box(m matrix) (low, high point) {
	low, high = point{math.Inf(1), math.Inf(1)}, point{math.Inf(-1), math.Inf(-1)}
	for _, s := range p.segments {
		for _, q := range s.ends() {
			q = m.apply(q)
			low = point{min(low.x, q.x), min(low.y, q.y)}
			high = point{max(high.x, q.x), max(high.y, q.y)}
		}
	}
	if low.x > high.x {
		return point{}, point{}
	}
	return low, high
}

// flat returns the path with straight lines in the place of curves.
//
// Parameters:
//   - tolerance: the largest distance between a line and its curve.
func (p *path) flat(tolerance float64) *path {
	f := &path{}
	for _, s := range p.segments {
		if s.kind != 'c' {
			f.add(&path{segments: []segment{s}}, identity)
			continue
		}
		a, b, c, d := f.current, s.points[0], s.points[1], s.points[2]
		bend := math.Hypot(a.x-2*b.x+c.x, a.y-2*b.y+c.y) + math.Hypot(b.x-2*c.x+d.x, b.y-2*c.y+d.y)
		n := int(min(max(math.Ceil(math.Sqrt(bend/tolerance)), 1), 200))
		for i := 1; i <= n; i++ {
			t := float64(i) / float64(n)
			u := 1 - t
			mix := func(a, b, c, d float64) float64 { return u*u*u*a + 3*u*u*t*b + 3*u*t*t*c + t*t*t*d }
			f.line(point{mix(a.x, b.x, c.x, d.x), mix(a.y, b.y, c.y, d.y)})
		}
	}
	return f
}

// lines divides a path into its lines.
func (p *path) lines() [][]segment {
	var list [][]segment
	for i, s := range p.segments {
		if s.kind == 'm' || i == 0 {
			list = append(list, nil)
		}
		n := len(list) - 1
		list[n] = append(list[n], s)
	}
	return list
}

// reversed returns the path with the opposite direction of each line.
func (p *path) reversed() *path {
	r := &path{}
	for _, line := range p.lines() {
		var points []point
		var kinds []byte
		closed := false
		for _, s := range line {
			points = append(points, s.ends()...)
			if s.kind == 'h' {
				closed = true
			} else {
				kinds = append(kinds, s.kind)
			}
		}
		slices.Reverse(points)
		slices.Reverse(kinds)
		if len(points) == 0 {
			continue
		}
		r.move(points[0])
		points = points[1:]
		for _, kind := range kinds[:len(kinds)-1] {
			if kind == 'c' {
				r.curve(points[0], points[1], points[2])
				points = points[3:]
			} else {
				r.line(points[0])
				points = points[1:]
			}
		}
		if closed {
			r.closeLine()
		}
	}
	return r
}

// pen makes the area that the operator "stroke" paints. Each part of a line has its own shapes, and all shapes have the same direction.
// Thus the rule with the winding number gives the correct area.
type pen struct {
	*state
	out    path
	matrix matrix // Changes the coordinates of the pen to those of the page.
	half   float64
}

// outline returns the area that the operator "stroke" paints.
//
// Parameters:
//   - m: changes the coordinates of the pen to those of the page.
//   - s: has the properties of the pen.
func (p *path) outline(m matrix, s *state) *path {
	inverse, ok := m.invert()
	if !ok {
		return &path{}
	}
	flat := &path{}
	flat.add(p.flat(0.05), inverse)
	w := pen{state: s, matrix: m, half: s.width / 2}
	for _, line := range flat.lines() {
		var points []point
		closed := false
		for _, part := range line {
			for _, q := range part.ends() {
				if len(points) == 0 || points[len(points)-1] != q {
					points = append(points, q)
				}
			}
			closed = closed || part.kind == 'h'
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
func (s *state) dashes(points []point) [][]point {
	period, length := 0.0, 0.0
	for _, v := range s.dash {
		period += v
	}
	for i := range max(len(points)-1, 0) {
		length += math.Hypot(points[i+1].x-points[i].x, points[i+1].y-points[i].y)
	}
	if period <= 0 || length == 0 || length/period*float64(len(s.dash)) > maxDashes {
		return nil
	}
	index := 0
	left := math.Mod(s.dashStart, 2*period)
	if left < 0 {
		left += 2 * period
	}
	for left >= s.dash[index%len(s.dash)] {
		left -= s.dash[index%len(s.dash)]
		index++
	}
	left = s.dash[index%len(s.dash)] - left // The length of the rest of the current dash or space.
	list := [][]point{}
	current := []point{points[0]}
	// end finishes a dash or a space at a position.
	end := func(at point) {
		if index%2 == 0 {
			list = append(list, append(current, at))
		}
		index++
		left = s.dash[index%len(s.dash)]
		current = []point{at}
	}
	for i := range len(points) - 1 {
		a, b := points[i], points[i+1]
		for distance := math.Hypot(b.x-a.x, b.y-a.y); ; distance = math.Hypot(b.x-a.x, b.y-a.y) {
			if distance <= left {
				left -= distance
				current = append(current, b)
				break
			}
			part := left / distance
			a = point{a.x + (b.x-a.x)*part, a.y + (b.y-a.y)*part}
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
func (w *pen) shape(points ...point) {
	area := 0.0
	for i, a := range points {
		b := points[(i+1)%len(points)]
		area += a.x*b.y - a.y*b.x
	}
	if area < 0 {
		slices.Reverse(points)
	}
	for i := range points {
		points[i] = w.matrix.apply(points[i])
	}
	w.out.polygon(points...)
}

// circle adds a circle with the size of the pen.
func (w *pen) circle(at point) {
	w.out.open = false
	w.out.arc(w.matrix, at, w.half, 0, 360)
	w.out.closeLine()
}

// line adds the shapes for a line.
//
// Parameters:
//   - points: the ends of its straight parts.
//   - closed: the end of the line is its start.
func (w *pen) line(points []point, closed bool) {
	n := len(points)
	if n == 1 && w.cap == 1 {
		w.circle(points[0])
	}
	for i := range max(n-1, 0) {
		a, b := points[i], points[i+1]
		if a == b {
			continue
		}
		along := direction(a, b, w.half)
		if !closed && w.cap != 0 && i == 0 {
			a = w.end(a, point{-along.x, -along.y})
		}
		if !closed && w.cap != 0 && i == n-2 {
			b = w.end(b, along)
		}
		across := point{-along.y, along.x}
		w.shape(point{a.x + across.x, a.y + across.y}, point{b.x + across.x, b.y + across.y},
			point{b.x - across.x, b.y - across.y}, point{a.x - across.x, a.y - across.y})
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
func (w *pen) end(at, outward point) point {
	if w.cap == 1 {
		w.circle(at)
		return at
	}
	return point{at.x + outward.x, at.y + outward.y}
}

// corner adds the shape between two parts of a line.
//
// Parameters:
//   - at: the position.
//   - along: the direction of the first part, with half of the width as its length.
//   - next: the end of the second part.
func (w *pen) corner(at, along, next point) {
	if w.join == 1 {
		w.circle(at)
		return
	}
	if at == next {
		return
	}
	after := direction(at, next, w.half)
	side := 1.0
	if along.x*after.y-along.y*after.x > 0 {
		side = -1
	}
	u, v := point{-side * along.y, side * along.x}, point{-side * after.y, side * after.x}
	list := []point{at, {at.x + u.x, at.y + u.y}}
	sum := point{u.x + v.x, u.y + v.y}
	// The length of the sum gives the angle: the miter is 2*half/|sum| times the width of the line.
	if size := math.Hypot(sum.x, sum.y); w.join == 0 && size > 0 && 2*w.half/size <= w.miter {
		k := 2 * w.half * w.half / (size * size)
		list = append(list, point{at.x + sum.x*k, at.y + sum.y*k})
	}
	w.shape(append(list, point{at.x + v.x, at.y + v.y})...)
}

// direction returns the direction from a to b.
//
// Parameters:
//   - a, b: two different points.
//   - length: the length of the result.
func direction(a, b point, length float64) point {
	k := length / math.Hypot(b.x-a.x, b.y-a.y)
	return point{(b.x - a.x) * k, (b.y - a.y) * k}
}

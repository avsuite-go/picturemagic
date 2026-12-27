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

// Changed: ported to Go from ConvertPrimitiveToPath, ConvertPathToPolygon and GetFillAlpha in MagickCore/draw.c in ImageMagick 7.1.2-39.

package draw

import (
	"cmp"
	"math"
	"slices"
)

// edge is a part of an outline that only goes down. If the outline goes up, the points are in the opposite order.
type edge struct {
	points      []Point
	left, right float64 // The smallest and the largest x.
	winding     int32   // The value 1 for an outline that goes down, or -1.
	ghost       bool    // The line that closes an open shape. It has no stroke.
}

// top and bottom return the smallest and the largest y.
func (e *edge) top() float64    { return e.points[0].Y }
func (e *edge) bottom() float64 { return e.points[len(e.points)-1].Y }

// edges divides the outline of a shape into edges. The edges are in the order of their tops.
func (s *shape) edges() []edge {
	var b edgeBuilder
	points := s.points
	for _, p := range s.parts {
		line := points[:p.points]
		points = points[p.points:]
		if len(line) == 0 {
			continue
		}
		b.move(line[0], false)
		last := line[0]
		for i, point := range line[1:] {
			if i+2 == len(line) || !point.near(last) { // Ignore points that are equal to the point before them.
				b.line(point)
				last = point
			}
		}
		if !p.closed {
			b.move(line[len(line)-1], true)
			b.line(line[0])
		}
	}
	b.finish()
	slices.SortStableFunc(b.edges, func(p, q edge) int { return cmp.Compare(p.top(), q.top()) })
	return b.edges
}

// edgeBuilder makes edges from lines.
type edgeBuilder struct {
	edges     []edge
	points    []Point // The points of the edge that is not complete.
	direction int32
	ghost     bool
}

// move starts a new outline.
//
// Parameters:
//   - p: the first point.
//   - ghost: refer to [edge].
func (b *edgeBuilder) move(p Point, ghost bool) {
	b.finish()
	b.points, b.direction, b.ghost = append(b.points[:0], p), 0, ghost
}

// line adds a line from the last point to a new one.
func (b *edgeBuilder) line(p Point) {
	last := b.points[len(b.points)-1]
	direction := int32(-1)
	if p.Y > last.Y || math.Abs(p.Y-last.Y) < epsilon && p.X > last.X {
		direction = 1
	}
	if b.direction != 0 && b.direction != direction {
		b.move(last, false)
	}
	b.direction = direction
	b.points = append(b.points, p)
}

// finish completes the current edge.
func (b *edgeBuilder) finish() {
	if len(b.points) < 2 {
		return
	}
	e := edge{points: slices.Clone(b.points), winding: b.direction, ghost: b.ghost}
	if b.direction < 0 {
		slices.Reverse(e.points)
	}
	e.left, e.right = math.Inf(1), math.Inf(-1)
	for _, p := range e.points {
		e.left, e.right = min(e.left, p.X), max(e.right, p.X)
	}
	b.edges = append(b.edges, e)
	b.points = b.points[:0]
}

// scanner calculates which part of each pixel is in a shape. It must go from the top to the bottom. Each goroutine must have its own
// scanner.
type scanner struct {
	edges       []edge
	half        float64 // One half of the width of the line around the shape.
	rule        Rule
	fill, line  bool // The results that are necessary.
	left, right int  // The first and the last column.

	next   int // The first edge that is below the row.
	active []activeEdge

	inside, stroke []float64 // The results for a row, from 0 to 1.
	winding        []int32   // The changes of the winding number.
}

// activeEdge is an edge that a row can touch.
type activeEdge struct {
	*edge
	first int // The first line of the edge that a row can touch is before this point.
}

// before returns the last position before the line of an edge. The order of the operations is important, because the result can be exactly
// the position of a pixel.
func (s *scanner) before(v float64) float64 { return v - s.half - 0.5 }

// after returns the last position of the line of an edge.
func (s *scanner) after(v float64) float64 { return v + s.half + 0.5 }

// row calculates the results for a row in s.inside and s.stroke.
//
// A pixel at the edge has a value between 0 and 1. The value depends on the distance to the edge. The C program examines all edges for
// each pixel. This function examines only the pixels that are near an edge, and it gives the same results.
//
// Parameters:
//   - row: the number of the row. It must be larger than in the last call.
func (s *scanner) row(row int) {
	y := float64(row)
	for s.next < len(s.edges) && y > s.before(s.edges[s.next].top()) {
		s.active = append(s.active, activeEdge{&s.edges[s.next], 1})
		s.next++
	}
	clear(s.inside)
	clear(s.stroke)
	clear(s.winding)
	kept := s.active[:0]
	for _, e := range s.active {
		if y > s.after(e.bottom()) {
			continue
		}
		for y > s.after(e.points[e.first].Y) && e.first < len(e.points)-1 {
			e.first++
		}
		kept = append(kept, e)
		for i := e.first; i < len(e.points) && y > s.before(e.points[i-1].Y); i++ {
			if y <= s.after(e.points[i].Y) {
				s.near(&e, e.points[i-1], e.points[i], y)
			}
		}
		if s.fill && y > e.top() && y <= e.bottom() {
			s.cross(&e, y)
		}
	}
	s.active = kept
	if !s.fill {
		return
	}
	number := int32(0)
	for i, change := range s.winding[:len(s.inside)] {
		number += change
		if s.rule == NonZero && number != 0 || s.rule == EvenOdd && number&1 != 0 {
			s.inside[i] = 1
		}
	}
}

// near changes the results for the pixels near a line.
//
// Parameters:
//   - e: the edge with the line.
//   - p, q: the start and the end of the line.
//   - y: the row.
func (s *scanner) near(e *activeEdge, p, q Point, y float64) {
	line := s.line && !e.ghost
	if !line && !s.fill {
		return
	}
	outer, inner := s.half+0.5+0.25, s.half-0.5+0.25
	outer, inner = outer*outer, inner*inner
	limit := 1.0
	if line {
		limit = max(limit, s.half+0.75)
	}

	// Find the columns that can be near the part of the line in these rows.
	d := q.minus(p)
	left, right := min(p.X, q.X), max(p.X, q.X)
	if d.Y > epsilon {
		a := p.X + float64(d.X*max(0, min(1, (y-limit-p.Y)/d.Y)))
		b := p.X + float64(d.X*max(0, min(1, (y+limit-p.Y)/d.Y)))
		left, right = max(left, min(a, b)), min(right, max(a, b))
	}
	first := max(s.left, floor(left-limit)-1, floor(s.before(e.left))+1)
	last := min(s.right, ceil(right+limit)+1, floor(s.after(e.right)))

	length := float64(d.X*d.X) + float64(d.Y*d.Y)
	inverse := 1 / length
	if length < epsilon {
		inverse = 1 / epsilon
	}
	for column := first; column <= last; column++ {
		x := float64(column)
		// distance is the square of the distance between the pixel and the line.
		var distance float64
		dx, dy := x-p.X, y-p.Y
		if along := float64(d.X*dx) + float64(d.Y*dy); along <= 0 {
			distance = float64(dx*dx) + float64(dy*dy)
		} else if along >= length {
			dx, dy = x-q.X, y-q.Y
			distance = float64(dx*dx) + float64(dy*dy)
		} else {
			across := float64(d.X*dy) - float64(d.Y*dx)
			distance = inverse * across * across
		}
		i := column - s.left
		if line && distance <= outer && s.stroke[i] < 1 {
			if distance <= inner {
				s.stroke[i] = 1
			} else {
				a := root(distance) - s.half - 0.5 - 0.25
				s.stroke[i] = max(s.stroke[i], a*a)
			}
		}
		if s.fill && distance <= 1 && s.inside[i] < 1 {
			if distance <= 0 {
				s.inside[i] = 1
			} else {
				a := root(distance) - 1
				s.inside[i] = max(s.inside[i], a*a)
			}
		}
	}
}

// root returns the square root of a distance. A distance that is almost 1 becomes 1.
func root(distance float64) float64 {
	if math.Abs(distance-1) < epsilon {
		return 1
	}
	return math.Sqrt(distance)
}

// cross changes the winding number of the pixels at the right of an edge.
//
// Parameters:
//   - e: the edge.
//   - y: the row.
func (s *scanner) cross(e *activeEdge, y float64) {
	i := e.first
	for i < len(e.points)-1 && y > e.points[i].Y {
		i++
	}
	p, q := e.points[i-1], e.points[i]
	across, height := float64((q.X-p.X)*(y-p.Y)), q.Y-p.Y
	isRight := func(column int) bool { return across <= float64(height*(float64(column)-p.X)) }

	// All columns from low are at the right of the smallest x. All columns from high are at the right of the largest x.
	low := max(s.left, floor(e.left)+1)
	high := max(s.left, floor(e.right)+1)
	column := low
	if height > epsilon {
		column = max(low, min(high, floor(p.X+across/height)-1))
		for column > low && isRight(column-1) {
			column--
		}
	}
	for column < high && column <= s.right && !isRight(column) {
		column++
	}
	if column <= s.right {
		s.winding[column-s.left] += e.winding
	}
}

// floor and ceil return the nearest integers. The results are always in the range of possible columns and rows.
func floor(v float64) int { return int(max(-1<<40, min(1<<40, math.Floor(v)))) }
func ceil(v float64) int  { return int(max(-1<<40, min(1<<40, math.Ceil(v)))) }

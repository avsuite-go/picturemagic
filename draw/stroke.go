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

// Changed: ported to Go from TraceStrokePolygon, TraceSquareLinecap, DrawStrokePolygon, DrawRoundLinecap and DrawDashPolygon in
// MagickCore/draw.c in ImageMagick 7.1.2-39.

package draw

import (
	"math"

	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/raster"
)

// These are the limits for dashes.
const (
	minDash   = 0.01    // The shortest dash in pixels.
	maxDashes = 1 << 22 // The largest number of dashes in one line.
	maxLine   = 1 << 24 // The largest length of a line with dashes in pixels.
)

// pen has the form of a line.
type pen struct {
	width      float64 // The width in pixels.
	cap        Cap
	join       Join
	miterLimit int
}

// side is one side of a straight part of a line.
type side struct{ start, end Point }

// segment is a straight part of a line. Its two sides are at the distance of one half of the width.
type segment struct {
	direction Point
	slope     float64
	sides     [2]side
}

// newSegment makes a [segment].
//
// Parameters:
//   - from, to: the start and the end in the middle of the line.
//   - half: one half of the width.
func newSegment(from, to Point, half float64) segment {
	d := to.minus(from)
	s := segment{direction: d}
	inverse := 0.0
	// steep returns the slope for a direction that is almost parallel to an axis.
	steep := func(zero, other float64) float64 {
		if (zero >= 0) == (other < 0) {
			return -1 / epsilon
		}
		return 1 / epsilon
	}
	switch {
	case math.Abs(d.X) < epsilon:
		s.slope = steep(d.X, d.Y)
	case math.Abs(d.Y) < epsilon:
		inverse = steep(d.Y, d.X)
	default:
		s.slope = d.Y / d.X
		inverse = -1 * number.Reciprocal(s.slope)
	}
	x := math.Sqrt(half * half / (float64(inverse*inverse) + 1))
	offset := Point{x, x * inverse}
	if float64(d.Y*offset.X)-float64(d.X*offset.Y) > 0 {
		offset = Point{-offset.X, -offset.Y}
	}
	s.sides = [2]side{{from.plus(offset), to.plus(offset)}, {from.minus(offset), to.minus(offset)}}
	return s
}

// corner returns the point where the sides of two segments cross.
//
// Parameters:
//   - s, next: the segments.
//   - i: the number of the side.
func (s *segment) corner(next *segment, i int) Point {
	a, b := s.sides[i], next.sides[i]
	if math.Abs(s.slope-next.slope) < epsilon {
		return a.end
	}
	x := (float64(s.slope*a.start.X) - a.start.Y - float64(next.slope*b.end.X) + b.end.Y) / (s.slope - next.slope)
	return Point{x, float64(s.slope*(x-a.start.X)) + a.start.Y}
}

// outline returns the shape of a line with a width.
//
// Parameters:
//   - line: the points in the middle of the line. They do not change.
//   - closed: the line has no ends.
func (p pen) outline(line []Point, closed bool) (*shape, error) {
	points := append(make([]Point, 0, len(line)+1), line...)
	if p.join == RoundJoin || p.join == MiterJoin && line[len(line)-1].near(line[0]) {
		points = append(points, line[min(1, len(line)-1)])
	}
	n := 1
	for n < len(points) && points[n].near(points[0]) {
		n++
	}
	if n == len(points) {
		if p.cap != RoundCap || closed {
			return &shape{}, nil
		}
		n--
	}
	half := p.width / 2
	if p.cap == SquareCap && !closed {
		extend(points, half)
	}
	limit := float64(p.miterLimit*p.miterLimit) * half * half
	now := newSegment(points[0], points[n], half)
	sides := [2][]Point{{now.sides[0].start}, {now.sides[1].start}}
	for i := n + 1; i < len(points); i++ {
		d := points[i].minus(points[n])
		if float64(d.X*d.X)+float64(d.Y*d.Y) < 0.25 {
			continue
		}
		next := newSegment(points[n], points[i], half)
		corners := [2]Point{now.corner(&next, 0), now.corner(&next, 1)}
		d = corners[1].minus(corners[0])
		fits := float64(d.X*d.X)+float64(d.Y*d.Y) <= limit

		// Usually, one point on each side is sufficient. If the corner is too sharp, the line needs two points there.
		var joints [2][]Point
		for j := range joints {
			if joints[j] = []Point{corners[j]}; !fits {
				joints[j] = []Point{now.sides[j].end, next.sides[j].start}
			}
		}
		outer := 0
		if float64(next.direction.X*now.direction.Y)-float64(now.direction.X*next.direction.Y) <= 0 {
			outer = 1
		}
		switch p.join {
		case BevelJoin:
			joints[outer] = []Point{now.sides[outer].end, next.sides[outer].start}
		case RoundJoin:
			joints[outer] = arcJoin(points[n], now.sides[outer].end, next.sides[outer].start, half, outer == 1)
		case NoJoin:
			joints = [2][]Point{}
		}
		for j := range sides {
			sides[j] = append(sides[j], joints[j]...)
		}
		if len(sides[0])+len(sides[1]) > maxPoints {
			return nil, ErrLimit
		}
		now, n = next, i
	}
	for j := range sides {
		sides[j] = append(sides[j], now.sides[j].end)
	}

	// The outline goes along one side and back along the other side.
	s := &shape{points: sides[0], filled: 1}
	if closed {
		s.add(s.points[0])
	}
	back := len(s.points)
	for i := len(sides[1]) - 1; i >= 0; i-- {
		s.add(sides[1][i])
	}
	if closed {
		s.add(s.points[back])
	}
	s.add(s.points[0])
	s.parts = []part{{len(s.points), closed}}
	return s, nil
}

// arcJoin returns the points of a round corner.
//
// Parameters:
//   - center: the corner in the middle of the line.
//   - from, to: the first and the last point.
//   - radius: one half of the width of the line.
//   - clockwise: the direction.
func arcJoin(center, from, to Point, radius float64, clockwise bool) []Point {
	a := math.Atan2(from.Y-center.Y, from.X-center.X)
	b := math.Atan2(to.Y-center.Y, to.X-center.X)
	if clockwise && b < a {
		b += 2 * math.Pi
	} else if !clockwise && a < b {
		a += 2 * math.Pi
	}
	count := math.Ceil(math.Abs(b-a) / (2 * math.Sqrt(number.Reciprocal(radius))))
	points := []Point{from}
	for j := 1; j < int(count); j++ {
		sin, cos := sinCos(a + float64(float64(j)*(b-a))/count)
		points = append(points, Point{center.X + float64(radius*cos), center.Y + float64(radius*sin)})
	}
	return append(points, to)
}

// extend makes a line longer at its two ends.
//
// Parameters:
//   - points: the line. The function changes the first and the last point.
//   - length: the additional length of each end.
func extend(points []Point, length float64) {
	move := func(end *Point, near []Point, step int) {
		for i := range near {
			p := near[i]
			if step < 0 {
				p = near[len(near)-1-i]
			}
			if end.near(p) {
				continue
			}
			d := end.minus(p)
			distance := math.Hypot(d.X, d.Y)
			if distance > epsilon {
				*end = Point{p.X + float64(d.X*(distance+length))/distance, p.Y + float64(d.Y*(distance+length))/distance}
			}
			return
		}
	}
	n := len(points)
	move(&points[0], points[1:], 1)
	move(&points[n-1], points[:n-1], -1)
}

// strokeLines puts all lines of a shape on the canvas.
//
// Parameters:
//   - s: the shape.
//   - b: the colors of the shape. The width in the pen replaces the width there.
//   - p: the form of the lines.
func (c *canvas) strokeLines(s *shape, b brush, p pen) error {
	line := b
	line.fill, line.width, line.rule = b.stroke, 0, NonZero
	line.fill.alpha, line.stroke.color[raster.Alpha] = b.fill.alpha, 0
	first := 0
	for _, part := range s.parts {
		points, filled := s.points[first:first+part.points], s.filled-first
		first += part.points
		if len(points) < 2 {
			continue
		}
		outline, err := p.outline(points, part.closed)
		if err != nil {
			return err
		}
		outline.filled = max(0, min(1, filled))
		c.paint(outline, &line)
		if p.cap == RoundCap && !part.closed {
			round := b
			round.width = p.width
			ends := []int{0, len(points) - 1}
			if s.flat {
				ends = ends[:1]
			}
			for _, i := range ends {
				at := points[i]
				dot := single(false, at, Point{at.X + 2*epsilon, at.Y}, Point{at.X + 2*epsilon, at.Y + 2*epsilon}, Point{at.X, at.Y + 2*epsilon})
				if i < filled {
					dot.filled = 1
				}
				c.paint(dot, &round)
			}
		}
	}
	return nil
}

// strokeDashes puts the lines of a shape on the canvas as a sequence of dashes and gaps.
//
// Parameters:
//   - s: the shape. The dashes also go across the space between its parts.
//   - b, p: refer to [canvas.strokeLines].
//   - lengths: the lengths of the dashes and gaps. The number of them is even.
//   - offset: the position in the dashes where the line starts.
//   - scale: the factor for the lengths.
func (c *canvas) strokeDashes(s *shape, b brush, p pen, lengths []float64, offset, scale float64) error {
	for _, v := range lengths {
		if v *= scale; !(v >= minDash) { // The dashes are too small to see them.
			return c.strokeLines(s, b, p)
		}
	}
	p.miterLimit = 0
	d := &dasher{shape: s, lengths: lengths, scale: scale}
	d.add(s.points[0], 0)
	d.skip(scale * offset)
	draw := func() error {
		return c.strokeLines(&shape{points: d.dash, parts: []part{{points: len(d.dash)}}, filled: d.filled}, b, p)
	}
	points := s.points
	longest, total, i := 0.0, 0.0, 1
	for ; i < len(points) && d.left >= 0; i++ {
		start, direction := points[i-1], points[i].minus(points[i-1])
		if longest = math.Hypot(direction.X, direction.Y); longest > maxLine {
			continue
		}
		if math.Abs(d.left) < epsilon {
			d.next()
		}
		total = 0
		for count := 0; d.left >= 0 && longest >= total+d.left && count < maxDashes; count++ {
			total += d.left
			inverse := number.Reciprocal(longest)
			at := Point{start.X + float64(direction.X*total*inverse), start.Y + float64(direction.Y*total*inverse)}
			if d.isGap() {
				d.clear()
				d.add(at, 0)
			} else {
				if len(d.dash) >= len(points) {
					break
				}
				d.add(at, i-1)
				if err := draw(); err != nil {
					return err
				}
			}
			d.next()
		}
		if d.left -= longest - total; !d.isGap() {
			d.add(points[i], i)
		}
	}
	if total < longest && !d.isGap() && len(d.dash) > 1 {
		d.add(points[i-1].plus(Point{epsilon, epsilon}), i-1)
		return draw()
	}
	return nil
}

// dasher collects the points of a dash.
type dasher struct {
	shape   *shape
	lengths []float64 // The lengths of dashes and gaps, one after the other.
	scale   float64

	index  int     // The current dash or gap.
	left   float64 // The length of the part of it that is not complete.
	dash   []Point
	filled int // Refer to [shape].
}

// isGap tells if the current length is a gap.
func (d *dasher) isGap() bool { return d.index&1 != 0 }

// length returns a length in pixels. The result is 0 after the last one.
func (d *dasher) length(index int, change float64) float64 {
	if index == len(d.lengths) {
		return 0
	}
	return d.scale * (d.lengths[index] + change)
}

// next goes to the next dash or gap. After the last one, it goes to the first one.
func (d *dasher) next() {
	if d.index < len(d.lengths) {
		d.index++
	}
	if d.index == len(d.lengths) {
		d.index = 0
	}
	d.left = d.length(d.index, 0)
}

// skip goes to the start position in the dashes.
//
// Parameters:
//   - offset: the position in pixels.
func (d *dasher) skip(offset float64) {
	for d.left = d.length(0, 0); offset > 0 && d.index < len(d.lengths); {
		change := 0.5
		if d.index == 0 {
			change = -0.5
		}
		if d.left = d.length(d.index, change); offset < d.left {
			d.left -= offset
			return
		}
		equal := offset == d.left
		offset -= d.left
		d.index++
		d.clear()
		if equal {
			return
		}
		d.left = d.length(d.index, 0)
	}
}

// add puts a point at the end of the dash.
//
// Parameters:
//   - p: the point.
//   - source: the number of the point of the shape that is the origin of this point.
func (d *dasher) add(p Point, source int) {
	d.dash = append(d.dash, p)
	if source < d.shape.filled && d.filled == len(d.dash)-1 {
		d.filled++
	}
}

// clear removes all points of the dash.
func (d *dasher) clear() { d.dash, d.filled = d.dash[:0], 0 }

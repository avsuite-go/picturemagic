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

// Changed: ported to Go from the functions Trace... in MagickCore/draw.c in ImageMagick 7.1.2-39.

package draw

import (
	"math"
	"strings"

	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/internal/token"
)

// These are the limits for the calculation of points.
const (
	bezierSteps = 200     // The largest number of lines between two points of a curve.
	maxPoints   = 1 << 23 // The largest number of points in a shape.
	maxArc      = 1 << 40 // The largest angle in degrees.
)

// radians changes an angle from degrees.
func radians(degrees float64) float64 { return math.Pi * degrees / 180 }

// sinCos returns the sine and the cosine of an angle. As in the C program, it first removes the full circles.
func sinCos(angle float64) (sin, cos float64) { return math.Sincos(math.Mod(angle, radians(360))) }

// exactSinCos is the same as sinCos, but it is slower and has no error. Use it where a small error becomes large.
func exactSinCos(angle float64) (sin, cos float64) {
	return number.SinCos(math.Mod(angle, radians(360)))
}

// part is one line of a shape, from its start to its end without a break.
type part struct {
	points int  // The number of the points.
	closed bool // The commands closed the line.
}

// shape is a list of lines. All points are in one slice, because dashes go across the limits of the parts.
type shape struct {
	points []Point
	parts  []part
	// filled is the number of points that have a paint method in the C program. A part that starts after these points, and a round end
	// of a line there, has no fill color. This has an effect only below a transparent line.
	filled int
	flat   bool // The last point has no round end. The C program does this for the command "polyline".
}

// single makes a shape with one part.
func single(closed bool, points ...Point) *shape {
	return &shape{points: points, parts: []part{{len(points), closed}}}
}

// add puts points at the end of the shape. They do not belong to a part yet.
func (s *shape) add(points ...Point) { s.points = append(s.points, points...) }

// room returns an error if the shape becomes too large.
//
// Parameters:
//   - n: the number of new points.
func (s *shape) room(n float64) error {
	if !(float64(len(s.points))+n < maxPoints) {
		return ErrLimit
	}
	return nil
}

// ellipse adds a part of an ellipse as a line with many corners. It adds nothing if the ellipse has no width or no height.
//
// Parameters:
//   - center: the center.
//   - radii: the two radii.
//   - from, to: the angles of the start and of the end in degrees.
func (s *shape) ellipse(center, radii Point, from, to float64) error {
	if math.Abs(radii.X) < epsilon || math.Abs(radii.Y) < epsilon {
		return nil
	}
	if !(math.Abs(from) <= maxArc && math.Abs(to) <= maxArc) {
		return ErrSyntax
	}
	step := math.Pi / (math.Pi * number.Reciprocal(number.Reciprocal(max(radii.X, radii.Y)))) / 8
	if to < from {
		to = max(from, to+float64(360*math.Ceil((from-to)/360)))
	}
	angle, end := radians(from), radians(to)
	count := math.Ceil((end-angle)/step + 1)
	if err := s.room(count + 1); err != nil {
		return err
	}
	at := func(angle float64) Point {
		sin, cos := sinCos(angle)
		return Point{float64(cos*radii.X) + center.X, float64(sin*radii.Y) + center.Y}
	}
	for i := 0; angle < end && i < int(count); i++ {
		s.add(at(angle))
		angle += step
	}
	s.add(at(end))
	return nil
}

// bezier adds a curve as a line with many corners.
//
// Parameters:
//   - control: the start, the points that pull the curve, and the end.
func (s *shape) bezier(control ...Point) error {
	n := len(control)
	longest := float64(n)
	low, high := control[0], control[0]
	for _, p := range control {
		low, high = Point{min(low.X, p.X), min(low.Y, p.Y)}, Point{max(high.X, p.X), max(high.Y, p.Y)}
	}
	longest = max(longest, high.X-low.X, high.Y-low.Y)
	if math.IsInf(longest, 0) || math.IsNaN(longest) {
		return ErrLimit
	}
	count := int(min(longest/float64(n), bezierSteps)) * n
	if err := s.room(float64(count) * float64(max(1, n/8))); err != nil { // The time increases with the square of the control points.
		return err
	}
	factors := make([]float64, n)
	for i := range factors {
		factors[i] = binomial(n-1, i)
	}
	for i := range count {
		weight := float64(i) / float64(count)
		alpha, p := math.Pow(1-weight, float64(n-1)), Point{}
		for j, c := range control {
			p.X += float64(alpha * factors[j] * c.X)
			p.Y += float64(alpha * factors[j] * c.Y)
			if 1-weight > epsilon {
				alpha *= weight / (1 - weight)
			} else {
				alpha = 0
			}
		}
		s.add(p)
	}
	s.add(control[n-1])
	return nil
}

// binomial returns the number of ways to select k of n things.
func binomial(n, k int) float64 {
	r := 1.0
	for i := k + 1; i <= n; i++ {
		r *= float64(i)
	}
	for i := 1; i <= n-k; i++ {
		r /= float64(i)
	}
	return r
}

// arc adds a part of an ellipse between two points.
//
// Parameters:
//   - start, end: the points.
//   - radii: the radii. The function makes them larger if the ellipse cannot reach the points.
//   - degrees: the angle between the x axis and the first radius.
//   - large: use the longer one of the two possible parts.
//   - sweep: go clockwise.
func (s *shape) arc(start, end, radii Point, degrees float64, large, sweep bool) error {
	if start.near(end) {
		s.add(end)
		return nil
	}
	rx, ry := math.Abs(radii.X), math.Abs(radii.Y)
	if rx < epsilon || ry < epsilon {
		s.add(start, end)
		return nil
	}
	sin, cos := exactSinCos(radians(math.Mod(degrees, 360)))
	half := Point{
		float64(cos*(end.X-start.X)/2) + float64(sin*(end.Y-start.Y)/2),
		float64(cos*(end.Y-start.Y)/2) - float64(sin*(end.X-start.X)/2),
	}
	delta := float64(half.X*half.X)/float64(rx*rx) + float64(half.Y*half.Y)/float64(ry*ry)
	if delta < epsilon {
		s.add(start, end)
		return nil
	}
	if delta > 1 {
		rx *= math.Sqrt(delta)
		ry *= math.Sqrt(delta)
	}

	// Change the ellipse to a circle with the radius 1.
	circle := func(p Point) Point {
		return Point{float64(cos*p.X/rx) + float64(sin*p.Y/rx), float64(cos*p.Y/ry) - float64(sin*p.X/ry)}
	}
	ellipse := func(p Point) Point {
		return Point{float64(cos*rx*p.X) - float64(sin*ry*p.Y), float64(sin*rx*p.X) + float64(cos*ry*p.Y)}
	}
	a, b := circle(start), circle(end)
	d := b.minus(a)
	square := float64(d.X*d.X) + float64(d.Y*d.Y)
	if square < epsilon {
		s.add(start, end)
		return nil
	}
	factor := 0.0
	if f := number.Reciprocal(square) - 0.25; f > 0 {
		if factor = math.Sqrt(f); sweep == large {
			factor = -factor
		}
	}
	center := Point{(a.X+b.X)/2 - float64(factor*d.Y), (a.Y+b.Y)/2 + float64(factor*d.X)}
	first := math.Atan2(a.Y-center.Y, a.X-center.X)
	turn := math.Atan2(b.Y-center.Y, b.X-center.X) - first
	if turn < 0 && sweep {
		turn += 2 * math.Pi
	} else if turn > 0 && !sweep {
		turn -= 2 * math.Pi
	}

	// Each quarter of the circle is a curve.
	count := math.Ceil(math.Abs(turn / (math.Pi/2 + epsilon)))
	for i := range int(count) {
		from, to := first+float64(float64(i)*turn)/count, first+float64(float64(i+1)*turn)/count
		half := 0.5 * (to - from)
		sinQuarter, _ := exactSinCos(0.5 * half)
		sinHalf, _ := exactSinCos(half)
		pull := float64(8.0/3.0*sinQuarter*sinQuarter) / sinHalf
		sin0, cos0 := exactSinCos(from)
		sin1, cos1 := exactSinCos(to)
		last := Point{center.X + cos1, center.Y + sin1}
		points := [4]Point{
			start,
			ellipse(Point{center.X + cos0 - float64(pull*sin0), center.Y + sin0 + float64(pull*cos0)}),
			ellipse(Point{last.X + float64(pull*sin1), last.Y - float64(pull*cos1)}),
			ellipse(last),
		}
		if i == int(count)-1 {
			points[3] = end
		}
		if err := s.bezier(points[:]...); err != nil {
			return err
		}
		start = points[3]
	}
	return nil
}

// rectangle returns the shape of a rectangle.
//
// Parameters:
//   - a, b: two opposite corners.
func rectangle(a, b Point) *shape {
	return single(true, a, Point{a.X, b.Y}, b, Point{b.X, a.Y}, a)
}

// roundRectangle returns the shape of a rectangle with round corners.
//
// Parameters:
//   - a, b: the corners at the top left and at the bottom right.
//   - radii: the radii of the corners.
func roundRectangle(a, b, radii Point) (*shape, error) {
	s := &shape{}
	size := Point{math.Abs(b.X - a.X), math.Abs(b.Y - a.Y)}
	if size.X < epsilon || size.Y < epsilon {
		return s, nil
	}
	radii = Point{min(radii.X, 0.5*size.X), min(radii.Y, 0.5*size.Y)}
	left, right := a.X+radii.X, a.X+size.X-radii.X
	top, bottom := a.Y+radii.Y, a.Y+size.Y-radii.Y
	for i, center := range [...]Point{{right, top}, {right, bottom}, {left, bottom}, {left, top}} {
		angle := float64((i + 3) % 4 * 90)
		if err := s.ellipse(center, radii, angle, angle+90); err != nil {
			return nil, err
		}
	}
	if len(s.points) == 0 {
		return s, nil
	}
	s.add(s.points[0])
	s.parts = []part{{len(s.points), true}}
	return s, nil
}

// pathReader reads the numbers of a path.
type pathReader struct {
	token.Reader
	err error
}

// number reads one number. It can have a comma before it.
func (r *pathReader) number() float64 {
	v, ok := r.Reader.Number()
	if !ok && r.err == nil {
		r.err = ErrSyntax
	}
	return v
}

// point reads two numbers.
//
// Parameters:
//   - origin: the position that the numbers are relative to.
func (r *pathReader) point(origin Point) Point {
	x := r.number()
	return Point{origin.X + x, origin.Y + r.number()}
}

// flag reads the digit 0 or 1. No separator is necessary after it.
func (r *pathReader) flag() bool {
	r.Comma()
	r.Space()
	if r.err == nil && (r.Rest == "" || r.Rest[0] != '0' && r.Rest[0] != '1') {
		r.err = ErrSyntax
	}
	if r.err != nil {
		return false
	}
	set := r.Rest[0] == '1'
	r.Rest = r.Rest[1:]
	return set
}

// more tells if the command has more arguments.
func (r *pathReader) more() bool {
	r.Comma()
	return r.err == nil && r.IsNumber()
}

// path returns the shape for the commands of an SVG path, such as "M 10,10 L 20,20 Z".
func path(text string) (*shape, error) {
	s := &shape{}
	r := &pathReader{Reader: token.Reader{Rest: text}}
	var (
		start, at Point // The start of the part, and the current position.
		first     int   // The number of points before the part.
		closed    int   // The number of closed parts.
		control   Point // The last point that pulled a curve.
		last      byte  // The last command.
	)
	finish := func(closed bool) {
		s.parts = append(s.parts, part{len(s.points) - first, closed})
		first = len(s.points)
	}
	for r.Space(); r.Rest != "" && r.err == nil; r.Space() {
		command := r.Rest[0]
		r.Rest = r.Rest[1:]
		relative, kind := command >= 'a', command&^0x20
		// origin returns the position that the next numbers are relative to.
		origin := func() Point {
			if relative {
				return at
			}
			return Point{}
		}
		// mirrored returns the first control point of a smooth curve.
		mirrored := func(before string) Point {
			if last == 0 || !strings.ContainsRune(before, rune(last)) {
				return at
			}
			return Point{float64(2*at.X) - control.X, float64(2*at.Y) - control.Y}
		}
		if kind == 'Z' {
			at = start
			s.add(at)
			finish(true)
			closed++
			last = kind
			continue
		}
		if kind == 'M' {
			if len(s.points)-first == 1 { // Discard a part with only one position.
				s.points = s.points[:first]
			}
			if len(s.points) != first {
				finish(false)
			}
		}
		for i := 0; ; i++ {
			switch kind {
			case 'M', 'L':
				at = r.point(origin())
				if kind == 'M' && i == 0 {
					start = at
				}
				s.add(at)
			case 'H':
				at.X = origin().X + r.number()
				s.add(at)
			case 'V':
				at.Y = origin().Y + r.number()
				s.add(at)
			case 'A':
				radii := r.point(Point{})
				angle, large, sweep := r.number(), r.flag(), r.flag()
				end := r.point(origin())
				if r.err == nil {
					r.err = s.arc(at, end, radii, angle, large, sweep)
				}
				at = end
			case 'C', 'S':
				var a Point
				if kind == 'C' {
					a = r.point(origin())
				} else {
					a = mirrored("CS")
				}
				b := r.point(origin())
				end := r.point(origin())
				if r.err == nil {
					r.err = s.bezier(at, a, b, end)
				}
				at, control = end, b
			case 'Q', 'T':
				var a Point
				if kind == 'Q' {
					a = r.point(origin())
				} else {
					a = mirrored("QT")
				}
				end := r.point(origin())
				if r.err == nil {
					r.err = s.bezier(at, a, end)
				}
				at, control = end, a
			default:
				return nil, ErrSyntax
			}
			last = kind
			if !r.more() {
				break
			}
		}
	}
	if r.err != nil {
		return nil, r.err
	}
	if len(s.points) > first {
		finish(false)
	}
	if closed > 1 {
		s.filled = len(s.points)
	}
	return s, s.room(0)
}

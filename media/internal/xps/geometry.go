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

package xps

import (
	"math"
	"strconv"

	"github.com/avsuite-go/picturemagic/media/internal/shape"
)

// geometry is a path with the properties of its parts.
type geometry struct {
	fill    shape.Path
	stroke  shape.Path // It is different if some lines are not visible.
	nonZero bool       // The rule for the inner part of the area. The usual rule is even-odd.
}

// scanner reads a path in the short notation.
type scanner struct {
	text string
	at   int
}

// skip goes to the next character that is not a divider.
func (s *scanner) skip() {
	for s.at < len(s.text) && isDivider(rune(s.text[s.at])) {
		s.at++
	}
}

// more tells if the next part of the text is a number.
func (s *scanner) more() bool {
	s.skip()
	if s.at >= len(s.text) {
		return false
	}
	c := s.text[s.at]
	return c >= '0' && c <= '9' || c == '-' || c == '+' || c == '.'
}

// number reads a number. The result is 0 if the text is not correct.
func (s *scanner) number() float64 {
	s.skip()
	start := s.at
	for s.at < len(s.text) {
		c := s.text[s.at]
		sign := (c == '-' || c == '+') && (s.at == start || s.text[s.at-1]|32 == 'e')
		if !(c >= '0' && c <= '9' || c == '.' || c|32 == 'e' || sign) {
			break
		}
		s.at++
	}
	v, err := strconv.ParseFloat(s.text[start:s.at], 64)
	if err != nil || v-v != 0 {
		return 0
	}
	return v
}

// readPath reads a path in the short notation, such as "M 0,0 L 10,0 V 20 Z".
func readPath(text string) *geometry {
	s := scanner{text: text}
	g := &geometry{}
	p := &g.fill
	var control shape.Point // The reflected control point for the smooth curves.
	before := byte(0)
	for {
		s.skip()
		if s.at >= len(s.text) {
			break
		}
		command := s.text[s.at]
		s.at++
		kind := command &^ 32 // The capital letter.
		relative := command != kind
		// point reads a position.
		point := func() shape.Point {
			q := shape.Pt(s.number(), s.number())
			if relative {
				q.X, q.Y = q.X+p.Current.X, q.Y+p.Current.Y
			}
			return q
		}
		if kind == 'F' {
			g.nonZero = s.number() == 1
			continue
		}
		if kind == 'Z' {
			p.CloseLine()
			before = kind
			continue
		}
		for first := true; s.more(); first = false {
			switch kind {
			case 'M':
				if first {
					p.Move(point())
				} else {
					p.Line(point())
				}
			case 'L':
				p.Line(point())
			case 'H', 'V':
				q, v := p.Current, s.number()
				target := &q.X
				if kind == 'V' {
					target = &q.Y
				}
				if relative {
					v += *target
				}
				*target = v
				p.Line(q)
			case 'C':
				a, b, to := point(), point(), point()
				p.Curve(a, b, to)
				control = b
			case 'S':
				a := p.Current
				if before == 'C' || before == 'S' {
					a = shape.Pt(2*a.X-control.X, 2*a.Y-control.Y)
				}
				b, to := point(), point()
				p.Curve(a, b, to)
				control = b
			case 'Q':
				a, to := point(), point()
				quadratic(p, a, to)
			case 'A':
				radius := shape.Pt(s.number(), s.number())
				turn, large, clockwise := s.number(), s.number() != 0, s.number() != 0
				arc(p, radius, turn, large, clockwise, point())
			default:
				s.number() // An unknown command.
			}
			before = kind
		}
	}
	g.stroke = g.fill
	return g
}

// quadratic adds a curve with one control point.
//
// Parameters:
//   - p: the path.
//   - control, to: the control point and the end.
func quadratic(p *shape.Path, control, to shape.Point) {
	from := p.Current
	p.Curve(shape.Pt((from.X+2*control.X)/3, (from.Y+2*control.Y)/3), shape.Pt((to.X+2*control.X)/3, (to.Y+2*control.Y)/3), to)
}

// arc adds a part of an ellipse. The method is the one of the SVG standard.
//
// Parameters:
//   - p: the path.
//   - radius: the two radii.
//   - turn: the rotation of the ellipse in degrees.
//   - large: use the arc with more than 180 degrees.
//   - clockwise: the direction.
//   - to: the end.
func arc(p *shape.Path, radius shape.Point, turn float64, large, clockwise bool, to shape.Point) {
	from := p.Current
	rx, ry := math.Abs(radius.X), math.Abs(radius.Y)
	if rx == 0 || ry == 0 || from == to {
		p.Line(to)
		return
	}
	sin, cos := math.Sincos(turn * math.Pi / 180)
	rotate := shape.Matrix{cos, sin, -sin, cos}
	back := shape.Matrix{cos, -sin, sin, cos}
	half := back.Apply(shape.Pt((from.X-to.X)/2, (from.Y-to.Y)/2))
	if size := math.Hypot(half.X/rx, half.Y/ry); size > 1 { // The ellipse is too small.
		rx, ry = rx*size, ry*size
	}
	u, v := half.X/rx, half.Y/ry
	k := math.Sqrt(max(1/(u*u+v*v)-1, 0))
	if large == clockwise {
		k = -k
	}
	center := shape.Pt(k*v, -k*u) // In the coordinates of a circle with the radius 1.
	start := math.Atan2(v-center.Y, u-center.X)
	angle := math.Atan2(-v-center.Y, -u-center.X) - start
	if clockwise && angle < 0 {
		angle += 2 * math.Pi
	} else if !clockwise && angle > 0 {
		angle -= 2 * math.Pi
	}
	middle := rotate.Apply(shape.Pt(center.X*rx, center.Y*ry))
	m := shape.Matrix{rx, 0, 0, ry}.Then(rotate).At(shape.Pt(middle.X+(from.X+to.X)/2, middle.Y+(from.Y+to.Y)/2))
	n := int(math.Ceil(math.Abs(angle) / (math.Pi / 2)))
	step := angle / float64(n)
	reach := 4.0 / 3 * math.Tan(step/4)
	for i := range n {
		s0, c0 := math.Sincos(start + float64(i)*step)
		s1, c1 := math.Sincos(start + float64(i+1)*step)
		end := m.Apply(shape.Pt(c1, s1))
		if i == n-1 {
			end = to
		}
		p.Curve(m.Apply(shape.Pt(c0-reach*s0, s0+reach*c0)), m.Apply(shape.Pt(c1+reach*s1, s1-reach*c1)), end)
	}
}

// geometry reads the path of an element. It is a text, or an element "PathGeometry".
//
// Parameters:
//   - n: the element.
//   - name: the name of the property, such as "Data".
func (d *drawing) geometry(n *node, name string) *geometry {
	text, element := d.property(n, name)
	if element == nil {
		if text == "" {
			return nil
		}
		return readPath(text)
	}
	g := &geometry{}
	if figures := element.values["Figures"]; figures != "" {
		g = readPath(figures)
	}
	g.nonZero = g.nonZero || element.values["FillRule"] == "NonZero"
	for _, f := range element.find("PathFigure") {
		start := numbers(f.values["StartPoint"])
		if len(start) != 2 {
			continue
		}
		var figure, visible shape.Path
		figure.Move(shape.Pt(start[0], start[1]))
		visible.Move(figure.Current)
		solid := true
		for _, s := range f.children {
			first := len(figure.Segments)
			readSegment(&figure, s)
			if hidden := s.values["IsStroked"] == "false"; hidden {
				solid = false
				visible.Move(figure.Current)
			} else {
				visible.Add(&shape.Path{Segments: figure.Segments[first:]}, shape.Identity)
			}
		}
		if f.values["IsClosed"] == "true" {
			if solid {
				visible.CloseLine()
			} else {
				visible.Line(figure.Start)
			}
			figure.CloseLine()
		}
		if f.values["IsFilled"] != "false" {
			g.fill.Add(&figure, shape.Identity)
		}
		g.stroke.Add(&visible, shape.Identity)
	}
	if _, transform := d.property(element, "Transform"); transform != nil || element.values["Transform"] != "" {
		m := d.matrix(element, "Transform")
		var fill, stroke shape.Path
		fill.Add(&g.fill, m)
		stroke.Add(&g.stroke, m)
		g.fill, g.stroke = fill, stroke
	}
	return g
}

// readSegment adds an element such as "PolyLineSegment" to a path.
func readSegment(p *shape.Path, s *node) {
	list := numbers(s.values["Points"])
	var points []shape.Point
	for ; len(list) >= 2; list = list[2:] {
		points = append(points, shape.Pt(list[0], list[1]))
	}
	switch s.name {
	case "PolyLineSegment":
		for _, q := range points {
			p.Line(q)
		}
	case "PolyBezierSegment":
		for ; len(points) >= 3; points = points[3:] {
			p.Curve(points[0], points[1], points[2])
		}
	case "PolyQuadraticBezierSegment":
		for ; len(points) >= 2; points = points[2:] {
			quadratic(p, points[0], points[1])
		}
	case "ArcSegment":
		to, size := numbers(s.values["Point"]), numbers(s.values["Size"])
		if len(to) == 2 && len(size) == 2 {
			arc(p, shape.Pt(size[0], size[1]), s.number("RotationAngle", 0), s.values["IsLargeArc"] == "true",
				s.values["SweepDirection"] == "Clockwise", shape.Pt(to[0], to[1]))
		}
	}
}

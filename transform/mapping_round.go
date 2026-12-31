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

// Changed: ported to Go from MagickCore/distort.c in ImageMagick 7.1.2-39.

package transform

import (
	"fmt"
	"math"

	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/internal/number"
)

// This file has the mappings that use angles and distances.

// round returns the nearest integer. The result for a number in the middle is the larger one.
func round(x float64) float64 {
	if low, high := math.Floor(x), math.Ceil(x); x-low < high-x {
		return low
	} else {
		return high
	}
}

// length returns the distance of a position from (0,0).
func length(x, y float64) float64 { return math.Sqrt(float64(x*x) + float64(y*y)) }

// argument returns an argument, or a different value if it is not available.
//
// Parameters:
//   - args: the arguments.
//   - i: the number of the argument.
//   - other: the value for a missing argument.
func argument(args []float64, i int, other float64) float64 {
	if i < len(args) {
		return args[i]
	}
	return other
}

// arc is the mapping for [DistortArc].
type arc struct {
	middle float64 // The angle of the middle of the input, in radians.
	angle  float64 // The angle between the left and the right side of the input.
	radius float64 // The radius of the top of the input.
	depth  float64 // The difference between the radius of the top and of the bottom.
	center float64 // The middle column of the input.

	perTurn, perRadius float64 // The number of columns for a full turn, and of rows for a distance of 1.
}

// newArc makes an [arc].
//
// Parameters:
//   - f: the rectangle of the input.
//   - args: refer to [DistortArc].
func newArc(f *frame, args []float64) (mapping, error) {
	if argument(args, 0, 1) < epsilon || argument(args, 2, 1) < epsilon {
		return nil, fmt.Errorf("the angle or the radius is too small: %w", ErrArguments)
	}
	m := &arc{middle: -math.Pi / 2, angle: math.Pi / 2, depth: max(f.height-1, 1), center: (f.width - 1) / 2}
	if len(args) > 0 {
		m.angle = radians(args[0])
	}
	m.middle += radians(argument(args, 1, 0))
	m.middle /= 2 * math.Pi
	m.middle -= round(m.middle)
	m.middle *= 2 * math.Pi
	m.radius = f.width/m.angle + m.depth/2
	if len(args) >= 3 {
		if len(args) >= 4 {
			m.depth = args[2] - args[3]
		} else {
			m.depth *= args[2] / m.radius
		}
		m.radius = args[2]
	}
	if len(args) >= 4 && math.Abs(m.depth) < epsilon {
		return nil, fmt.Errorf("the two radii are equal: %w", ErrArguments)
	}
	return m, nil
}

// fit calculates the area of the result. Refer to [fitter].
func (m *arc) fit(f *frame) geometry.Rect {
	corner := func(angle, radius float64) (x, y float64) { return radius * math.Cos(angle), radius * math.Sin(angle) }
	first, last, inner := m.middle-m.angle/2, m.middle+m.angle/2, m.radius-m.depth
	b := boundsOf(corner(first, m.radius))
	b.add(corner(first, inner))
	b.add(corner(last, m.radius))
	b.add(corner(last, inner))
	// The arc can touch the sides of the area at each quarter of a turn.
	full := m.angle >= 2*math.Pi
	angle := 0.0
	if !full {
		angle = math.Ceil(first/(math.Pi/2)) * (math.Pi / 2)
	}
	for n := 0; n < 4 && (full || angle < last); n++ {
		b.add(corner(angle, max(m.radius, inner)))
		angle += math.Pi / 2
	}
	m.perTurn, m.perRadius = 2*math.Pi*f.width/m.angle, f.height*number.Reciprocal(m.depth)
	return b.area()
}

// at calculates a position. Refer to [mapping].
func (m *arc) at(p place, e *ellipse) (u, v, valid float64) {
	turn := (math.Atan2(p.y, p.x) - m.middle) / (2 * math.Pi)
	turn -= round(turn)
	radius := length(p.x, p.y)
	if radius > epsilon {
		e.scale(m.perTurn/(2*math.Pi*radius), 0, 0, m.perRadius)
	} else {
		e.scale(e.wide, 0, 0, m.perRadius)
	}
	return float64(turn*m.perTurn) + m.center + 0.5, (m.radius - radius) * m.perRadius, 1
}

// circle has the arguments of [DistortPolar] and [DistortDePolar].
type circle struct {
	largest, smallest float64 // The limits of the radius.
	x, y              float64 // The center.
	from, to          float64 // The limits of the angle, in radians. The angle 0 points down.
	hasCenter         bool
}

// newCircle reads the arguments.
//
// Parameters:
//   - f: the rectangle of the input.
//   - args: refer to [DistortPolar].
//   - most: the largest number of arguments.
func newCircle(f *frame, args []float64, most int) (*circle, error) {
	if len(args) == 3 || len(args) > most {
		return nil, countError(args, fmt.Sprintf("0 to %d, and not 3", most))
	}
	c := &circle{
		largest: argument(args, 0, 0), smallest: argument(args, 1, 0), x: f.width/2 + f.offsetX, y: f.height/2 + f.offsetY,
		from: -math.Pi, hasCenter: len(args) >= 2,
	}
	if len(args) >= 4 {
		c.x, c.y = args[2], args[3]
	}
	if len(args) >= 5 {
		c.from = radians(args[4])
	}
	c.to = c.from
	if len(args) >= 6 {
		c.to = radians(args[5])
	}
	if math.Abs(c.from-c.to) < epsilon {
		c.to += 2 * math.Pi
	}
	left, top := c.x-f.offsetX, c.y-f.offsetY // The distances from the center to the sides.
	right, bottom := left-f.width, top-f.height
	if math.Abs(c.largest) < epsilon { // The circle touches the nearest side.
		c.largest = min(math.Abs(left), math.Abs(top), math.Abs(right), math.Abs(bottom))
	}
	if math.Abs(-1-c.largest) < epsilon { // The circle contains all corners.
		c.largest = math.Sqrt(max(float64(left*left), float64(right*right)) + max(float64(top*top), float64(bottom*bottom)))
	}
	if c.largest < epsilon || c.smallest < -epsilon || c.largest-c.smallest < epsilon {
		return nil, fmt.Errorf("the radius is not possible: %w", ErrArguments)
	}
	return c, nil
}

// polar is the mapping for [DistortPolar].
type polar struct {
	*circle
	perAngle, perRadius float64 // The number of columns for an angle of 1, and of rows for a distance of 1.
	middle              float64 // The middle column of the input.
	top                 float64 // The first row of the input.
}

// newPolar makes a [polar].
//
// Parameters:
//   - f: the rectangle of the input.
//   - args: refer to [DistortPolar].
func newPolar(f *frame, args []float64) (mapping, error) {
	c, err := newCircle(f, args, 6)
	if err != nil {
		return nil, err
	}
	return &polar{c, f.width / (c.to - c.from), f.height / (c.largest - c.smallest), f.width/2 + f.offsetX, f.offsetY}, nil
}

// fit calculates the area of the result. Refer to [fitter].
func (m *polar) fit(*frame) geometry.Rect {
	if !m.hasCenter {
		m.x, m.y = 0, 0
	}
	b := boundsOf(m.x-m.largest, m.y-m.largest)
	b.add(m.x+m.largest, m.y+m.largest)
	return b.area()
}

// at calculates a position. Refer to [mapping].
func (m *polar) at(p place, e *ellipse) (u, v, valid float64) {
	x, y := p.x-m.x, p.y-m.y
	angle := math.Atan2(x, y) - (m.from+m.to)/2
	angle /= 2 * math.Pi
	angle -= round(angle)
	angle *= 2 * math.Pi
	radius := length(x, y)
	if radius > epsilon {
		e.scale(m.perAngle/radius, 0, 0, m.perRadius)
	} else {
		e.scale(e.wide, 0, 0, m.perRadius)
	}
	return float64(angle*m.perAngle) + m.middle, float64((radius-m.smallest)*m.perRadius) + m.top, 1
}

// dePolar is the mapping for [DistortDePolar].
type dePolar struct {
	*circle
	perColumn, perRow float64 // The angle for a column of the result, and the distance for a row.
}

// newDePolar makes a [dePolar].
//
// Parameters:
//   - f: the rectangle of the input.
//   - args: refer to [DistortDePolar]. ImageMagick permits two more arguments, but it does not use them.
func newDePolar(f *frame, args []float64) (mapping, error) {
	c, err := newCircle(f, args, 8)
	if err != nil {
		return nil, err
	}
	return &dePolar{c, (c.to - c.from) / f.width, (c.largest - c.smallest) / f.height}, nil
}

// fit calculates the area of the result. Refer to [fitter].
func (m *dePolar) fit(*frame) geometry.Rect {
	depth := m.largest - m.smallest
	area := geometry.Rect{Width: toInt(math.Ceil(depth * math.Abs(m.to-m.from) * 0.5)), Height: toInt(math.Ceil(depth))}
	m.perColumn, m.perRow = (m.to-m.from)*number.Reciprocal(float64(area.Width)), depth*number.Reciprocal(float64(area.Height))
	return area
}

// at calculates a position. Refer to [mapping].
func (m *dePolar) at(p place, _ *ellipse) (u, v, valid float64) {
	angle, radius := float64(p.column*m.perColumn)+m.from, float64(p.row*m.perRow)+m.smallest
	return float64(radius*math.Sin(angle)) + m.x, float64(radius*math.Cos(angle)) + m.y, 1
}

// cylinder has the properties of a cylinder that touches a plane.
type cylinder struct {
	angle, radius float64
	x, y          float64 // The center of the input.
	toX, toY      float64 // The center of the result.
}

// newCylinder reads the arguments.
//
// Parameters:
//   - f: the rectangle of the input.
//   - args: the angle of view.
func newCylinder(f *frame, args []float64) (c cylinder, err error) {
	if len(args) == 0 {
		return c, countError(args, "1")
	}
	if args[0] < epsilon || args[0] > 160 {
		return c, fmt.Errorf("the angle of view is %v: %w", args[0], ErrArguments)
	}
	x, y := f.width/2+f.offsetX, f.height/2+f.offsetY
	return cylinder{angle: radians(args[0]), x: x, y: y, toX: x, toY: y}, nil
}

// resize sets the center for a new size of the result.
//
// Parameters:
//   - width, height: the size.
func (c *cylinder) resize(width, height float64) geometry.Rect {
	width, height = math.Ceil(width), math.Ceil(height)
	c.toX, c.toY = width/2, height/2
	return geometry.Rect{Width: toInt(width), Height: toInt(height)}
}

// cylinder2Plane is the mapping for [DistortCylinder2Plane].
type cylinder2Plane struct{ cylinder }

// newCylinder2Plane makes a [cylinder2Plane]. Refer to [newCylinder].
func newCylinder2Plane(f *frame, args []float64) (mapping, error) {
	c, err := newCylinder(f, args)
	c.radius = f.width / c.angle
	return &cylinder2Plane{c}, err
}

// fit calculates the area of the result. Refer to [fitter].
func (m *cylinder2Plane) fit(f *frame) geometry.Rect {
	return m.resize(2*m.radius*math.Tan(m.angle/2), f.height/math.Cos(m.angle/2))
}

// at calculates a position. Refer to [mapping].
func (m *cylinder2Plane) at(p place, e *ellipse) (u, v, valid float64) {
	x, y := (p.x-m.toX)/m.radius, p.y-m.toY
	angle := math.Atan(x)
	cos := math.Cos(angle)
	v = y * cos
	e.scale(1/(1+float64(x*x)), 0, -x*v*cos*cos/m.radius, cos)
	return float64(m.radius*angle) + m.x, v + m.y, 1
}

// plane2Cylinder is the mapping for [DistortPlane2Cylinder].
type plane2Cylinder struct{ cylinder }

// newPlane2Cylinder makes a [plane2Cylinder]. Refer to [newCylinder].
func newPlane2Cylinder(f *frame, args []float64) (mapping, error) {
	c, err := newCylinder(f, args)
	c.radius = f.width / (2 * math.Tan(c.angle/2))
	return &plane2Cylinder{c}, err
}

// fit calculates the area of the result. Refer to [fitter].
func (m *plane2Cylinder) fit(f *frame) geometry.Rect { return m.resize(m.angle*m.radius, f.height) }

// at calculates a position. Refer to [mapping].
func (m *plane2Cylinder) at(p place, e *ellipse) (u, v, valid float64) {
	x, y := p.x-m.toX, p.y-m.toY
	// An angle of more than 90 degrees does not touch the plane.
	valid = (float64(m.radius*(math.Pi/2))-math.Abs(x))/e.step + 0.5
	if valid <= 0 {
		return 0, 0, valid
	}
	x /= m.radius
	scale, tan := number.Reciprocal(math.Cos(x)), math.Tan(x)
	v = y * scale
	e.scale(scale*scale, 0, v*tan/m.radius, scale)
	return float64(m.radius*tan) + m.x, v + m.y, valid
}

// barrel is the mapping for [DistortBarrel] and [DistortBarrelInverse]. The factor for a distance from the center is a polynomial
// of this distance.
type barrel struct {
	horizontal, vertical [4]float64 // The coefficients. The first one is for the third power of the distance.
	x, y                 float64    // The center.
	inverse              bool       // Divide by the polynomial.
}

// newBarrel makes the mapping for [DistortBarrel].
//
// Parameters:
//   - f: the rectangle of the input.
//   - args: refer to [DistortBarrel]. For the coefficients, the shorter side of the image has the length 2.
func newBarrel(f *frame, args []float64) (mapping, error) {
	n := len(args)
	if n < 3 || n == 7 || n == 9 || n > 10 {
		return nil, countError(args, "3, 4, 5, 6, 8 or 10")
	}
	m := &barrel{x: f.width/2 + f.offsetX, y: f.height/2 + f.offsetY}
	if n == 5 || n == 6 || n == 10 {
		m.x, m.y = args[n-2], args[n-1]
		n -= 2
	}
	scale := 2 / min(f.width, f.height)
	last := 1 - args[0] - args[1] - args[2]
	if n > 3 {
		last = args[3]
	}
	m.horizontal = [4]float64{args[0] * number.Pow(scale, 3), args[1] * (scale * scale), args[2] * scale, last}
	m.vertical = m.horizontal
	if n >= 8 {
		m.vertical = [4]float64{args[4] * number.Pow(scale, 3), args[5] * scale * scale, args[6] * scale, args[7]}
	}
	return m, nil
}

// newBarrelInverse makes the mapping for [DistortBarrelInverse]. Refer to [newBarrel].
func newBarrelInverse(f *frame, args []float64) (mapping, error) {
	m, err := newBarrel(f, args)
	if err == nil {
		m.(*barrel).inverse = true
	}
	return m, err
}

// at calculates a position. Refer to [mapping].
func (m *barrel) at(p place, e *ellipse) (u, v, valid float64) {
	x, y := p.x-m.x, p.y-m.y
	r := length(x, y)
	if r <= epsilon {
		u, v = m.horizontal[3], m.vertical[3]
		if m.inverse {
			u, v = number.Reciprocal(u), number.Reciprocal(v)
		}
		e.scale(u, 0, 0, v)
		return p.x, p.y, 1
	}
	// factor returns the value of the polynomial, and its derivative divided by the distance.
	factor := func(c *[4]float64) (value, change float64) {
		value = float64((float64((float64(c[0]*r)+c[1])*r)+c[2])*r) + c[3]
		change = (float64((float64(3*c[0]*r)+float64(2*c[1]))*r) + c[2]) / r
		if m.inverse {
			value = number.Reciprocal(value)
			change *= -value * value
		}
		return value, change
	}
	fx, gx := factor(&m.horizontal)
	fy, gy := factor(&m.vertical)
	e.scale(float64(gx*x*x)+fx, gx*x*y, gy*x*y, float64(gy*y*y)+fy)
	return float64(x*fx) + m.x, float64(y*fy) + m.y, 1
}

// shepards is the mapping for [DistortShepards]. Each point moves the positions near it more than those that are far away.
type shepards struct {
	points []float64
	power  float64 // The exponent for the square of the distance.
}

// newShepards makes a [shepards].
//
// Parameters:
//   - f: the frame with the exponent.
//   - args: one or more points.
func newShepards(f *frame, args []float64) (mapping, error) {
	if len(args) == 0 || len(args)%4 != 0 {
		return nil, countError(args, "one or more points with four numbers")
	}
	return &shepards{args, f.power}, nil
}

// at calculates a position. Refer to [mapping].
func (m *shepards) at(p place, _ *ellipse) (u, v, valid float64) {
	square := func(point []float64) float64 {
		x, y := p.x-point[2], p.y-point[3]
		return float64(x*x) + float64(y*y)
	}
	// The weights are relative to the nearest point, thus a large exponent does not make all of them 0.
	nearest := math.MaxFloat64
	for q := m.points; len(q) > 0; q = q[4:] {
		nearest = min(nearest, square(q))
	}
	nearest = max(nearest, 1)
	total := 0.0
	for q := m.points; len(q) > 0; q = q[4:] {
		weight := number.Pow(nearest/max(square(q), 1), m.power)
		u += float64((q[0] - q[2]) * weight)
		v += float64((q[1] - q[3]) * weight)
		total += weight
	}
	if total > 0 {
		u, v = u/total, v/total
	}
	return u + p.x, v + p.y, 1
}

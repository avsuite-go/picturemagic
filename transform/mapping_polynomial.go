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

// This file has the mappings that are quotients of polynomials.

// countError returns the error for a wrong number of arguments.
//
// Parameters:
//   - args: the arguments.
//   - want: the correct number, in words.
func countError(args []float64, want string) error {
	return fmt.Errorf("the number of arguments is %d, but the method needs %s: %w", len(args), want, ErrArguments)
}

// linear returns a·x + b·y + c.
func linear(a, b, c, x, y float64) float64 { return float64(a*x) + float64(b*y) + c }

// radians changes an angle from degrees to radians.
func radians(degrees float64) float64 { return math.Pi * degrees / 180 }

// bounds is the smallest rectangle that contains some points.
type bounds struct{ left, top, right, bottom float64 }

// boundsOf returns the bounds of one point.
func boundsOf(x, y float64) bounds { return bounds{x, y, x, y} }

// add makes the rectangle so large that it contains a point.
func (b *bounds) add(x, y float64) {
	b.left, b.top, b.right, b.bottom = min(b.left, x), min(b.top, y), max(b.right, x), max(b.bottom, y)
}

// area returns the pixels in the rectangle. The result also contains the pixels at the edges that have only a small part of a color.
func (b *bounds) area() geometry.Rect {
	x, y := toInt(math.Floor(b.left-0.5)), toInt(math.Floor(b.top-0.5))
	return geometry.Rect{
		Width: max(toInt(math.Ceil(b.right-float64(x)+0.5)), 0), Height: max(toInt(math.Ceil(b.bottom-float64(y)+0.5)), 0), X: x, Y: y,
	}
}

// corners returns the bounds of the four corners of the input after a change of their positions.
//
// Parameters:
//   - move: the function that changes a position.
func (f *frame) corners(move func(x, y float64) (float64, float64)) *bounds {
	b := boundsOf(move(f.pageX, f.pageY))
	b.add(move(f.pageX+f.width, f.pageY))
	b.add(move(f.pageX, f.pageY+f.height))
	b.add(move(f.pageX+f.width, f.pageY+f.height))
	return &b
}

// affine is a linear mapping. The first three coefficients give u, and the other three give v.
type affine [6]float64

// at calculates a position. Refer to [mapping].
func (a *affine) at(p place, e *ellipse) (u, v, valid float64) {
	e.scale(a[0], a[1], a[3], a[4])
	u, v = a.move(p.x, p.y)
	return u, v, 1
}

// move returns the position (u,v) for the position (x,y).
func (a *affine) move(x, y float64) (u, v float64) {
	return linear(a[0], a[1], a[2], x, y), linear(a[3], a[4], a[5], x, y)
}

// inverse returns the mapping in the opposite direction.
func (a *affine) inverse() *affine {
	d := number.Reciprocal(float64(a[0]*a[4]) - float64(a[1]*a[3]))
	return &affine{
		d * a[4], d * -a[1], d * (float64(a[1]*a[5]) - float64(a[2]*a[4])),
		d * -a[3], d * a[0], d * (float64(a[2]*a[3]) - float64(a[0]*a[5])),
	}
}

// fit calculates the area of the result. Refer to [fitter].
func (a *affine) fit(f *frame) geometry.Rect { return f.corners(a.inverse().move).area() }

// newAffine makes the mapping for [DistortAffine].
//
// Parameters:
//   - args: one or more points. One point moves the image. Two points also turn and scale it.
func newAffine(_ *frame, args []float64) (mapping, error) {
	if len(args) == 0 || len(args)%4 != 0 {
		return nil, countError(args, "one or more points with four numbers")
	}
	if len(args) == 4 {
		return &affine{1, 0, args[0] - args[2], 0, 1, args[1] - args[3]}, nil
	}
	s := newSystem(3, 2)
	for p := args; len(p) > 0; p = p[4:] {
		s.add([]float64{p[2], p[3], 1}, p[0], p[1])
	}
	if len(args) == 8 { // Make a third point: turn the second point around the first one by 90 degrees.
		s.add([]float64{args[2] - (args[7] - args[3]), args[3] + (args[6] - args[2]), 1},
			args[0]-args[5]+args[1], args[1]+args[4]-args[0])
	}
	c, err := s.solve()
	if err != nil {
		return nil, err
	}
	return &affine{c[0][0], c[0][1], c[0][2], c[1][0], c[1][1], c[1][2]}, nil
}

// newRigidAffine makes the mapping for [DistortRigidAffine].
//
// Parameters:
//   - args: two or more points.
func newRigidAffine(_ *frame, args []float64) (mapping, error) {
	if len(args) < 8 || len(args)%4 != 0 {
		return nil, countError(args, "two or more points with four numbers")
	}
	s := newSystem(4, 1)
	for p := args; len(p) > 0; p = p[4:] {
		s.add([]float64{p[0], -p[1], 1, 0}, p[2])
		s.add([]float64{p[1], p[0], 0, 1}, p[3])
	}
	solution, err := s.solve()
	if err != nil {
		return nil, err
	}
	c := solution[0]
	if float64(c[0]*c[0])+float64(c[1]*c[1]) < epsilon {
		return nil, fmt.Errorf("the points are too near to each other: %w", ErrArguments)
	}
	return (&affine{c[0], -c[1], c[2], c[1], c[0], c[3]}).inverse(), nil
}

// newAffineProjection makes the mapping for [DistortAffineProjection].
//
// Parameters:
//   - args: the coefficients sx, rx, ry, sy, tx, ty.
func newAffineProjection(_ *frame, args []float64) (mapping, error) {
	if len(args) != 6 {
		return nil, countError(args, "6")
	}
	if math.Abs(float64(args[0]*args[3])-float64(args[1]*args[2])) < epsilon {
		return nil, fmt.Errorf("the coefficients make an image without an area: %w", ErrArguments)
	}
	return (&affine{args[0], args[2], args[4], args[1], args[3], args[5]}).inverse(), nil
}

// newScaleRotateTranslate makes the mapping for [DistortScaleRotateTranslate].
//
// Parameters:
//   - f: the rectangle of the input. Its middle is the usual center.
//   - args: refer to [DistortScaleRotateTranslate].
func newScaleRotateTranslate(f *frame, args []float64) (mapping, error) {
	if len(args) == 0 || len(args) > 7 {
		return nil, countError(args, "1 to 7")
	}
	x, y := f.width/2+f.offsetX, f.height/2+f.offsetY
	if len(args) > 2 {
		x, y, args = args[0], args[1], args[2:]
	}
	newX, newY := x, y
	if n := len(args); n > 3 {
		newX, newY, args = args[n-2], args[n-1], args[:n-2]
	}
	angle, args := args[len(args)-1], args[:len(args)-1]
	scaleX, scaleY := 1.0, 1.0
	if len(args) > 0 {
		scaleX, scaleY = args[0], args[len(args)-1]
	}
	if math.Abs(scaleX) < epsilon || math.Abs(scaleY) < epsilon {
		return nil, fmt.Errorf("the scale is 0: %w", ErrArguments)
	}
	sin, cos := number.SinCos(radians(angle))
	a := &affine{cos / scaleX, sin / scaleX, 0, -sin / scaleY, cos / scaleY, 0}
	a[2] = x - float64(newX*a[0]) - float64(newY*a[1])
	a[5] = y - float64(newX*a[3]) - float64(newY*a[4])
	return a, nil
}

// perspective is a mapping with quotients of linear functions. The coefficients 0 to 2 are the dividend of u, and 3 to 5 are the
// dividend of v. The divisor of the two is c[6]·x + c[7]·y + 1.
type perspective struct {
	c      [8]float64
	ground float64 // The sign of the divisor for the visible positions. The other positions are above the horizon.
}

// at calculates a position. Refer to [mapping].
func (m *perspective) at(p place, e *ellipse) (u, v, valid float64) {
	c := &m.c
	a, b := linear(c[0], c[1], c[2], p.x, p.y), linear(c[3], c[4], c[5], p.x, p.y)
	r := linear(c[6], c[7], 1, p.x, p.y)
	if !(r*m.ground < 0) {
		valid = 1
	}
	// At the horizon, mix the color with the color for the sky.
	if width := max(math.Abs(c[6]), math.Abs(c[7])) * e.step; math.Abs(r)*2 < width {
		valid = 0.5 + m.ground*r/width
	}
	if valid <= 0 {
		return 0, 0, valid
	}
	scale := number.Reciprocal(r)
	u, v = a*scale, b*scale
	scale *= scale
	e.scale(
		(float64(r*c[0])-float64(a*c[6]))*scale, (float64(r*c[1])-float64(a*c[7]))*scale,
		(float64(r*c[3])-float64(b*c[6]))*scale, (float64(r*c[4])-float64(b*c[7]))*scale,
	)
	return u, v, valid
}

// inverse returns the coefficients for the opposite direction.
func (m *perspective) inverse() [8]float64 {
	c := &m.c
	d := number.Reciprocal(float64(c[0]*c[4]) - float64(c[3]*c[1]))
	return [8]float64{
		d * (c[4] - float64(c[7]*c[5])), d * (float64(c[7]*c[2]) - c[1]), d * (float64(c[1]*c[5]) - float64(c[4]*c[2])),
		d * (float64(c[6]*c[5]) - c[3]), d * (c[0] - float64(c[6]*c[2])), d * (float64(c[3]*c[2]) - float64(c[0]*c[5])),
		d * (float64(c[3]*c[7]) - float64(c[6]*c[4])), d * (float64(c[6]*c[1]) - float64(c[0]*c[7])),
	}
}

// fit calculates the area of the result. Refer to [fitter].
func (m *perspective) fit(f *frame) geometry.Rect {
	c := m.inverse()
	return f.corners(func(x, y float64) (float64, float64) {
		scale := number.Reciprocal(linear(c[6], c[7], 1, x, y))
		return scale * linear(c[0], c[1], c[2], x, y), scale * linear(c[3], c[4], c[5], x, y)
	}).area()
}

// setGround finds the visible side of the horizon.
//
// Parameters:
//   - x, y: a position in the result that is visible.
func (m *perspective) setGround(x, y float64) *perspective {
	m.ground = 1
	if linear(m.c[6], m.c[7], 1, x, y) < 0 {
		m.ground = -1
	}
	return m
}

// newPerspective makes the mapping for [DistortPerspective].
//
// Parameters:
//   - args: four or more points.
func newPerspective(_ *frame, args []float64) (mapping, error) {
	if len(args) < 16 || len(args)%4 != 0 {
		return nil, countError(args, "four or more points with four numbers")
	}
	s := newSystem(8, 1)
	for p := args; len(p) > 0; p = p[4:] {
		u, v, x, y := p[0], p[1], p[2], p[3]
		s.add([]float64{x, y, 1, 0, 0, 0, -x * u, -y * u}, u)
		s.add([]float64{0, 0, 0, x, y, 1, -x * v, -y * v}, v)
	}
	c, err := s.solve()
	if err != nil {
		return nil, err
	}
	return (&perspective{c: [8]float64(c[0])}).setGround(args[2], args[3]), nil
}

// newPerspectiveProjection makes the mapping for [DistortPerspectiveProjection].
//
// Parameters:
//   - args: the eight coefficients for the direction from the input to the result.
func newPerspectiveProjection(_ *frame, args []float64) (mapping, error) {
	if len(args) != 8 {
		return nil, countError(args, "8")
	}
	if math.Abs(float64(args[0]*args[4])-float64(args[3]*args[1])) < epsilon {
		return nil, fmt.Errorf("the coefficients make an image without an area: %w", ErrArguments)
	}
	forward := perspective{c: [8]float64(args)}
	return (&perspective{c: forward.inverse()}).setGround(args[2], args[5]), nil
}

// polynomial is a mapping with a polynomial for u and one for v.
type polynomial struct{ u, v []float64 }

// powers has the exponents of x and y for each term of a [polynomial].
var powers = [...][2]int{
	{0, 0}, {1, 0}, {0, 1}, {1, 1}, {2, 0}, {0, 2}, {3, 0}, {2, 1}, {1, 2}, {0, 3}, {4, 0}, {3, 1}, {2, 2}, {1, 3}, {0, 4},
	{5, 0}, {4, 1}, {3, 2}, {2, 3}, {1, 4}, {0, 5},
}

// term returns v·x^i·y^j. If an exponent is negative, the result is 0.
func term(v, x, y float64, i, j int) float64 {
	if i < 0 || j < 0 {
		return 0
	}
	for range i {
		v *= x
	}
	for range j {
		v *= y
	}
	return v
}

// at calculates a position. Refer to [mapping].
func (m *polynomial) at(p place, e *ellipse) (u, v, valid float64) {
	var ux, uy, vx, vy float64
	for k, c := range m.u {
		i, j, d := powers[k][0], powers[k][1], m.v[k]
		value := term(1, p.x, p.y, i, j)
		u += float64(value * c)
		v += float64(value * d)
		byX, byY := term(float64(i), p.x, p.y, i-1, j), term(float64(j), p.x, p.y, i, j-1)
		ux += float64(byX * c)
		uy += float64(byY * c)
		vx += float64(byX * d)
		vy += float64(byY * d)
	}
	e.scale(ux, uy, vx, vy)
	return u, v, 1
}

// newPolynomial makes the mapping for [DistortPolynomial].
//
// Parameters:
//   - args: the order and the points.
func newPolynomial(_ *frame, args []float64) (mapping, error) {
	if len(args) == 0 {
		return nil, countError(args, "the order and some points")
	}
	order := args[0]
	if order < 1 || order > 5 || order != math.Floor(order) && math.Abs(order-1.5) > epsilon {
		return nil, fmt.Errorf("the order of the polynomial is %v: %w", order, ErrArguments)
	}
	count := int((order + 1) * (order + 2) / 2)
	args = args[1:]
	if len(args) < 4*count || len(args)%4 != 0 {
		return nil, countError(args, fmt.Sprintf("%d or more points with four numbers", count))
	}
	s, terms := newSystem(count, 2), make([]float64, count)
	for p := args; len(p) > 0; p = p[4:] {
		for k := range terms {
			terms[k] = term(1, p[2], p[3], powers[k][0], powers[k][1])
		}
		s.add(terms, p[0], p[1])
	}
	c, err := s.solve()
	if err != nil {
		return nil, err
	}
	return &polynomial{c[0], c[1]}, nil
}

// bilinear has the coefficients of the functions a·x + b·y + c·x·y + d for two values.
type bilinear struct{ u, v [4]float64 }

// solveBilinear calculates the coefficients from points.
//
// Parameters:
//   - args: four or more points.
//   - from, to: the positions of the argument and of the value in a point.
func solveBilinear(args []float64, from, to int) (b bilinear, err error) {
	if len(args) < 16 || len(args)%4 != 0 {
		return b, countError(args, "four or more points with four numbers")
	}
	s := newSystem(4, 2)
	for p := args; len(p) > 0; p = p[4:] {
		x, y := p[from], p[from+1]
		s.add([]float64{x, y, x * y, 1}, p[to], p[to+1])
	}
	c, err := s.solve()
	if err == nil {
		b.u, b.v = [4]float64(c[0]), [4]float64(c[1])
	}
	return b, err
}

// bilinearReverse is the mapping for [DistortBilinearReverse].
type bilinearReverse struct{ bilinear }

// newBilinearReverse makes a [bilinearReverse].
//
// Parameters:
//   - args: four or more points.
func newBilinearReverse(_ *frame, args []float64) (mapping, error) {
	b, err := solveBilinear(args, 2, 0)
	return &bilinearReverse{b}, err
}

// at calculates a position. Refer to [mapping].
func (m *bilinearReverse) at(p place, e *ellipse) (u, v, valid float64) {
	value := func(c *[4]float64) float64 {
		return float64(c[0]*p.x) + float64(c[1]*p.y) + float64(c[2]*p.x*p.y) + c[3]
	}
	e.scale(
		m.u[0]+float64(m.u[2]*p.y), m.u[1]+float64(m.u[2]*p.x),
		m.v[0]+float64(m.v[2]*p.y), m.v[1]+float64(m.v[2]*p.x),
	)
	return value(&m.u), value(&m.v), 1
}

// bilinearForward is the mapping for [DistortBilinearForward]. Its functions give the position in the result for a position in the
// input. Thus, the calculation in the opposite direction is the solution of a quadratic equation.
type bilinearForward struct {
	bilinear
	determinant, square float64 // The parts of the equation that are the same for all positions.
}

// newBilinearForward makes a [bilinearForward].
//
// Parameters:
//   - args: four or more points.
func newBilinearForward(_ *frame, args []float64) (mapping, error) {
	b, err := solveBilinear(args, 0, 2)
	return &bilinearForward{
		b, float64(b.u[0]*b.v[1]) - float64(b.u[1]*b.v[0]), 2 * (float64(b.u[2]*b.v[1]) - float64(b.u[1]*b.v[2])),
	}, err
}

// at calculates a position. Refer to [mapping].
func (m *bilinearForward) at(p place, _ *ellipse) (u, v, valid float64) {
	x, y := p.x-m.u[3], p.y-m.v[3]
	b := float64(m.v[2]*x) - float64(m.u[2]*y) + m.determinant
	c := float64(m.v[0]*x) - float64(m.u[0]*y)
	if math.Abs(m.square) < epsilon { // The equation is linear.
		if math.Abs(b) < epsilon {
			return 0, 0, 0
		}
		v = -c / b
	} else {
		c = float64(b*b) - float64(2*m.square*c)
		if c < 0 {
			return 0, 0, 0
		}
		v = (-b + math.Sqrt(c)) / m.square
	}
	// Two functions give u. Use the second one if the divisor of the first one is 0.
	if divisor := m.u[0] + float64(m.u[2]*v); math.Abs(divisor) >= epsilon {
		return (x - float64(m.u[1]*v)) / divisor, v, 1
	}
	if divisor := m.v[0] + float64(m.v[2]*v); math.Abs(divisor) >= epsilon {
		return (y - float64(m.v[1]*v)) / divisor, v, 1
	}
	return 0, 0, 0
}

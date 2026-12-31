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

// Package shape has positions, matrices and paths, and the areas that a pen paints. The readers of documents use it.
package shape

import "math"

// Point is a position.
type Point struct{ X, Y float64 }

// Pt returns a position.
func Pt(x, y float64) Point { return Point{x, y} }

// Matrix changes positions. As in PostScript, the new position is (a*x + c*y + e, b*x + d*y + f).
type Matrix [6]float64

// Identity is the matrix that changes nothing.
var Identity = Matrix{1, 0, 0, 1, 0, 0}

// Then returns the matrix that does the work of m, and then that of n.
func (m Matrix) Then(n Matrix) Matrix {
	return Matrix{
		m[0]*n[0] + m[1]*n[2], m[0]*n[1] + m[1]*n[3],
		m[2]*n[0] + m[3]*n[2], m[2]*n[1] + m[3]*n[3],
		m[4]*n[0] + m[5]*n[2] + n[4], m[4]*n[1] + m[5]*n[3] + n[5],
	}
}

// At returns the matrix with a different origin.
func (m Matrix) At(origin Point) Matrix {
	m[4], m[5] = origin.X, origin.Y
	return m
}

// Apply changes a position.
func (m Matrix) Apply(p Point) Point {
	d := m.Distance(p)
	return Point{d.X + m[4], d.Y + m[5]}
}

// Distance changes a Distance. The origin of the matrix has no effect on it.
func (m Matrix) Distance(p Point) Point {
	return Point{m[0]*p.X + m[2]*p.Y, m[1]*p.X + m[3]*p.Y}
}

// Determinant returns the factor by which the matrix changes an area.
func (m Matrix) Determinant() float64 { return m[0]*m[3] - m[1]*m[2] }

// Invert returns the matrix that undoes the work of m. The result is false if there is no such matrix.
func (m Matrix) Invert() (Matrix, bool) {
	d := m.Determinant()
	if d == 0 || math.IsNaN(d) || math.IsInf(d, 0) || math.IsInf(1/d, 0) {
		return Identity, false
	}
	return Matrix{
		m[3] / d, -m[1] / d, -m[2] / d, m[0] / d,
		(m[2]*m[5] - m[3]*m[4]) / d, (m[1]*m[4] - m[0]*m[5]) / d,
	}, true
}

// Uniform returns true if the matrix does not change the shape of a circle.
func (m Matrix) Uniform() bool {
	small := 1e-4 * (math.Abs(m[0]) + math.Abs(m[1]))
	same := func(a, b float64) bool { return math.Abs(a-b) <= small }
	return same(m[0], m[3]) && same(m[1], -m[2]) || same(m[0], -m[3]) && same(m[1], m[2])
}

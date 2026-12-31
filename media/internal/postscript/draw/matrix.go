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

import "math"

// point is a position.
type point struct{ x, y float64 }

// matrix changes positions. As in PostScript, the new position is (a*x + c*y + e, b*x + d*y + f).
type matrix [6]float64

// identity is the matrix that changes nothing.
var identity = matrix{1, 0, 0, 1, 0, 0}

// then returns the matrix that does the work of m, and then that of n.
func (m matrix) then(n matrix) matrix {
	return matrix{
		m[0]*n[0] + m[1]*n[2], m[0]*n[1] + m[1]*n[3],
		m[2]*n[0] + m[3]*n[2], m[2]*n[1] + m[3]*n[3],
		m[4]*n[0] + m[5]*n[2] + n[4], m[4]*n[1] + m[5]*n[3] + n[5],
	}
}

// at returns the matrix with a different origin.
func (m matrix) at(origin point) matrix {
	m[4], m[5] = origin.x, origin.y
	return m
}

// apply changes a position.
func (m matrix) apply(p point) point {
	d := m.distance(p)
	return point{d.x + m[4], d.y + m[5]}
}

// distance changes a distance. The origin of the matrix has no effect on it.
func (m matrix) distance(p point) point {
	return point{m[0]*p.x + m[2]*p.y, m[1]*p.x + m[3]*p.y}
}

// determinant returns the factor by which the matrix changes an area.
func (m matrix) determinant() float64 { return m[0]*m[3] - m[1]*m[2] }

// invert returns the matrix that undoes the work of m. The result is false if there is no such matrix.
func (m matrix) invert() (matrix, bool) {
	d := m.determinant()
	if d == 0 || math.IsNaN(d) || math.IsInf(d, 0) || math.IsInf(1/d, 0) {
		return identity, false
	}
	return matrix{
		m[3] / d, -m[1] / d, -m[2] / d, m[0] / d,
		(m[2]*m[5] - m[3]*m[4]) / d, (m[1]*m[4] - m[0]*m[5]) / d,
	}, true
}

// uniform returns true if the matrix does not change the shape of a circle.
func (m matrix) uniform() bool {
	small := 1e-4 * (math.Abs(m[0]) + math.Abs(m[1]))
	same := func(a, b float64) bool { return math.Abs(a-b) <= small }
	return same(m[0], m[3]) && same(m[1], -m[2]) || same(m[0], -m[3]) && same(m[1], m[2])
}

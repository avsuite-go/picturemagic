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

package number

import "math"

// double is a number with approximately 106 bits of precision. Its value is high + low.
type double struct{ high, low float64 }

// sum returns a+b without a rounding error.
func sum(a, b float64) double {
	s := a + b
	t := s - a
	return double{s, (a - (s - t)) + (b - t)}
}

// plus returns the sum of two numbers.
func (a double) plus(b double) double {
	s := sum(a.high, b.high)
	return sum(s.high, s.low+a.low+b.low)
}

// times returns the product of two numbers.
func (a double) times(b double) double {
	p := float64(a.high * b.high)
	return sum(p, math.FMA(a.high, b.high, -p)+float64(a.high*b.low)+float64(a.low*b.high))
}

// over returns the quotient of the number and a small integer.
func (a double) over(b float64) double {
	q := a.high / b
	return sum(q, (math.FMA(-q, b, a.high)+a.low)/b)
}

// quarter is a quarter of a turn, in radians. Its value is the sum of the three numbers.
var quarter = [3]float64{0x1.921fb54442d18p+0, 0x1.1a62633145c07p-54, -0x1.f1976b7ed8fbcp-110}

// SinCos returns the sine and the cosine of an angle, correct to the last bit. The functions of the package math can have a small
// error.
//
// Parameters:
//   - angle: the angle in radians.
func SinCos(angle float64) (sin, cos float64) {
	if !(math.Abs(angle) < 1e6) {
		return math.Sincos(angle)
	}
	ClearUpperHalves()
	turns := math.Round(angle / quarter[0])
	rest := double{high: angle}
	for _, part := range quarter {
		rest = rest.plus(double{high: -turns}.times(double{high: part}))
	}

	// Add the terms of the Taylor series. The angle is not more than π/4, thus 27 terms are sufficient.
	sums, term := [2]double{{high: 1}, {}}, double{high: 1}
	for i := 1; i < 28; i++ {
		term = term.times(rest).over(float64(i))
		change := term
		if i&2 != 0 {
			change = double{-term.high, -term.low}
		}
		sums[i&1] = sums[i&1].plus(change)
	}
	cos, sin = sums[0].high, sums[1].high
	switch int(turns) & 3 {
	case 1:
		return cos, -sin
	case 2:
		return -sin, -cos
	case 3:
		return -cos, sin
	}
	return sin, cos
}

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

// Changed: ported to Go from MagickCore/matrix.c in ImageMagick 7.1.2-39.

package transform

import (
	"fmt"
	"math"
	"math/big"
)

// longDouble is the number of bits in the mantissa of the C type "long double" on x86. ImageMagick solves equations with this type.
const longDouble = 64

// system is a set of linear equations for the coefficients of one or more functions. It can have more equations than coefficients.
// The solution is then the one with the least squares of the errors.
type system struct {
	matrix [][]float64
	values [][]float64 // The right sides of the equations for each function. Later this is the solution.
}

// newSystem makes a [system] without equations.
//
// Parameters:
//   - rank: the number of coefficients of a function.
//   - functions: the number of functions.
func newSystem(rank, functions int) *system {
	rows := func(n int) [][]float64 {
		result := make([][]float64, n)
		for i := range result {
			result[i] = make([]float64, rank)
		}
		return result
	}
	return &system{rows(rank), rows(functions)}
}

// add adds an equation for each function: the sum of the products of the terms and the coefficients is the value.
//
// Parameters:
//   - terms: the factors of the coefficients.
//   - values: the value for each function.
func (s *system) add(terms []float64, values ...float64) {
	for i, a := range terms {
		for j, b := range terms {
			s.matrix[i][j] += float64(a * b)
		}
	}
	for i, v := range values {
		for j, term := range terms {
			s.values[i][j] += float64(v * term)
		}
	}
}

// solve calculates the coefficients of each function with the Gauss-Jordan elimination.
func (s *system) solve() ([][]float64, error) {
	failure := fmt.Errorf("the points do not have one solution: %w", ErrArguments)
	rank := len(s.matrix)
	float := func(v float64) *big.Float { return new(big.Float).SetPrec(longDouble).SetFloat64(v) }
	matrix := make([][]*big.Float, rank)
	for i, row := range s.matrix {
		matrix[i] = make([]*big.Float, rank)
		for j, v := range row {
			if v != v || math.IsInf(v, 0) {
				return nil, failure
			}
			matrix[i][j] = float(v)
		}
	}
	used := make([]bool, rank)
	scale, product := float(0), float(0)
	for range rank {
		// Find the largest number in the rows and columns that are not complete.
		column, row, largest := -1, -1, float(0)
		for j := range rank {
			for k := range rank {
				if !used[j] && !used[k] && product.Abs(matrix[j][k]).Cmp(largest) > 0 {
					largest.Set(product)
					row, column = j, k
				}
			}
		}
		if column < 0 {
			return nil, failure
		}
		used[column] = true
		if row != column {
			matrix[row], matrix[column] = matrix[column], matrix[row]
			for _, v := range s.values {
				v[row], v[column] = v[column], v[row]
			}
		}
		pivot := matrix[column]
		scale.Quo(float(1), pivot[column])
		pivot[column].SetInt64(1)
		for _, v := range pivot {
			v.Mul(v, scale)
		}
		factor, _ := scale.Float64()
		for _, v := range s.values {
			if v[column] *= factor; v[column] != v[column] || math.IsInf(v[column], 0) {
				return nil, failure
			}
		}
		for j, other := range matrix {
			if j == column {
				continue
			}
			scale.Set(other[column])
			other[column].SetInt64(0)
			for k, v := range other {
				v.Sub(v, product.Mul(scale, pivot[k]))
			}
			for _, v := range s.values {
				change, _ := product.Mul(scale, float(v[column])).Float64()
				v[j] -= change
			}
		}
	}
	return s.values, nil
}

// sinCos returns the sine and the cosine of an angle, correct to the last bit. The functions of the package math can have a small
// error. It has an effect on the colors, because the table of the [resampler] has steps.
//
// Parameters:
//   - angle: the angle in radians.
func sinCos(angle float64) (sin, cos float64) {
	if !(math.Abs(angle) < 1e6) {
		return math.Sincos(angle)
	}
	const digits = "3.14159265358979323846264338327950288419716939937510582097494459"
	quarter, _, _ := big.ParseFloat(digits, 10, 200, big.ToNearestEven)
	quarter.Quo(quarter, big.NewFloat(2))
	turns := math.Round(angle / (math.Pi / 2))
	float := func(v float64) *big.Float { return new(big.Float).SetPrec(200).SetFloat64(v) }
	rest := float(angle)
	rest.Sub(rest, quarter.Mul(quarter, float(turns)))

	// Add the terms of the Taylor series. The angle is not more than π/4, thus 30 terms are sufficient.
	sums, term := [2]*big.Float{float(1), float(0)}, float(1)
	for i := 1; i < 30; i++ {
		term.Quo(term.Mul(term, rest), float(float64(i)))
		if i&2 == 0 {
			sums[i&1].Add(sums[i&1], term)
		} else {
			sums[i&1].Sub(sums[i&1], term)
		}
	}
	cos, _ = sums[0].Float64()
	sin, _ = sums[1].Float64()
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

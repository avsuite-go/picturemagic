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

import (
	"math"
	"math/big"
	"math/rand/v2"
	"testing"
)

// exact returns the sine and the cosine of an angle, from a calculation with 200 bits.
func exact(angle float64) (sin, cos float64) {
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

// TestSinCos compares the results with a calculation that has more precision.
func TestSinCos(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 2))
	for i := range 20000 {
		angle := (random.Float64() - 0.5) * math.Pow(10, float64(i%7))
		if i%5 == 0 { // Angles in full degrees, with results that are almost 0.
			angle = math.Pi * float64(i/5-2000) / 180
		}
		sin, cos := SinCos(angle)
		if s, c := exact(angle); sin != s || cos != c {
			t.Fatalf("%v: got %v, %v, want %v, %v", angle, sin, cos, s, c)
		}
	}
}

// BenchmarkSinCos measures the time for one angle.
func BenchmarkSinCos(b *testing.B) {
	for b.Loop() {
		SinCos(1.234)
	}
}

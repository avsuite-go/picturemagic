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

package rows

import (
	"math"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/avsuite-go/picturemagic/internal/kernel"
)

// lists are the numbers for one test of a function.
type lists struct {
	sums, weights []float64
	from, shares  [][]float64
}

// newLists makes numbers with very different sizes. Each list starts at a different position in the memory.
//
// Parameters:
//   - n: the number of sums.
//   - rows: the number of rows to add.
//   - special: also use infinite numbers and NaN.
func newLists(n, rows int, special bool) *lists {
	random := rand.New(rand.NewPCG(uint64(n), uint64(rows)))
	list := func(start, n int) []float64 {
		v := make([]float64, start+n)[start:]
		for i := range v {
			v[i] = math.Ldexp(random.Float64()-0.5, random.IntN(60)-30)
			if special && random.IntN(40) == 0 {
				v[i] = []float64{math.Inf(1), math.Inf(-1), math.NaN(), math.Copysign(0, -1), math.MaxFloat64, 5e-324}[random.IntN(6)]
			}
		}
		return v
	}
	l := &lists{sums: list(1, n), weights: list(0, rows)}
	for i := range rows {
		l.from, l.shares = append(l.from, list(i%4, n)), append(l.shares, list(i%3, n))
	}
	return l
}

// same tells if two lists have the same bits. All types of NaN are equal.
func same(a, b []float64) bool {
	return slices.EqualFunc(a, b, func(x, y float64) bool {
		return math.Float64bits(x) == math.Float64bits(y) || x != x && y != y
	})
}

// check compares all versions of a function with the plain version.
//
// Parameters:
//   - table: the versions.
//   - call: calls a version. The function writes its result to the sums.
func check[F any](t *testing.T, name string, table *kernel.Table[F], call func(f F, l *lists)) {
	var plain F
	for version, f := range table.All() {
		if version == kernel.Plain {
			plain = f
		}
		t.Run(name+"/"+version.String(), func(t *testing.T) {
			for n := range 70 {
				for _, rows := range []int{0, 1, 2, 3, 4, 5, 9} {
					for _, special := range []bool{false, true} {
						want, got := newLists(n, rows, special), newLists(n, rows, special)
						call(plain, want)
						if call(f, got); !same(got.sums, want.sums) {
							t.Fatalf("%d numbers, %d rows: got %v, want %v", n, rows, got.sums, want.sums)
						}
					}
				}
			}
		})
	}
}

// measure measures all versions of a function with 13 rows of 1920 pixels with three channels.
//
// Parameters: refer to [check].
func measure[F any](b *testing.B, name string, table *kernel.Table[F], call func(f F, l *lists)) {
	l := newLists(1920*3, 13, false)
	for version, f := range table.All() {
		b.Run(name+"/"+version.String(), func(b *testing.B) {
			for b.Loop() {
				call(f, l)
			}
		})
	}
}

// callMix calls a version of [Mix].
func callMix(f func(sums []float64, from [][]float64, weights []float64), l *lists) {
	f(l.sums, l.from, l.weights)
}

// callMixShares calls a version of [MixShares].
func callMixShares(f func(sums []float64, from, shares [][]float64, weights []float64), l *lists) {
	f(l.sums, l.from, l.shares, l.weights)
}

// TestVersions makes sure that all versions of each function give the same bits.
func TestVersions(t *testing.T) {
	check(t, "Mix", Mix, callMix)
	check(t, "MixShares", MixShares, callMixShares)
}

// BenchmarkVersions measures all versions of each function.
func BenchmarkVersions(b *testing.B) {
	measure(b, "Mix", Mix, callMix)
	measure(b, "MixShares", MixShares, callMixShares)
}

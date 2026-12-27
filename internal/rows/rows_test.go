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

	// These are for the functions that read or write samples. A row has pixels with three or four samples.
	total   []float64 // The sums of the shares.
	samples [][]float32
	spans   []Span
	out     []float32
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
		l.samples = append(l.samples, make([]float32, i%4+n)[i%4:])
		for j, v := range l.from[i] {
			l.samples[i][j] = float32(v)
		}
	}
	l.total, l.out = list(0, n/4), make([]float32, n)
	// The spans go from the start to the end of the first row. Some have no weights.
	for i := range max(n-1, 0) / 4 {
		size := min(random.IntN(6), n/4)
		first := min(i, n/4-size)
		l.spans = append(l.spans, Span{First: first, Weights: list(0, size)})
	}
	return l
}

// same tells if two lists have the same bits. All types of NaN are equal.
func same(a, b []float64) bool {
	return slices.EqualFunc(a, b, func(x, y float64) bool {
		return math.Float64bits(x) == math.Float64bits(y) || x != x && y != y
	})
}

// wide changes samples to float64.
func wide(samples []float32) []float64 {
	out := make([]float64, len(samples))
	for i, v := range samples {
		out[i] = float64(v)
	}
	return out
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
						call(f, got)
						for _, pair := range [][2][]float64{{got.sums, want.sums}, {got.total, want.total}, {wide(got.out), wide(want.out)}} {
							if !same(pair[0], pair[1]) {
								t.Fatalf("%d numbers, %d rows: got %v, want %v", n, rows, pair[0], pair[1])
							}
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

// callMixSamples calls a version of [MixSamples].
func callMixSamples(f func(sums []float64, from [][]float32, weights []float64), l *lists) {
	f(l.sums, l.samples, l.weights)
}

// callMixColors calls a version of [MixColors].
func callMixColors(f func(sums, shares []float64, from [][]float32, weights []float64), l *lists) {
	f(l.sums, l.total, l.samples, l.weights)
}

// callAcross calls a version of [Across]. The last sum is not a part of the result.
func callAcross(f func(sums []float64, source []float32, spans []Span), l *lists) {
	if len(l.samples) > 0 && len(l.spans) > 0 {
		n := len(l.spans) * 3
		f(l.sums[:n+1], l.samples[0][:len(l.samples[0])/4*3], l.spans)
		l.sums[n] = 0
	}
}

// callAcrossColors calls a version of [AcrossColors].
func callAcrossColors(f func(sums, shares []float64, source []float32, spans []Span), l *lists) {
	if len(l.samples) > 0 {
		f(l.sums, l.total, l.samples[0][:len(l.samples[0])/4*4], l.spans)
	}
}

// callStore calls a version of [Store].
func callStore(f func(out []float32, sums []float64, scale float64), l *lists) { f(l.out, l.sums, 0.7) }

// TestVersions makes sure that all versions of each function give the same bits.
func TestVersions(t *testing.T) {
	check(t, "Mix", Mix, callMix)
	check(t, "MixShares", MixShares, callMixShares)
	check(t, "MixSamples", MixSamples, callMixSamples)
	check(t, "MixColors", MixColors, callMixColors)
	check(t, "Across", Across, callAcross)
	check(t, "AcrossColors", AcrossColors, callAcrossColors)
	check(t, "Store", Store, callStore)
}

// BenchmarkVersions measures all versions of each function.
func BenchmarkVersions(b *testing.B) {
	measure(b, "Mix", Mix, callMix)
	measure(b, "MixShares", MixShares, callMixShares)
	measure(b, "MixSamples", MixSamples, callMixSamples)
	measure(b, "MixColors", MixColors, callMixColors)
	measure(b, "Across", Across, callAcross)
	measure(b, "AcrossColors", AcrossColors, callAcrossColors)
	measure(b, "Store", Store, callStore)
}

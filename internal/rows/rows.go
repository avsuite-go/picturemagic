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

// Package rows has the calculations on rows of numbers that use most of the time of the filters.
//
// Each function is a table with a plain version and faster versions. All versions give the same bits, because they do the same
// operations in the same sequence. Each list must have at least the length of the sums.
package rows

import "github.com/avsuite-go/picturemagic/internal/kernel"

var (
	// Mix calculates sums = sums + from[0]·weights[0] + from[1]·weights[1] + …, in this sequence.
	Mix = kernel.New(func(sums []float64, from [][]float64, weights []float64) { mix(sums, from, weights, 0) })
	// MixShares calculates sums = sums + from[0]·(shares[0]·weights[0]) + from[1]·(shares[1]·weights[1]) + …, in this sequence.
	MixShares = kernel.New(func(sums []float64, from, shares [][]float64, weights []float64) {
		mixShares(sums, from, shares, weights, 0)
	})
)

// mix is the plain version of [Mix].
//
// Parameters:
//   - start: the position of the first sum to calculate.
func mix(sums []float64, from [][]float64, weights []float64, start int) {
	n := len(sums)
	sums = sums[start:]
	// Four rows at a time need fewer accesses to the sums.
	for ; len(from) >= 4 && len(weights) >= 4; from, weights = from[4:], weights[4:] {
		a, b, c, d := from[0][start:n], from[1][start:n], from[2][start:n], from[3][start:n]
		a, b, c, d = a[:len(sums)], b[:len(sums)], c[:len(sums)], d[:len(sums)]
		wa, wb, wc, wd := weights[0], weights[1], weights[2], weights[3]
		for i, v := range sums {
			sums[i] = v + float64(wa*a[i]) + float64(wb*b[i]) + float64(wc*c[i]) + float64(wd*d[i])
		}
	}
	for k, row := range from {
		weight := weights[k]
		for i, v := range row[start:n] {
			sums[i] += float64(weight * v)
		}
	}
}

// mixShares is the plain version of [MixShares].
//
// Parameters:
//   - start: the position of the first sum to calculate.
func mixShares(sums []float64, from, shares [][]float64, weights []float64, start int) {
	n := len(sums)
	sums = sums[start:]
	for ; len(from) >= 2 && len(shares) >= 2 && len(weights) >= 2; from, shares, weights = from[2:], shares[2:], weights[2:] {
		a, b, sa, sb := from[0][start:n], from[1][start:n], shares[0][start:n], shares[1][start:n]
		a, b, sa, sb = a[:len(sums)], b[:len(sums)], sa[:len(sums)], sb[:len(sums)]
		wa, wb := weights[0], weights[1]
		for i, v := range sums {
			sums[i] = v + float64(float64(sa[i]*wa)*a[i]) + float64(float64(sb[i]*wb)*b[i])
		}
	}
	for k, row := range from {
		weight, share := weights[k], shares[k][start:n]
		for i, v := range row[start:n] {
			sums[i] += float64(float64(share[i]*weight) * v)
		}
	}
}

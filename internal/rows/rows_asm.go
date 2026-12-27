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

//go:build !purego && (amd64 || arm64)

package rows

import "github.com/avsuite-go/picturemagic/internal/kernel"

// unit is the smallest number of sums that the assembly calculates. It is a power of two.
const unit = 4

// init adds the versions in assembly.
func init() {
	Mix.Add(kernel.Assembly, mixAssembly, hasAssembly)
	MixShares.Add(kernel.Assembly, mixSharesAssembly, hasAssembly)
}

// mixBlocks calculates the first sums of [Mix].
//
// Parameters:
//   - sums: the first sum.
//   - n: the number of sums. It is a multiple of [unit] and more than 0.
//   - from: the first of the rows.
//   - rows: the number of rows, more than 0.
//   - weights: the first weight.
//
//go:noescape
func mixBlocks(sums *float64, n int, from *[]float64, rows int, weights *float64)

// mixSharesBlocks calculates the first sums of [MixShares]. Refer to mixBlocks.
//
//go:noescape
func mixSharesBlocks(sums *float64, n int, from, shares *[]float64, rows int, weights *float64)

// examine stops the program if a row is too short, because the assembly does not examine the lengths.
func examine[T any](rows [][]T, n int) {
	for _, row := range rows {
		_ = row[n-1]
	}
}

// mixAssembly is the version of [Mix] in assembly.
func mixAssembly(sums []float64, from [][]float64, weights []float64) {
	n, weights := len(sums)&^(unit-1), weights[:len(from)]
	if n > 0 && len(from) > 0 {
		examine(from, len(sums))
		mixBlocks(&sums[0], n, &from[0], len(from), &weights[0])
	}
	if n < len(sums) {
		mix(sums, from, weights, n)
	}
}

// mixSharesAssembly is the version of [MixShares] in assembly.
func mixSharesAssembly(sums []float64, from, shares [][]float64, weights []float64) {
	n, shares, weights := len(sums)&^(unit-1), shares[:len(from)], weights[:len(from)]
	if n > 0 && len(from) > 0 {
		examine(from, len(sums))
		examine(shares, len(sums))
		mixSharesBlocks(&sums[0], n, &from[0], &shares[0], len(from), &weights[0])
	}
	if n < len(sums) {
		mixShares(sums, from, shares, weights, n)
	}
}

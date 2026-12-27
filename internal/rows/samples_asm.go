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

// init adds the versions in assembly.
func init() {
	MixSamples.Add(kernel.Assembly, mixSamplesAssembly, hasAssembly)
	MixColors.Add(kernel.Assembly, mixColorsAssembly, hasAssembly)
	Across.Add(kernel.Assembly, acrossAssembly, hasAssembly)
	AcrossColors.Add(kernel.Assembly, acrossColorsAssembly, hasAssembly)
	Store.Add(kernel.Assembly, storeAssembly, hasAssembly)
}

// mixSamplesBlocks calculates the first sums of [MixSamples]. Refer to mixBlocks.
//
//go:noescape
func mixSamplesBlocks(sums *float64, n int, from *[]float32, rows int, weights *float64)

// mixColorsBlocks calculates the first sums of [MixColors].
//
// Parameters:
//   - n: the number of pixels. It is an even number and more than 0.
//   - others: refer to mixBlocks.
//
//go:noescape
func mixColorsBlocks(sums, shares *float64, n int, from *[]float32, rows int, weights *float64)

// acrossSpans is [Across] for spans that end before the last pixel of the source.
//
// Parameters:
//   - n: the number of spans, more than 0.
//
//go:noescape
func acrossSpans(sums *float64, source *float32, spans *Span, n int)

// acrossColorsSpans is [AcrossColors] for one or more spans.
//
// Parameters: refer to acrossSpans.
//
//go:noescape
func acrossColorsSpans(sums, shares *float64, source *float32, spans *Span, n int)

// storeBlocks calculates the first samples of [Store].
//
// Parameters:
//   - n: the number of samples. It is a multiple of [unit] and more than 0.
//
//go:noescape
func storeBlocks(out *float32, sums *float64, n int, scale float64)

// mixSamplesAssembly is the version of [MixSamples] in assembly.
func mixSamplesAssembly(sums []float64, from [][]float32, weights []float64) {
	n, weights := len(sums)&^(unit-1), weights[:len(from)]
	if n > 0 && len(from) > 0 {
		examine(from, len(sums))
		mixSamplesBlocks(&sums[0], n, &from[0], len(from), &weights[0])
	}
	if n < len(sums) {
		mixSamples(sums, from, weights, n)
	}
}

// mixColorsAssembly is the version of [MixColors] in assembly.
func mixColorsAssembly(sums, shares []float64, from [][]float32, weights []float64) {
	n, sums, weights := len(shares)&^1, sums[:len(shares)*4], weights[:len(from)]
	if n > 0 && len(from) > 0 {
		examine(from, len(sums))
		mixColorsBlocks(&sums[0], &shares[0], n, &from[0], len(from), &weights[0])
	}
	if n < len(shares) {
		mixColors(sums, shares, from, weights, n)
	}
}

// acrossAssembly is the version of [Across] in assembly.
func acrossAssembly(sums []float64, source []float32, spans []Span) {
	n := inside(spans, len(source)/3-1) // The assembly reads one more sample than a pixel has.
	if n > 0 {
		sums = sums[:len(spans)*3+1]
		acrossSpans(&sums[0], &source[0], &spans[0], n)
	}
	across(sums[n*3:], source, spans[n:])
}

// acrossColorsAssembly is the version of [AcrossColors] in assembly.
func acrossColorsAssembly(sums, shares []float64, source []float32, spans []Span) {
	n := inside(spans, len(source)/4)
	if n > 0 && len(source) > 0 {
		sums, shares = sums[:len(spans)*4], shares[:len(spans)]
		acrossColorsSpans(&sums[0], &shares[0], &source[0], &spans[0], n)
	} else {
		n = 0
	}
	acrossColors(sums[n*4:], shares[n:], source, spans[n:]) // This stops the program if a span is not in the row.
}

// storeAssembly is the version of [Store] in assembly.
func storeAssembly(out []float32, sums []float64, scale float64) {
	n, out := len(sums)&^(unit-1), out[:len(sums)]
	if n > 0 {
		storeBlocks(&out[0], &sums[0], n, scale)
	}
	store(out[n:], sums[n:], scale)
}

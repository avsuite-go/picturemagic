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

//go:build goexperiment.simd && (amd64 || arm64 || wasm)

package rows

import (
	"github.com/avsuite-go/picturemagic/internal/kernel"
	"github.com/avsuite-go/picturemagic/internal/vec"
)

// init adds the versions with vectors.
func init() {
	MixSamples.Add(kernel.Vector, mixSamplesVector, vec.Supported())
	Across.Add(kernel.Vector, acrossVector, vec.Supported())
}

// loadSamples reads a vector from a block of samples.
func loadSamples(b *[step]float32, i int) vec.Float64x4 {
	return vec.LoadSamples((*[lanes]float32)(b[i*lanes:]))
}

// mixSamplesVector is the version of [MixSamples] with vectors. Refer to [mixSharesVector].
func mixSamplesVector(sums []float64, from [][]float32, weights []float64) {
	weights = weights[:len(from)]
	i := 0
	for ; i <= len(sums)-step; i += step {
		out := block(sums[i:])
		s0, s1, s2, s3 := load(out, 0), load(out, 1), load(out, 2), load(out, 3)
		for k, row := range from {
			in, weight := (*[step]float32)(row[i:]), vec.Broadcast(weights[k])
			s0 = s0.Add(weight.Mul(loadSamples(in, 0)))
			s1 = s1.Add(weight.Mul(loadSamples(in, 1)))
			s2 = s2.Add(weight.Mul(loadSamples(in, 2)))
			s3 = s3.Add(weight.Mul(loadSamples(in, 3)))
		}
		save(out, 0, s0)
		save(out, 1, s1)
		save(out, 2, s2)
		save(out, 3, s3)
	}
	vec.Finish()
	if i < len(sums) {
		mixSamples(sums, from, weights, i)
	}
}

// acrossVector is the version of [Across] with vectors.
func acrossVector(sums []float64, source []float32, spans []Span) {
	count := inside(spans, len(source)/3-1) // A vector has one more sample than a pixel.
	zero := vec.Broadcast(0)                // In the loop, this instruction is very slow on amd64.
	for x, span := range spans[:count] {
		sum, pixels := zero, source[span.First*3:]
		for _, weight := range span.Weights {
			sum = sum.Add(vec.Broadcast(weight).Mul(vec.LoadSamples((*[lanes]float32)(pixels))))
			pixels = pixels[3:]
		}
		sum.StoreArray((*[lanes]float64)(sums[x*3:]))
	}
	vec.Finish()
	across(sums[count*3:], source, spans[count:])
}

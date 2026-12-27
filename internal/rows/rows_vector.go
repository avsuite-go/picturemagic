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
	_ "simd/archsimd" // The compiler inlines the methods of the vectors only with this import.

	"github.com/avsuite-go/picturemagic/internal/kernel"
	"github.com/avsuite-go/picturemagic/internal/vec"
)

const (
	lanes = 4         // The number of elements in a vector.
	step  = 4 * lanes // The number of sums that one pass of a loop calculates. More sums do not make the loops faster.
	strip = 512       // The number of sums that the program completes before it continues. They stay in the fastest cache.
)

// block is a pointer to the numbers for one pass of a loop.
type block = *[step]float64

// init adds the versions with vectors.
func init() {
	Mix.Add(kernel.Vector, mixVector, vec.Supported())
	MixShares.Add(kernel.Vector, mixSharesVector, vec.Supported())
}

// load reads a vector of a block.
func load(b block, i int) vec.Float64x4 { return vec.Load((*[lanes]float64)(b[i*lanes:])) }

// save writes a vector to a block.
func save(b block, i int, v vec.Float64x4) { v.StoreArray((*[lanes]float64)(b[i*lanes:])) }

// mixVector is the version of [Mix] with vectors.
func mixVector(sums []float64, from [][]float64, weights []float64) {
	done := len(sums) - len(sums)%step
	for i := 0; i < done; i += strip {
		end, k := min(i+strip, done), 0
		for ; k+4 <= len(from); k += 4 {
			mixFour(sums[i:end], from[k][i:end], from[k+1][i:end], from[k+2][i:end], from[k+3][i:end], (*[4]float64)(weights[k:]))
		}
		for ; k < len(from); k++ {
			mixOne(sums[i:end], from[k][i:end], weights[k])
		}
	}
	vec.Finish()
	if done < len(sums) {
		mix(sums, from, weights, done)
	}
}

// mixFour adds four rows to a strip. All lists have the same length, which is a multiple of [step].
func mixFour(sums, a, b, c, d []float64, weights *[4]float64) {
	wa, wb, wc, wd := vec.Broadcast(weights[0]), vec.Broadcast(weights[1]), vec.Broadcast(weights[2]), vec.Broadcast(weights[3])
	for len(sums) >= step && len(a) >= step && len(b) >= step && len(c) >= step && len(d) >= step {
		s, pa, pb, pc, pd := block(sums), block(a), block(b), block(c), block(d)
		save(s, 0, load(s, 0).Add(wa.Mul(load(pa, 0))).Add(wb.Mul(load(pb, 0))).Add(wc.Mul(load(pc, 0))).Add(wd.Mul(load(pd, 0))))
		save(s, 1, load(s, 1).Add(wa.Mul(load(pa, 1))).Add(wb.Mul(load(pb, 1))).Add(wc.Mul(load(pc, 1))).Add(wd.Mul(load(pd, 1))))
		save(s, 2, load(s, 2).Add(wa.Mul(load(pa, 2))).Add(wb.Mul(load(pb, 2))).Add(wc.Mul(load(pc, 2))).Add(wd.Mul(load(pd, 2))))
		save(s, 3, load(s, 3).Add(wa.Mul(load(pa, 3))).Add(wb.Mul(load(pb, 3))).Add(wc.Mul(load(pc, 3))).Add(wd.Mul(load(pd, 3))))
		sums, a, b, c, d = sums[step:], a[step:], b[step:], c[step:], d[step:]
	}
}

// mixOne adds one row to a strip. Refer to [mixFour].
func mixOne(sums, a []float64, weight float64) {
	w := vec.Broadcast(weight)
	for len(sums) >= step && len(a) >= step {
		s, pa := block(sums), block(a)
		save(s, 0, load(s, 0).Add(w.Mul(load(pa, 0))))
		save(s, 1, load(s, 1).Add(w.Mul(load(pa, 1))))
		save(s, 2, load(s, 2).Add(w.Mul(load(pa, 2))))
		save(s, 3, load(s, 3).Add(w.Mul(load(pa, 3))))
		sums, a = sums[step:], a[step:]
	}
}

// mixSharesVector is the version of [MixShares] with vectors.
//
// It calculates each block with all rows before it continues with the next block. Thus the sums stay in registers. This is faster than
// strips here, because each row has two lists.
func mixSharesVector(sums []float64, from, shares [][]float64, weights []float64) {
	shares, weights = shares[:len(from)], weights[:len(from)]
	i := 0
	for ; i <= len(sums)-step; i += step {
		out := block(sums[i:])
		s0, s1, s2, s3 := load(out, 0), load(out, 1), load(out, 2), load(out, 3)
		for k, row := range from {
			in, share, weight := block(row[i:]), block(shares[k][i:]), vec.Broadcast(weights[k])
			s0 = s0.Add(weight.Mul(load(share, 0)).Mul(load(in, 0)))
			s1 = s1.Add(weight.Mul(load(share, 1)).Mul(load(in, 1)))
			s2 = s2.Add(weight.Mul(load(share, 2)).Mul(load(in, 2)))
			s3 = s3.Add(weight.Mul(load(share, 3)).Mul(load(in, 3)))
		}
		save(out, 0, s0)
		save(out, 1, s1)
		save(out, 2, s2)
		save(out, 3, s3)
	}
	vec.Finish()
	if i < len(sums) {
		mixShares(sums, from, shares, weights, i)
	}
}

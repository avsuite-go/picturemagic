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

// Changed: ported to Go from MagickCore/random.c in ImageMagick 7.1.2-39.

// Package random makes the same random numbers as ImageMagick for the same seed.
package random

import (
	"crypto/sha256"
	"encoding/binary"
	"math/bits"
	"math/rand/v2"
)

// Generator makes random numbers with the algorithm xoshiro256+. Only one goroutine can use a generator at a time.
type Generator [4]uint64

// New makes a [Generator].
//
// Parameters:
//   - seed: the number that selects the sequence, or nil for a random sequence.
func New(seed *uint64) *Generator {
	var g Generator
	if seed == nil {
		for i := range g {
			g[i] = rand.Uint64()
		}
		return &g
	}
	digest := sha256.Sum256(binary.LittleEndian.AppendUint64(nil, *seed))
	for i := range g {
		g[i] = binary.LittleEndian.Uint64(digest[8*i:])
	}
	return &g
}

// Next returns a random number that is not less than 0 and is less than 1.
func (g *Generator) Next() float64 {
	value, shifted := g[0]+g[3], g[1]<<17
	g[2] ^= g[0]
	g[3] ^= g[1]
	g[1] ^= g[2]
	g[0] ^= g[3]
	g[2] ^= shifted
	g[3] = bits.RotateLeft64(g[3], 45)
	return float64(value>>11) / (1 << 53)
}

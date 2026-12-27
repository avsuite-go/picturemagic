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

// Changed: ported to Go from MagickCore/gem.c, random.c and visual-effects.c in ImageMagick 7.1.2-39.

package colors

import (
	"crypto/sha256"
	"encoding/binary"
	"math"
	"math/bits"
	"math/rand/v2"
	"slices"
	"strings"

	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
)

// Noise is a type of random change of the samples.
type Noise uint8

// These are the values of [Noise].
const (
	NoiseUnknown        Noise = iota // The same as UniformNoise.
	GaussianNoise                    // Normal distribution. Bright samples change more.
	ImpulseNoise                     // Some samples become 0 or the maximum value.
	LaplacianNoise                   // Laplace distribution.
	MultiplicativeNoise              // Normal distribution, in proportion to the sample.
	PoissonNoise                     // The noise of a camera that counts light particles.
	RandomNoise                      // The result does not use the sample.
	UniformNoise                     // All changes in a range have the same probability.
)

// noiseNames has the names that ImageMagick uses.
var noiseNames = []string{"Undefined", "Gaussian", "Impulse", "Laplacian", "Multiplicative", "Poisson", "Random", "Uniform"}

// String returns the name that ImageMagick uses.
func (n Noise) String() string { return noiseNames[min(int(n), len(noiseNames)-1)] }

// ParseNoise returns the type of noise with a name. The second result tells if the name is known. The function ignores the case of
// the letters.
func ParseNoise(text string) (Noise, bool) { return find[Noise](noiseNames, text) }

// find returns the constant with a name. The second result tells if the name is known.
//
// Parameters:
//   - names: the names of the constants, from 0.
//   - text: the name. The function ignores the case of the letters.
func find[T ~uint8](names []string, text string) (T, bool) {
	i := slices.IndexFunc(names, func(name string) bool { return strings.EqualFold(name, text) })
	return T(max(i, 0)), i >= 0
}

// NoiseOptions has the settings of [AddNoise] and [RandomThreshold].
type NoiseOptions struct {
	Channels raster.Selection
	Seed     *uint64 // With the same number, the random numbers are always the same. With nil, they are different each time.
}

// AddNoise changes each sample at random.
//
// Parameters:
//   - m: the image. It does not change.
//   - noise: the type of the noise.
//   - strength: the quantity of noise. The usual value is 1.
//   - o: the settings.
func AddNoise(m *raster.Image, noise Noise, strength float64, o NoiseOptions) (*raster.Image, error) {
	return randomize(m, o, func(random *generator, v float64) float64 { return random.noise(v, noise, strength) })
}

// randomize calculates each sample with a function that uses random numbers.
//
// Parameters:
//   - m: the image. It does not change.
//   - o: the settings.
//   - f: the function. It gets the generator and the sample.
func randomize(m *raster.Image, o NoiseOptions, f func(random *generator, v float64) float64) (*raster.Image, error) {
	result, err := copyDirect(m)
	if err != nil {
		return nil, err
	}
	offsets, n := result.Offsets(o.Channels), len(result.Channels())
	rows := func(y, end int) {
		random := newGenerator(o.Seed)
		for ; y < end; y++ {
			for row := result.Row(y); len(row) >= n; row = row[n:] {
				for _, i := range offsets {
					row[i] = float32(store(f(random, float64(row[i]))))
				}
			}
		}
	}
	if o.Seed != nil { // One generator makes all numbers. Thus the result does not change with the number of processors.
		rows(0, result.Height())
	} else {
		parallel.Rows(result.Height(), rows)
	}
	return result, nil
}

// generator makes random numbers with the algorithm xoshiro256+.
type generator [4]uint64

// newGenerator makes a generator.
//
// Parameters:
//   - seed: the number that selects the sequence, or nil for a random sequence.
func newGenerator(seed *uint64) *generator {
	var g generator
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

// next returns a random number that is not less than 0 and is less than 1.
func (g *generator) next() float64 {
	value, shifted := g[0]+g[3], g[1]<<17
	g[2] ^= g[0]
	g[3] ^= g[1]
	g[1] ^= g[2]
	g[0] ^= g[3]
	g[2] ^= shifted
	g[3] = bits.RotateLeft64(g[3], 45)
	return float64(value>>11) / (1 << 53)
}

// noise returns a sample with noise.
//
// Parameters:
//   - v: the sample.
//   - kind, strength: refer to [AddNoise].
func (g *generator) noise(v float64, kind Noise, strength float64) float64 {
	const all = raster.Max
	first := g.next()
	switch kind {
	case GaussianNoise:
		if first <= epsilon {
			first = 1
		}
		angle, size := radians*g.next(), math.Sqrt(-2*math.Log(first))
		return v + float64(math.Sqrt(max(v, 0))*(strength*0.015625)*(size*math.Cos(angle))) +
			float64(all*(strength*0.078125)*(size*math.Sin(angle)))
	case ImpulseNoise:
		switch part := strength * 0.1 / 2; {
		case first < part:
			return 0
		case first >= 1-part:
			return all
		}
		return v
	case LaplacianNoise:
		size, last := all*(strength*0.0390625), 1-first
		switch {
		case first <= epsilon:
			return v - all
		case first <= 0.5:
			return v + float64(size*math.Log(2*first)) + 0.5
		case last <= 0.5*epsilon:
			return v + all
		}
		return v - float64(size*math.Log(2*last)) + 0.5
	case MultiplicativeNoise:
		size := 1.0
		if first > epsilon {
			size = math.Sqrt(-2 * math.Log(first))
		}
		return v + float64(v*(strength*0.5)*size*math.Cos(radians*g.next())/2)
	case PoissonNoise:
		rate := strength * 12.5
		if rate <= epsilon {
			return v
		}
		count := 0
		for limit := math.Exp(-rate * scale * v); first > limit; count++ {
			first *= g.next()
		}
		return all * float64(count) * number.Reciprocal(rate)
	case RandomNoise:
		return all * strength * first
	}
	return v + float64(all*(strength*0.015625)*(first-0.5))
}

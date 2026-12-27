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
	"testing"

	"github.com/avsuite-go/picturemagic/internal/kernel"
)

// TestOver compares all versions of [Over] and [OverSolid]. The samples include the limits and values outside of the range.
func TestOver(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 2))
	special := []float32{0, maximum, -1, maximum + 1, 1e-9, -1e-9, 1e-30, float32(math.Inf(1)), float32(math.NaN()), float32(math.Copysign(0, -1))}
	row := func(n int) []float32 {
		samples := make([]float32, n)
		for i := range samples {
			if samples[i] = random.Float32() * maximum; random.IntN(3) == 0 {
				samples[i] = special[random.IntN(len(special))]
			}
		}
		return samples
	}
	for name, table := range map[string]*kernel.Table[func(canvas, top []float32)]{"Over": Over, "OverSolid": OverSolid} {
		channels := map[string]int{"Over": 4, "OverSolid": 3}[name]
		for level, f := range table.All() {
			t.Run(name+"/"+level.String(), func(t *testing.T) {
				for i := range 2000 {
					pixels := i % 9
					canvas, top := row(pixels*channels), row(pixels*4)
					want, got := append([]float32{}, canvas...), append([]float32{}, canvas...)
					if name == "Over" {
						over(want, top)
					} else {
						overSolid(want, top)
					}
					if f(got, top); !same(wide(got), wide(want)) {
						t.Fatalf("canvas %v, top %v: got %v, want %v", canvas, top, got, want)
					}
				}
			})
		}
	}
}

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

package statistics

import (
	"math/rand/v2"
	"testing"

	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// synthetic returns a color image with random samples.
//
// Parameters:
//   - size: the width and the height.
//   - levels: the number of the different samples.
func synthetic(tb testing.TB, size, levels int) *raster.Image {
	m, err := raster.New(size, size, raster.SRGB)
	if err != nil {
		tb.Fatal(err)
	}
	random := rand.New(rand.NewPCG(1, 2))
	for i := range m.Pix {
		m.Pix[i] = float32(random.IntN(levels) * (raster.Max / (levels - 1)))
	}
	return m
}

// TestHull examines shapes with few pixels, and a shape with all pixels.
func TestHull(t *testing.T) {
	for name, c := range map[string]struct {
		inside  func(x, y int) bool
		corners int
		box     bool
	}{
		"nothing": {func(int, int) bool { return false }, 0, false},
		"pixel":   {func(x, y int) bool { return x == 1 && y == 2 }, 1, false},
		"line":    {func(x, y int) bool { return x == y }, 3, true},
		"all":     {func(int, int) bool { return true }, 5, true},
	} {
		hull := Hull(4, 4, c.inside)
		if box := SmallestBox(hull, 32); len(hull) != c.corners || (box != nil) != c.box {
			t.Errorf("%s: the shape is %v, and the rectangle is %v", name, hull, box)
		}
	}
}

// TestFeaturesSize examines distances that are too large for the image.
func TestFeaturesSize(t *testing.T) {
	m := synthetic(t, 3, 2)
	for distance, want := range map[int]bool{-1: false, 0: true, 2: true, 3: false} {
		if list, err := FeaturesOf(m, []int{0}, distance, transform.VirtualEdge); (list != nil) != want || err != nil {
			t.Errorf("the distance %d gives %v, %v", distance, list, err)
		}
	}
}

// BenchmarkVision measures the description of an image with one million pixels.
func BenchmarkVision(b *testing.B) {
	m := synthetic(b, 1000, 256)
	b.Run("shapes", func(b *testing.B) {
		for b.Loop() {
			Ellipses(m, []int{0, 1, 2})
		}
	})
	b.Run("features", func(b *testing.B) {
		for b.Loop() {
			FeaturesOf(m, []int{0, 1, 2}, 1, transform.VirtualEdge)
		}
	})
	b.Run("hull", func(b *testing.B) {
		for b.Loop() {
			SmallestBox(Hull(1000, 1000, func(x, y int) bool { return (x-500)*(x-500)+(y-500)*(y-500) < 160000 }), 2e6)
		}
	})
}

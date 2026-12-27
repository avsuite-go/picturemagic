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
	"math"
	"testing"

	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// stripes returns an image with one black column and one white column.
func stripes(t *testing.T) *raster.Image {
	t.Helper()
	m, err := raster.New(2, 2, raster.GRAY)
	if err != nil {
		t.Fatal(err)
	}
	copy(m.Pix, []float32{0, raster.Max, 0, raster.Max})
	return m
}

// TestFeatures examines two directions in a simple pattern. The tests of the program picmagic compare more images with the C program.
func TestFeatures(t *testing.T) {
	list, err := FeaturesOf(stripes(t), 1, transform.VirtualTile)
	if err != nil {
		t.Fatal(err)
	}
	// The neighbors outside of the image are in the number of the pairs, but not in the divisor. Thus the sum of all parts is 2.
	for feature, want := range map[Feature][2]float64{AngularSecondMoment: {2, 2}, TextureContrast: {2, 0},
		InverseDifferenceMoment: {1, 2}, TextureEntropy: {0, 0}} {
		if got := list[0][feature]; got[0] != want[0] || got[1] != want[1] {
			t.Errorf("%v is %v, not %v", feature, got, want)
		}
	}
	if !math.IsNaN(list[0][MaximumCorrelation][0]) {
		t.Error("the last feature is a number")
	}
	if list, err := FeaturesOf(stripes(t), 2, 0); list != nil || err != nil {
		t.Errorf("a large distance gives %v, %v", list, err)
	}
}

// TestMoments examines the ellipse of a white rectangle.
func TestMoments(t *testing.T) {
	m := reftest.Noise(t, 5, 3, raster.SRGB)
	m.Map(0, func(float32) float32 { return raster.Max })
	one := MomentsOf(m, 1)
	mean := MeanMoments([]Moments{one, one, one})
	for _, moments := range []Moments{one, mean} {
		x, y := moments.Center()
		e := moments.Ellipse()
		for name, pair := range map[string][2]float64{"x": {x, 2}, "y": {y, 1}, "major": {e.Major, math.Sqrt(8)},
			"minor": {e.Minor, math.Sqrt(8.0 / 3)}, "angle": {e.Angle, 0}, "eccentricity": {e.Eccentricity, math.Sqrt(2.0 / 3)}} {
			if math.Abs(pair[0]-pair[1]) > 1e-12 {
				t.Errorf("%s is %v, not %v", name, pair[0], pair[1])
			}
		}
	}
}

// BenchmarkFeatures measures images with few levels and with many levels.
func BenchmarkFeatures(b *testing.B) {
	for name, depth := range map[string]int{"8 bits": 8, "16 bits": 16} {
		m := reftest.Noise(b, 1000, 1000, raster.SRGB)
		limit := raster.DepthMax(depth)
		m.Map(0, func(v float32) float32 { return raster.FromRange(raster.ToRange(v, limit), limit) })
		b.Run(name, func(b *testing.B) {
			for b.Loop() {
				if _, err := FeaturesOf(m, 1, transform.VirtualEdge); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

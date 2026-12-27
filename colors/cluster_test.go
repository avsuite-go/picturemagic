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

package colors

import (
	"fmt"
	"testing"

	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
)

// TestCluster compares the operation with the C program.
func TestCluster(t *testing.T) {
	magick := reftest.Find(t)
	images := levelImages(t)
	delete(images, "lab")
	images["hue"] = scene(t, 31, 22, raster.HSL)
	red, blue := Spec{Color: raster.Color{Red: raster.Max, Alpha: raster.Max}, Depth: 8}, Spec{Color: raster.Color{Blue: raster.Max, Alpha: raster.Max}, Depth: 8}
	for name, m := range images {
		for text, o := range map[string]ClusterOptions{
			"5":     {Colors: 5, Iterations: 300, Tolerance: 0.0001},
			"16x3":  {Colors: 16, Iterations: 3, Tolerance: 0.0001},
			"9x4+2": {Colors: 9, Iterations: 4, Tolerance: 2},
			"2x7":   {Colors: 2, Iterations: 7, Tolerance: 0.0001, Seeds: []Spec{red, blue}},
		} {
			t.Run(fmt.Sprint(name, " ", text), func(t *testing.T) {
				t.Parallel()
				args := []string{"-limit", "thread", "1", "-kmeans", text}
				if o.Seeds != nil {
					args = append([]string{"-define", "kmeans:seed-colors=red;blue"}, args...)
				}
				got, err := Cluster(m, o)
				if err != nil {
					t.Fatal(err)
				}
				compare(t, got, magick.Convert(t, m, args...), 1e-6)
			})
		}
	}
}

// BenchmarkCluster measures the operation with a color image.
func BenchmarkCluster(b *testing.B) {
	m := reftest.Noise(b, 1920, 1080, raster.SRGB)
	for _, count := range []int{8, 64} {
		b.Run(fmt.Sprint(count), func(b *testing.B) {
			for b.Loop() {
				if _, err := Cluster(m, ClusterOptions{Colors: count, Iterations: 10}); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

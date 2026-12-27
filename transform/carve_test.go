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

package transform

import (
	"slices"
	"testing"

	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
)

// TestCarve makes sure that an image with two areas of one color keeps its detailed part.
func TestCarve(t *testing.T) {
	const width, height = 40, 30
	m, err := raster.New(width, height, raster.SRGB, raster.Alpha)
	if err != nil {
		t.Fatal(err)
	}
	noise := reftest.Noise(t, 8, 8, raster.SRGB, raster.Alpha)
	put := func(m *raster.Image, left, top int) {
		for y := range 8 {
			copy(m.Row(top + y)[left*4:], noise.Row(y))
		}
	}
	for i := range m.Pix {
		m.Pix[i] = raster.Max
	}
	put(m, 20, 12)
	for _, size := range [][2]int{{25, 30}, {40, 15}, {22, 18}, {100, 30}, {45, 70}, {30, 45}, {40, 30}} {
		for _, o := range []CarveOptions{{Step: 1}, {}, {Step: 3, Rigidity: 0.1}} {
			got, err := Carve(m, size[0], size[1], o)
			if err != nil || got.Width() != size[0] || got.Height() != size[1] {
				t.Fatalf("%v %+v: %v", size, o, err)
			}
			if !contains(got, noise) {
				t.Errorf("%v %+v: the detailed part is not there", size, o)
			}
		}
	}
	if _, err := Carve(m, 0, 3, CarveOptions{}); err == nil {
		t.Error("the width 0 gives no error")
	}
}

// contains tells if a small image is at some position of a large image.
func contains(m, small *raster.Image) bool {
	n := len(m.Channels())
	for top := range m.Height() - small.Height() + 1 {
		for left := range m.Width() - small.Width() + 1 {
			equal := true
			for y := 0; equal && y < small.Height(); y++ {
				equal = slices.Equal(m.Row(top + y)[left*n:][:small.Width()*n], small.Row(y))
			}
			if equal {
				return true
			}
		}
	}
	return false
}

// TestCarverUpdate makes sure that the costs after each seam are the same as those of a full calculation.
func TestCarverUpdate(t *testing.T) {
	for _, o := range []CarveOptions{{}, {Step: 1}, {Step: 2, Rigidity: 0.05}, {Step: 5}} {
		c := newCarver(reftest.Noise(t, 50, 40, raster.SRGB), o)
		for range 45 {
			c.remove(1)
			for y := range c.height {
				if first, last := c.update(y, 0, c.width); first < last {
					t.Fatalf("%+v: the costs from %d to %d in row %d are incorrect at the width %d", o, first, last, y, c.width)
				}
			}
		}
	}
}

// BenchmarkCarve removes and adds seams.
func BenchmarkCarve(b *testing.B) {
	m, err := Resize(reftest.Noise(b, 60, 40, raster.SRGB), 1920, 1080, FilterOptions{})
	if err != nil {
		b.Fatal(err)
	}
	for _, c := range []struct {
		name          string
		width, height int
		o             CarveOptions
	}{{"Smaller", 1720, 1080, CarveOptions{Step: 1}}, {"Larger", 2120, 1080, CarveOptions{Step: 1}}, {"Rows", 1920, 880, CarveOptions{Step: 1}},
		{"Step5", 1720, 1080, CarveOptions{Step: 5}}} {
		b.Run(c.name, func(b *testing.B) {
			for b.Loop() {
				if _, err := Carve(m, c.width, c.height, c.o); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

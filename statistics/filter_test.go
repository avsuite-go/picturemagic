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
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// sizes has the sizes of the rectangles for the tests.
var sizes = [][2]int{{3, 3}, {1, 1}, {4, 2}, {5, 1}, {0, 7}, {40, 30}}

// TestFilter compares all values with the C program.
func TestFilter(t *testing.T) {
	program := reftest.Find(t)
	images := reftest.Kinds(t, 31, 17)
	images["ink"] = reftest.Noise(t, 9, 8, raster.CMYK, raster.Alpha)
	images["one pixel"] = reftest.Noise(t, 1, 1, raster.SRGB)
	few := reftest.Noise(t, 23, 19, raster.SRGB, raster.Alpha)
	few.Map(0, func(v float32) float32 { return raster.FromRange(raster.ToRange(v, 7), 7) })
	images["few values"] = few
	for name, m := range images {
		m.Background = raster.Color{Red: 0x1010, Green: 0x2020, Blue: 0x3030, Alpha: raster.Max}
		for kind := Contrast; kind <= StandardDeviation; kind++ {
			check := func(width, height int, channels string, virtual transform.VirtualPixel) {
				t.Run(fmt.Sprintf("%s/%v %dx%d %s %v", name, kind, width, height, channels, virtual), func(t *testing.T) {
					t.Parallel()
					selection, _ := raster.ParseSelection(channels)
					got, err := Filter(m, kind, width, height, FilterOptions{Channels: selection, Virtual: virtual})
					if err != nil {
						t.Fatal(err)
					}
					want := program.Convert(t, m, "-background", "#102030", "-virtual-pixel", virtual.String(), "-channel", channels,
						"-statistic", kind.String(), fmt.Sprintf("%dx%d", width, height), "+channel")
					reftest.SamePixels(t, got, want, 0)
				})
			}
			for _, size := range sizes {
				check(size[0], size[1], "default", transform.VirtualEdge)
			}
			check(5, 3, "GA", transform.VirtualMirror)
			if len(m.Space.Channels()) > 1 { // Refer to TestFilterChannels for the methods that add channels.
				check(3, 3, "default", transform.VirtualBackground)
			}
		}
	}
}

// TestFilterChannels examines a method for the positions outside that adds an alpha channel.
func TestFilterChannels(t *testing.T) {
	m := reftest.Noise(t, 4, 3, raster.SRGB)
	got, err := Filter(m, Minimum, 3, 1, FilterOptions{Virtual: transform.VirtualTransparent})
	if err != nil {
		t.Fatal(err)
	}
	if alpha := got.Offset(raster.Alpha); alpha < 0 || got.Pix[alpha] != 0 || got.Pix[alpha+4] != raster.Max {
		t.Errorf("the channels are %v, the samples are %v", got.Channels(), got.Pix)
	}
}

// TestOrder compares the fast search with a sort.
func TestOrder(t *testing.T) {
	random, o := rand.New(rand.NewPCG(1, 2)), new(order)
	var all []uint16
	for i := range 3000 {
		if v := uint16(random.IntN(40) * 1677); i < 50 || i%2 == 0 {
			all = append(all, v)
			o.add(v)
		} else {
			o.remove(all[0])
			all = all[1:]
		}
		sorted, counts := slices.Sorted(slices.Values(all)), map[uint16]int{}
		most := sorted[0]
		for _, v := range sorted {
			counts[v]++
		}
		for _, v := range sorted {
			if counts[v] > counts[most] {
				most = v
			}
		}
		if got := o.median(len(all)); got != sorted[len(all)/2] {
			t.Fatalf("the median is %d, not %d", got, sorted[len(all)/2])
		}
		if got := o.mode(len(all)); got != most {
			t.Fatalf("the most frequent value is %d, not %d", got, most)
		}
	}
}

// BenchmarkFilter measures the values with a color image and three sizes.
func BenchmarkFilter(b *testing.B) {
	m := reftest.Noise(b, 1920, 1080, raster.SRGB)
	for _, kind := range []Kind{Mean, StandardDeviation, Maximum, Median, Mode, NonPeak} {
		for _, size := range []int{3, 9, 25} {
			b.Run(fmt.Sprintf("%v %d", kind, size), func(b *testing.B) {
				for b.Loop() {
					if _, err := Filter(m, kind, size, size, FilterOptions{}); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}

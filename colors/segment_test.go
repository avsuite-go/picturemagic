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
	"math/rand/v2"
	"testing"

	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
)

// groups returns an image with several groups of colors.
//
// Parameters:
//   - width, height: the size of the image.
//   - count: the number of groups.
//   - spread: the standard deviation of the colors in a group.
//   - more: the channels that are not colors.
func groups(t testing.TB, width, height, count int, spread float64, more ...raster.Channel) *raster.Image {
	t.Helper()
	m := reftest.Noise(t, width, height, raster.SRGB, more...)
	numbers := rand.New(rand.NewPCG(uint64(count), 4))
	centers := make([][3]float64, count)
	for i := range centers {
		centers[i] = [3]float64{numbers.Float64(), numbers.Float64(), numbers.Float64()}
	}
	n := len(m.Channels())
	for p := m.Pix; len(p) >= n; p = p[n:] {
		for i, v := range centers[numbers.IntN(count)] {
			p[i] = float32(min(max(v*raster.Max+numbers.NormFloat64()*spread, 0), raster.Max))
		}
	}
	return m
}

// TestSegment compares the groups of colors with the C program.
func TestSegment(t *testing.T) {
	magick := reftest.Find(t)
	images := reftest.Kinds(t, 60, 50)
	for _, count := range []int{1, 2, 3, 5, 9} {
		images[fmt.Sprint(count, " groups")] = groups(t, 60, 50, count, 1500)
		images[fmt.Sprint(count, " wide groups")] = groups(t, 80, 70, count, 5000, raster.Alpha)
	}
	images["one color"] = groups(t, 5, 5, 1, 0)
	images["ink"] = reftest.Noise(t, 20, 30, raster.CMYK)
	for name, m := range images {
		for _, v := range [][2]float64{{1, 1.5}, {0, 0}, {5, 0.3}, {90, 1}, {0.1, 5}, {1, 1000}} {
			t.Run(fmt.Sprint(name, v), func(t *testing.T) {
				t.Parallel()
				got, err := Segment(m, SegmentOptions{Smallest: v[0], Smooth: v[1]})
				option := fmt.Sprintf("%vx%v", v[0], v[1])
				if err != nil {
					if _, other := magick.TryEncode(m, "MIFF", "-segment", option); other == nil {
						t.Fatal(err)
					}
					return
				}
				reftest.SamePixels(t, got, magick.Convert(t, m, "-segment", option), 0)
			})
		}
	}
}

// BenchmarkSegment measures the operation with a color image.
func BenchmarkSegment(b *testing.B) {
	m := groups(b, 1920, 1080, 6, 3000)
	for b.Loop() {
		if _, err := Segment(m, SegmentOptions{Smallest: 1, Smooth: 1.5}); err != nil {
			b.Fatal(err)
		}
	}
}

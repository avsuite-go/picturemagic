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

package adaptive

import (
	"fmt"
	"testing"

	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// TestThreshold compares black and white images with the C program.
func TestThreshold(t *testing.T) {
	magick := reftest.Find(t)
	images := reftest.Kinds(t, 23, 18)
	images["ink"] = reftest.Noise(t, 20, 30, raster.CMYK, raster.Alpha)
	images["flat"] = reftest.Noise(t, 1, 1, raster.SRGB)
	for name, m := range images {
		for _, o := range []ThresholdOptions{
			{Width: 3, Height: 3}, {Width: 10, Height: 4, Offset: 2000}, {Width: 40, Height: 40, Offset: -500, Virtual: transform.VirtualTile},
			{Width: 1, Height: 1}, {Width: 0, Height: 4}, {Width: 5, Height: 2, Channels: raster.Select(raster.Green)},
		} {
			t.Run(fmt.Sprint(name, " ", o), func(t *testing.T) {
				got, err := Threshold(m, o)
				if err != nil {
					t.Fatal(err)
				}
				channels := "default"
				if o.Channels != 0 {
					channels = "G"
				}
				want := magick.Apply(t, m, "-channel", channels, "-virtual-pixel", o.Virtual.String(), "-lat", fmt.Sprintf("%dx%d%+g", o.Width, o.Height, o.Offset))
				reftest.Same(t, []*raster.Image{got}, want, 0)
			})
		}
	}
	if _, err := Threshold(images["flat"], ThresholdOptions{Width: 1 << 30, Height: 1}); err == nil {
		t.Error("a very large area gives no error")
	}
}

// BenchmarkThreshold measures the operation with a color image.
func BenchmarkThreshold(b *testing.B) {
	m := reftest.Noise(b, 1920, 1080, raster.SRGB)
	for b.Loop() {
		if _, err := Threshold(m, ThresholdOptions{Width: 15, Height: 15}); err != nil {
			b.Fatal(err)
		}
	}
}

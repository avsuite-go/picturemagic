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

package effects

import (
	"fmt"
	"testing"

	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
)

// drawing returns an image with few colors. The methods of [Magnify] examine which pixels are equal.
func drawing(t testing.TB, width, height int, space raster.Colorspace, more ...raster.Channel) *raster.Image {
	t.Helper()
	m := reftest.Noise(t, width, height, space, more...)
	n := len(m.Channels())
	for i := 0; i < len(m.Pix); i += n {
		level := float32(int(m.Pix[i] / raster.Max * 2.99))
		for j := range n {
			m.Pix[i+j] = 20000*level + float32(3000*j)
		}
	}
	return m
}

// TestMagnify compares all methods with the C program.
func TestMagnify(t *testing.T) {
	magick := reftest.Find(t)
	images := map[string]*raster.Image{
		"color": drawing(t, 60, 50, raster.SRGB), "gray": drawing(t, 60, 50, raster.GRAY), "alpha": drawing(t, 60, 50, raster.SRGB, raster.Alpha),
		"CMYK": drawing(t, 20, 20, raster.CMYK), "small": drawing(t, 1, 1, raster.SRGB), "noise": reftest.Noise(t, 20, 20, raster.SRGB),
	}
	for name, m := range images {
		for _, method := range Magnifiers() {
			t.Run(name+"/"+method.Name, func(t *testing.T) {
				t.Parallel()
				got, err := Magnify(m, method, Options{})
				if err != nil {
					t.Fatal(err)
				}
				reftest.SamePixels(t, got, magick.Convert(t, m, "-define", "magnify:method="+method.Name, "-magnify"), 1e-6)
			})
		}
	}
}

// TestMorph compares the images between two images with the C program.
func TestMorph(t *testing.T) {
	magick := reftest.Find(t)
	images := reftest.Kinds(t, 20, 14)
	images["large"] = reftest.Noise(t, 31, 25, raster.SRGB)
	for first, from := range images {
		for second, to := range images {
			for _, count := range []int{0, 1, 3} {
				for _, channels := range []raster.Selection{0, raster.Select(raster.Green, raster.Alpha)} {
					t.Run(fmt.Sprintf("%s/%s/%d/%d", first, second, count, channels), func(t *testing.T) {
						t.Parallel()
						o, args := Options{Channels: channels}, []string{"-morph", fmt.Sprint(count), "+channel"}
						if channels != 0 {
							args = append([]string{"-channel", "GA"}, args...)
						}
						list, err := Morph(Frame{from, o}, Frame{to, o}, count)
						if err != nil {
							t.Fatal(err)
						}
						got := append(append([]*raster.Image{from}, list...), to)
						reftest.Same(t, got, magick.ApplyList(t, []*raster.Image{from, to}, args...), 1e-6)
					})
				}
			}
		}
	}
}

// BenchmarkMagnify measures the methods with a drawing.
func BenchmarkMagnify(b *testing.B) {
	m := drawing(b, 960, 540, raster.SRGB)
	for _, method := range Magnifiers() {
		b.Run(method.Name, func(b *testing.B) {
			for b.Loop() {
				if _, err := Magnify(m, method, Options{}); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

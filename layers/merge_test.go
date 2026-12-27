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

package layers

import (
	"fmt"
	"testing"

	"github.com/avsuite-go/picturemagic/composite"
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
)

// stack returns three images with different positions.
//
// Parameters:
//   - width, height: the size of the first image.
//   - space: the color space.
//   - more: other channels, such as alpha.
func stack(t testing.TB, width, height int, space raster.Colorspace, more ...raster.Channel) []*raster.Image {
	t.Helper()
	var images []*raster.Image
	for i, page := range []raster.Page{{X: 2, Y: 1}, {X: -3, Y: 5}, {X: 6, Y: -2}} {
		m := reftest.Noise(t, width-i, height+i, space, more...)
		m.Page = page
		images = append(images, m)
	}
	return images
}

// TestMerge compares all sizes of the canvas for images with and without alpha.
func TestMerge(t *testing.T) {
	program := reftest.Find(t)
	for _, space := range []raster.Colorspace{raster.SRGB, raster.GRAY, raster.CMYK} {
		for _, more := range [][]raster.Channel{nil, {raster.Alpha}} {
			images := stack(t, 17, 13, space, more...)
			var list []Layer
			for i, m := range images {
				m.Background = raster.Color{Red: raster.Max, Green: raster.Max, Blue: raster.Max, Alpha: raster.Max}
				if i == 0 {
					m.Page.Width, m.Page.Height = 20, 11
				}
				list = append(list, Layer{Image: m, Method: composite.Multiply})
			}
			for bounds, name := range []string{AllLayers: "merge", FirstPage: "flatten", WidePage: "mosaic"} {
				t.Run(fmt.Sprint(name, space, more), func(t *testing.T) {
					got, err := Merge(list, Bounds(bounds), composite.Options{})
					if err != nil {
						t.Fatal(err)
					}
					want := program.ApplyList(t, images, "-background", "white", "-compose", "multiply", "-layers", name)
					reftest.Same(t, []*raster.Image{got}, want, 0)
				})
			}
		}
	}
}

// BenchmarkMerge puts three images with 1920×1080 pixels on a canvas.
func BenchmarkMerge(b *testing.B) {
	var list []Layer
	for _, m := range stack(b, 1920, 1080, raster.SRGB, raster.Alpha) {
		list = append(list, Layer{Image: m, Method: composite.Over})
	}
	for b.Loop() {
		if _, err := Merge(list, AllLayers, composite.Options{}); err != nil {
			b.Fatal(err)
		}
	}
}

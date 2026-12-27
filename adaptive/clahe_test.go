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

// TestContrast compares the operation with the C program.
func TestContrast(t *testing.T) {
	magick := reftest.Find(t)
	images := reftest.Kinds(t, 41, 34)
	images["ink"] = reftest.Noise(t, 20, 30, raster.CMYK)
	images["small"] = reftest.Noise(t, 1, 1, raster.SRGB)
	for name, m := range images {
		for text, o := range map[string]ContrastOptions{
			"8x8+0+3":        {Width: 8, Height: 8, Limit: 3},
			"7x5+20+1.5":     {Width: 7, Height: 5, Bins: 20, Limit: 1.5},
			"50x60+300+40":   {Width: 50, Height: 60, Bins: 300, Limit: 40},
			"9x9+1+1":        {Width: 9, Height: 9, Bins: 1, Limit: 1},
			"3x1+7+2":        {Width: 3, Height: 1, Bins: 7, Limit: 2, Virtual: transform.VirtualTile},
			"41x34+64+0.001": {Width: 41, Height: 34, Bins: 64, Limit: 0.001},
			"10x10+128+2":    {Width: 10, Height: 10, Bins: 128, Limit: 2, Virtual: transform.VirtualMirror},
		} {
			t.Run(fmt.Sprint(name, " ", text), func(t *testing.T) {
				t.Parallel()
				got, err := Contrast(m, o)
				if err != nil {
					t.Fatal(err)
				}
				want := magick.Apply(t, m, "-virtual-pixel", o.Virtual.String(), "-clahe", text+"!")
				reftest.Same(t, []*raster.Image{got}, want, 1e-6)
			})
		}
	}
}

// TestContrastSize checks that very large tiles give an error.
func TestContrastSize(t *testing.T) {
	if _, err := Contrast(reftest.Noise(t, 3, 3, raster.SRGB), ContrastOptions{Width: 1 << 30, Height: 1 << 30, Limit: 2}); err == nil {
		t.Error("no error")
	}
}

// BenchmarkContrast measures the operation with a color image.
func BenchmarkContrast(b *testing.B) {
	m := reftest.Noise(b, 1920, 1080, raster.SRGB)
	for b.Loop() {
		if _, err := Contrast(m, ContrastOptions{Limit: 3}); err != nil {
			b.Fatal(err)
		}
	}
}

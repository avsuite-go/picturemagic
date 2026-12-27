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
	"slices"
	"testing"

	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
)

// levelImages returns the images for the tests in this file.
func levelImages(t testing.TB) map[string]*raster.Image {
	images := map[string]*raster.Image{
		"color": scene(t, 61, 47, raster.SRGB), "alpha": scene(t, 61, 47, raster.SRGB, raster.Alpha),
		"gray": scene(t, 61, 47, raster.GRAY), "gray alpha": scene(t, 61, 47, raster.GRAY, raster.Alpha),
		"cmyk": scene(t, 40, 40, raster.CMYK), "linear": scene(t, 40, 40, raster.RGB), "lab": scene(t, 40, 40, raster.Lab),
		"noise": sample(t, 64, 64, raster.SRGB, raster.Alpha), "one": scene(t, 1, 1, raster.SRGB),
	}
	flat := scene(t, 9, 9, raster.SRGB)
	for i := range flat.Pix {
		flat.Pix[i] = 1000
	}
	images["flat"] = flat
	return images
}

// TestLevels compares the functions for the brightness, the depth and the type with the C program.
func TestLevels(t *testing.T) {
	magick := reftest.Find(t)
	type image = raster.Image
	type test struct {
		args []string
		work func(m *image) (*image, error)
	}
	tests := []test{
		{[]string{"-normalize"}, Normalize},
		{[]string{"-contrast-stretch", "50x100"}, func(m *image) (*image, error) {
			return Stretch(m, 50, float64(m.Width()*m.Height())-100)
		}},
		{[]string{"-threshold", "40%"}, func(m *image) (*image, error) { return Threshold(m, 0.4*(raster.Max+1)) }},
		{[]string{"-dither", "FloydSteinberg", "-depth", "3"},
			func(m *image) (*image, error) { return SetDepth(m, 3, FloydSteinberg) }},
	}
	for _, depth := range []int{1, 3, 8, 12, 16} {
		tests = append(tests, test{[]string{"-depth", fmt.Sprint(depth)},
			func(m *image) (*image, error) { return SetDepth(m, depth, Riemersma) }})
	}
	for kind := raster.Bilevel; kind <= raster.Optimize; kind++ {
		tests = append(tests, test{[]string{"-type", kind.String()},
			func(m *image) (*image, error) { return SetType(m, kind, Riemersma) }})
	}
	for name, m := range levelImages(t) {
		for _, test := range tests {
			t.Run(fmt.Sprintf("%s%v", name, test.args), func(t *testing.T) {
				t.Parallel()
				got, err := test.work(m)
				if err != nil {
					t.Fatal(err)
				}
				tolerance := 0.0
				if name == "lab" {
					tolerance = 1e-6
				}
				compare(t, got, magick.Convert(t, m, test.args...), tolerance)
			})
		}
	}
}

// TestSetTypeChannels examines the channels and the type of the results.
func TestSetTypeChannels(t *testing.T) {
	m := scene(t, 20, 20, raster.SRGB)
	tests := map[raster.Type][]raster.Channel{
		raster.Bilevel:              {raster.Gray, raster.Index},
		raster.GrayscaleAlpha:       {raster.Gray, raster.Alpha},
		raster.Paletted:             {raster.Red, raster.Green, raster.Blue, raster.Index},
		raster.PalettedBilevelAlpha: {raster.Red, raster.Green, raster.Blue, raster.Alpha, raster.Index},
		raster.ColorSeparationAlpha: {raster.Red, raster.Green, raster.Blue, raster.Black, raster.Alpha},
	}
	for kind, want := range tests {
		got, err := SetType(m, kind, Riemersma)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got.Channels(), want) || got.Type != kind {
			t.Errorf("%v: the channels are %v, and the type is %v", kind, got.Channels(), got.Type)
		}
	}
	if m.Type != raster.TypeUnknown {
		t.Error("the function changed its parameter")
	}
}

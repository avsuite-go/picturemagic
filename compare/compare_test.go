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

package compare

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/avsuite-go/picturemagic/composite"
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// pairs returns pairs of images with different sizes and channels.
func pairs(t *testing.T) map[string][2]*raster.Image {
	kinds := reftest.Kinds(t, 13, 9)
	near := reftest.Noise(t, 17, 8, raster.SRGB, raster.Alpha)
	return map[string][2]*raster.Image{
		"color":       {kinds["color"], reftest.Noise(t, 11, 12, raster.SRGB)},
		"alpha":       {kinds["color alpha"], near},
		"one alpha":   {kinds["color"], near},
		"gray":        {kinds["gray"], reftest.Noise(t, 11, 12, raster.GRAY)},
		"gray first":  {kinds["gray"], kinds["color"]},
		"gray second": {kinds["color alpha"], kinds["gray alpha"]},
		"ink":         {reftest.Noise(t, 13, 9, raster.CMYK), reftest.Noise(t, 6, 7, raster.CMYK, raster.Alpha)},
	}
}

// TestMeasure compares the distances of two images with those of the C program.
func TestMeasure(t *testing.T) {
	program := reftest.Find(t)
	for name, m := range pairs(t) {
		files := [2]string{reftest.File(t, m[0]), reftest.File(t, m[1])}
		for metric := Undefined + 1; int(metric) < len(metrics); metric++ {
			for _, set := range []struct {
				channels, fuzz string
				extend         bool
			}{{"default", "0", false}, {"RA", "20%", false}, {"G", "0", false}, {"default", "9%", true}} {
				t.Run(fmt.Sprintf("%s/%v/%v", name, metric, set), func(t *testing.T) {
					t.Parallel()
					text := program.Run(t, nil, files[0], files[1], "-precision", "17", "-metric", metric.String(), "-channel", set.channels,
						"-fuzz", set.fuzz, "-virtual-pixel", "tile", "-define", fmt.Sprintf("compare:virtual-pixels=%v", set.extend),
						"-compare", "-format", "%[distortion]", "info:")
					want, err := strconv.ParseFloat(string(text), 64)
					if err != nil {
						t.Fatal(err)
					}
					selection, _ := raster.ParseSelection(set.channels)
					percent, _ := strconv.ParseFloat(strings.TrimSuffix(set.fuzz, "%"), 64)
					side := func(m *raster.Image) Side {
						return Side{Image: m, Channels: selection, Virtual: transform.VirtualTile, Fuzz: percent * raster.Max / 100}
					}
					r, err := Measure(side(m[0]), side(m[1]), metric, Options{Extend: set.extend})
					if err != nil {
						t.Fatal(err)
					}
					if math.Abs(r.Overall-want) > 1e-10*max(1, math.Abs(want)) {
						t.Fatalf("got %v, want %v", r.Overall, want)
					}
					if len(r.Values) != len(r.Channels) || len(r.Values) == 1 && math.Abs(r.Values[0]-r.Overall) > 1e-15 {
						t.Fatalf("the values %v of the channels %v do not agree with %v", r.Values, r.Channels, r.Overall)
					}
				})
			}
		}
	}
}

// TestHighlight compares the image of the differences with that of the C program.
func TestHighlight(t *testing.T) {
	program := reftest.Find(t)
	const fuzz = 0.3
	for name, m := range pairs(t) {
		for _, extend := range []bool{false, true} {
			for _, style := range []Style{
				{Different: Red, Equal: White, Method: composite.Over},
				{Different: raster.Color{Red: 1000, Green: 2000, Blue: 3000, Alpha: raster.Max}, Equal: White, Method: composite.Over},
				{Different: Red, Equal: White, Method: composite.Multiply},
			} {
				t.Run(fmt.Sprintf("%s/%v/%v/%v", name, extend, style.Different.Red, style.Method), func(t *testing.T) {
					side := func(m *raster.Image) Side {
						return Side{Image: m, Virtual: transform.VirtualTile, Fuzz: fuzz * raster.Max}
					}
					m[0].Background = raster.Color{Red: 257 * 50, Green: 257 * 100, Blue: 257 * 150, Alpha: raster.Max}
					style.Compose.NoClamp = true
					got, err := Highlight(side(m[0]), side(m[1]), style, Options{Extend: extend})
					if err != nil {
						t.Fatal(err)
					}
					color := style.Different
					args := []string{"-fuzz", "30%", "-virtual-pixel", "tile", "-background", "rgb(50,100,150)", "-compose", style.Method.String(),
						"-define", fmt.Sprintf("compare:virtual-pixels=%v", extend), "-compare"}
					if color != Red {
						args = append([]string{"-highlight-color", "#03E807D00BB8"}, args...)
					}
					reftest.SamePixels(t, got, program.ApplyList(t, m[:], args...)[0], 1e-6)
				})
			}
		}
	}
}

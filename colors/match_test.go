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
	"math"
	"testing"

	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
)

// matchTests returns the operations of match.go, palette.go and pattern.go, with the arguments for the C program.
func matchTests(t *testing.T) map[string]operation {
	seed := uint64(7)
	work := map[string]operation{
		"sort": {[]string{"-sort-pixels"}, func(m *raster.Image, _ raster.Selection) (*raster.Image, error) { return SortRows(m), nil }},
	}
	for _, p := range Patterns() {
		work["pattern "+p.Name] = operation{[]string{"-ordered-dither", p.Name + ",6,3,4,1"},
			func(m *raster.Image, s raster.Selection) (*raster.Image, error) {
				return OrderedDither(m, p, []float64{3, 4, 1}, 6, s)
			}}
	}
	for _, r := range [][2]float64{{0, 100}, {20, 70}, {50, 50}, {80, 10}} {
		work[fmt.Sprint("random ", r)] = operation{
			[]string{"-limit", "thread", "1", "-seed", "7", "-random-threshold", fmt.Sprintf("%vx%v%%", r[0], r[1])},
			func(m *raster.Image, s raster.Selection) (*raster.Image, error) {
				return RandomThreshold(m, r[0]*(0.01*raster.Max), r[1]*(0.01*raster.Max), NoiseOptions{Channels: s, Seed: &seed})
			}}
	}
	for _, target := range []string{"gray40", "#6070a0", "#60408080", "none", "cmyk(10%,20%,30%,40%)", "hsl(200,50%,40%)"} {
		find, err := Parse(target)
		if err != nil {
			t.Fatal(err)
		}
		for sign, opposite := range map[string]bool{"-": false, "+": true} {
			o := MatchOptions{Fuzz: 0.3 * raster.Max, Opposite: opposite}
			work[sign+"transparent "+target] = operation{[]string{"-fuzz", "19660.5", sign + "transparent", target},
				func(m *raster.Image, _ raster.Selection) (*raster.Image, error) { return Hide(m, find.Color, o) }}
			for _, name := range []string{"red", "#11223344", "gray20", "cmyk(10%,20%,30%,40%)", "hsl(200,50%,40%)"} {
				color, err := Parse(name)
				if err != nil {
					t.Fatal(err)
				}
				work[sign+"opaque "+target+name] = operation{[]string{"-fuzz", "19660.5", "-fill", name, sign + "opaque", target},
					func(m *raster.Image, s raster.Selection) (*raster.Image, error) {
						o.Channels = s
						return Replace(m, find, color, o)
					}}
			}
		}
	}
	for _, r := range [][2]string{{"black", "gray50"}, {"#203040", "#c0d0a0"}, {"white", "black"}} {
		first, _ := Parse(r[0])
		last, _ := Parse(r[1])
		work["range "+r[0]] = operation{[]string{"-color-threshold", r[0] + "-" + r[1]},
			func(m *raster.Image, s raster.Selection) (*raster.Image, error) {
				return ColorThreshold(m, first.Color, last.Color, s, Options{})
			}}
	}
	return work
}

// TestMatch compares the operations of [matchTests] with the C program.
func TestMatch(t *testing.T) {
	magick := reftest.Find(t)
	images := levelImages(t)
	for name, space := range map[string]raster.Colorspace{"hsl": raster.HSL, "hcl": raster.HCL} {
		m, err := Convert(images["color"], space, Options{})
		if err != nil {
			t.Fatal(err)
		}
		images[name] = m
	}
	for title, o := range matchTests(t) {
		for name, m := range images {
			for text, channels := range map[string]raster.Selection{"default": 0, "GA": raster.Select(raster.Green, raster.Alpha)} {
				t.Run(fmt.Sprintf("%s/%s/%s", title, name, text), func(t *testing.T) {
					t.Parallel()
					got, err := o.work(m, channels)
					if err != nil {
						t.Fatal(err)
					}
					compare(t, got, magick.Convert(t, m, append(append([]string{"-channel", text}, o.args...), "+channel")...), 1e-7)
				})
			}
		}
	}
}

// TestCycle moves the colors of an image with and without a palette, and compares them with the C program.
func TestCycle(t *testing.T) {
	magick := reftest.Find(t)
	for name, m := range levelImages(t) {
		for _, distance := range []int{0, 1, -3, 1000} {
			t.Run(fmt.Sprint(name, distance), func(t *testing.T) {
				t.Parallel()
				got, err := Cycle(m, distance, Riemersma)
				if err != nil {
					t.Fatal(err)
				}
				compare(t, got, magick.Convert(t, m, "-cycle", fmt.Sprint(distance)), 1e-7)
			})
		}
	}
}

// TestUnusualSamples gives samples to the operations that are not usual numbers.
func TestUnusualSamples(t *testing.T) {
	m := reftest.Noise(t, 6, 5, raster.SRGB, raster.Alpha)
	for i, v := range []float64{math.NaN(), math.Inf(1), math.Inf(-1), -1e30, 1e30, -5} {
		m.Pix[i*3] = float32(v)
	}
	for name, o := range matchTests(t) {
		if _, err := o.work(m, 0); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// BenchmarkMatch measures the operations of this file with a color image.
func BenchmarkMatch(b *testing.B) {
	m := reftest.Noise(b, 1920, 1080, raster.SRGB)
	red, _ := Parse("red")
	pattern, _ := FindPattern("o8x8")
	for name, work := range map[string]func() error{
		"ordered dither":   func() error { _, err := OrderedDither(m, pattern, nil, 4, 0); return err },
		"random threshold": func() error { _, err := RandomThreshold(m, 0, raster.Max, NoiseOptions{}); return err },
		"replace":          func() error { _, err := Replace(m, red, red, MatchOptions{Fuzz: 9999}); return err },
		"hide":             func() error { _, err := Hide(m, red.Color, MatchOptions{Fuzz: 9999}); return err },
		"color threshold":  func() error { _, err := ColorThreshold(m, raster.Color{}, red.Color, 0, Options{}); return err },
		"sort":             func() error { SortRows(m); return nil },
	} {
		b.Run(name, func(b *testing.B) {
			for b.Loop() {
				if err := work(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

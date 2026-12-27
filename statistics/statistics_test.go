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
	"math"
	"strings"
	"testing"

	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
)

// pattern has the percent escapes for the results that describe returns.
const pattern = "%[bit-depth] %k %[type] %# %[min] %[max] %[mean] %[median] %[standard-deviation] %[entropy] %[skewness] %[kurtosis]"

// describe returns the texts and the numbers of an image in the order of pattern.
func describe(m *raster.Image) (texts [4]string, numbers [8]float64) {
	v := Of(m, 0).Overall
	low, high := Range(m, 0)
	return [4]string{fmt.Sprint(Depth(m, 0)), fmt.Sprint(Colors(m)), Type(m).String(), Signature(m, 0)},
		[8]float64{low, high, v.Mean, v.Median, v.Deviation, v.Entropy, v.Skewness, v.Kurtosis}
}

// images returns images with different depths and different distributions of the samples.
func images(t testing.TB) map[string]*raster.Image {
	t.Helper()
	all := reftest.Kinds(t, 31, 17)
	all["gray alpha"].Type = raster.Grayscale // The C program sets this type when it reads the samples.
	all["ink"] = reftest.Noise(t, 9, 8, raster.CMYK)
	all["ink alpha"] = reftest.Noise(t, 9, 8, raster.CMYK, raster.Alpha)
	all["lab"] = reftest.Noise(t, 9, 8, raster.Lab)
	all["one pixel"] = reftest.Noise(t, 1, 1, raster.SRGB)
	all["two pixels"] = reftest.Noise(t, 2, 1, raster.SRGB)
	for _, depth := range []int{1, 2, 3, 5, 8} {
		m := reftest.Noise(t, 40, 30, raster.SRGB, raster.Alpha)
		limit := raster.DepthMax(depth)
		m.Map(0, func(v float32) float32 { return raster.FromRange(raster.ToRange(v, limit), limit) })
		all[fmt.Sprint("depth ", depth)] = m
	}
	flat := reftest.Noise(t, 5, 4, raster.SRGB)
	flat.Map(0, func(float32) float32 { return 1234.56 })
	all["one color"] = flat
	return all
}

// TestReference compares the results with those of the C program.
func TestReference(t *testing.T) {
	program := reftest.Find(t)
	for name, m := range images(t) {
		want := strings.Fields(program.Describe(t, m, pattern))
		texts, numbers := describe(m)
		for i, text := range texts {
			if text != want[i] {
				t.Errorf("%s: value %d is %s, not %s", name, i, text, want[i])
			}
		}
		for i, v := range numbers {
			// The C program calculates with 80 bits.
			var w float64
			if _, err := fmt.Sscan(want[len(texts)+i], &w); err != nil || math.Abs(v-w) > 1e-11*max(1, math.Abs(w)) {
				t.Errorf("%s: number %d is %.15g, not %v", name, i, v, want[len(texts)+i])
			}
		}
	}
}

// TestSelection measures only some channels.
func TestSelection(t *testing.T) {
	m := reftest.Noise(t, 5, 4, raster.SRGB, raster.Alpha)
	selection := raster.Select(raster.Green, raster.Alpha)
	all, some := Of(m, 0), Of(m, selection)
	if len(some.Channels) != 2 || some.Channels[0] != all.Channels[1] || some.Channels[1] != all.Channels[3] {
		t.Errorf("the statistics are %+v", some)
	}
	if low, high := Range(m, selection); low != some.Overall.Min || high != some.Overall.Max {
		t.Errorf("the range is %v to %v", low, high)
	}
	if Signature(m, selection) == Signature(m, 0) {
		t.Error("the signature does not use the selection")
	}
}

// TestPalette examines images with a palette, because the C program cannot get them from the other test.
func TestPalette(t *testing.T) {
	m, err := raster.New(2, 1, raster.SRGB, raster.Index)
	if err != nil {
		t.Fatal(err)
	}
	copy(m.Pix, []float32{raster.Max, 0, 0, 0, 0, 0, 0, 1})
	m.Palette = []raster.Color{{Red: raster.Max}, {}, {Blue: 257}}
	if d := Depth(m, 0); d != 8 {
		t.Errorf("the depth of the palette is %d", d)
	}
	if kind := Type(m); kind != raster.Paletted {
		t.Errorf("the type is %v", kind)
	}
	s := Of(m, 0)
	if len(s.Channels) != 3 || s.Channels[0].Entropy != 1 || s.Overall.Entropy != 1.0/3 || s.Overall.Depth != 1 {
		t.Errorf("the statistics are %+v", s)
	}
	entries, _ := Histogram(m, 2)
	if len(entries) != 2 || entries[0].Red != 0 || entries[1].Count != 1 {
		t.Errorf("the colors are %+v", entries)
	}
	if _, few := Histogram(m, 1); few {
		t.Error("the function permits too many colors")
	}
}

// TestFits compares the fast calculation with the functions of the package raster.
func TestFits(t *testing.T) {
	for depth := 1; depth <= 16; depth++ {
		limit := raster.DepthMax(depth)
		for n := range limit + 1 {
			v := raster.FromRange(n, limit)
			if !fits(v, depth) || fits(v+0.01, depth) || fits(-1, depth) || fits(raster.Max+1, depth) {
				t.Fatalf("the result for %d of %d is not correct", n, limit)
			}
		}
	}
}

// TestInk examines the quantity of ink.
func TestInk(t *testing.T) {
	m, err := raster.New(2, 1, raster.CMYK)
	if err != nil {
		t.Fatal(err)
	}
	copy(m.Pix, []float32{1, 2, 3, 4, 5, 6, 7, 8})
	if v := Ink(m); v != 26 {
		t.Errorf("the ink is %v", v)
	}
}

// TestUnique compares the order of the different colors with the C program.
func TestUnique(t *testing.T) {
	magick := reftest.Find(t)
	images := reftest.Kinds(t, 20, 15)
	images["cmyk"] = reftest.Noise(t, 20, 15, raster.CMYK)
	images["few"] = reftest.Noise(t, 20, 15, raster.SRGB, raster.Alpha)
	for i, v := range images["few"].Pix {
		images["few"].Pix[i] = float32(int(v/6554)) * 20 // Many colors have the same position in the tree.
	}
	for name, m := range images {
		t.Run(name, func(t *testing.T) {
			got, err := Unique(m)
			if err != nil {
				t.Fatal(err)
			}
			reftest.Same(t, []*raster.Image{got}, magick.Apply(t, m, "-unique-colors"), 0)
		})
	}
}

// BenchmarkImage measures an image with 8 bits and one million pixels.
func BenchmarkImage(b *testing.B) {
	noise := reftest.Noise(b, 1000, 1000, raster.SRGB)
	noise.Map(0, func(v float32) float32 { return raster.From8(raster.To8(v)) })
	for name, f := range map[string]func(){
		"Of": func() { Of(noise, 0) }, "Depth": func() { Depth(noise, 0) }, "Colors": func() { Colors(noise) },
		"Signature": func() { Signature(noise, 0) }, "Type": func() { Type(noise) },
	} {
		b.Run(name, func(b *testing.B) {
			b.SetBytes(int64(4 * len(noise.Pix)))
			for b.Loop() {
				f()
			}
		})
	}
}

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
	"bytes"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
)

// scene returns an image with smooth colors, some equal pixels, and all levels of opacity.
//
// Parameters:
//   - space: the color space.
//   - more: the other channels.
func scene(t testing.TB, width, height int, space raster.Colorspace, more ...raster.Channel) *raster.Image {
	t.Helper()
	m, err := raster.New(width, height, space, more...)
	if err != nil {
		t.Fatal(err)
	}
	n := len(m.Channels())
	for y := range height {
		row := m.Row(y)
		for x := range width {
			fx, fy := float64(x)/float64(width), float64(y)/float64(height)
			if x < width/8 {
				fx = 0
			}
			for i := range n {
				v := 0.5 + 0.5*math.Sin(float64(i+2)*(fx+fy*float64(i%2*2-1))*3+float64(i))
				if m.Channels()[i] == raster.Alpha && y < height/4 {
					v = 1
				}
				row[x*n+i] = 257 * float32(math.Round(255*v))
			}
		}
	}
	return m
}

// TestReduce compares the reduction of colors with the C program.
func TestReduce(t *testing.T) {
	magick := reftest.Find(t)
	color := scene(t, 61, 47, raster.SRGB)
	alpha := scene(t, 61, 47, raster.SRGB, raster.Alpha)
	images := map[string]*raster.Image{
		"color": color, "alpha": alpha, "gray": scene(t, 61, 47, raster.GRAY), "cmyk": scene(t, 40, 40, raster.CMYK),
		"wide": scene(t, 200, 9, raster.SRGB), "tall": scene(t, 3, 100, raster.SRGB), "one": scene(t, 1, 1, raster.SRGB),
		"noise": sample(t, 64, 64, raster.SRGB, raster.Alpha), "large": scene(t, 400, 300, raster.SRGB, raster.Alpha),
	}
	gray, lab := raster.GRAY, raster.Lab
	tests := []struct {
		o    ReduceOptions
		args []string
	}{
		{ReduceOptions{Colors: 16}, []string{"-colors", "16"}},
		{ReduceOptions{Colors: 256}, []string{"-colors", "256"}},
		{ReduceOptions{Colors: 2}, []string{"-colors", "2"}},
		{ReduceOptions{Colors: 1}, []string{"-colors", "1"}},
		{ReduceOptions{Colors: 5000}, []string{"-colors", "5000"}},
		{ReduceOptions{Colors: 64, Dither: NoDither}, []string{"+dither", "-colors", "64"}},
		{ReduceOptions{Colors: 64, Dither: FloydSteinberg}, []string{"-dither", "FloydSteinberg", "-colors", "64"}},
		{ReduceOptions{Colors: 8, Dither: FloydSteinberg, Diffusion: 0.6},
			[]string{"-dither", "FloydSteinberg", "-define", "dither:diffusion-amount=60%", "-colors", "8"}},
		{ReduceOptions{Colors: 8, Diffusion: 0.5}, []string{"-define", "dither:diffusion-amount=0.5", "-colors", "8"}},
		{ReduceOptions{Colors: 32, TreeDepth: 3}, []string{"-treedepth", "3", "-colors", "32"}},
		{ReduceOptions{Colors: 2, Space: &gray}, []string{"-quantize", "Gray", "-colors", "2"}},
		{ReduceOptions{Colors: 20, Space: &gray}, []string{"-quantize", "Gray", "-colors", "20"}},
		{ReduceOptions{Colors: 20, Space: &lab}, []string{"-quantize", "Lab", "-colors", "20"}},
	}
	for name, m := range images {
		for _, test := range tests {
			t.Run(fmt.Sprintf("%s%v", name, test.args), func(t *testing.T) {
				t.Parallel()
				got, err := Reduce(m, test.o)
				if err != nil {
					t.Fatal(err)
				}
				examinePalette(t, got, test.o.Colors)
				tolerance := 0.0
				if test.o.Space == &lab {
					tolerance = 1e-6
				}
				compare(t, got, magick.Convert(t, m, test.args...), tolerance)
			})
		}
	}
}

// examinePalette examines that the palette and the samples agree.
//
// Parameters:
//   - m: the image.
//   - limit: the largest number of colors.
func examinePalette(t *testing.T, m *raster.Image, limit int) {
	t.Helper()
	if len(m.Palette) > limit || len(m.Palette) == 0 {
		t.Errorf("%d colors, the limit is %d", len(m.Palette), limit)
	}
	r, g, b := m.ColorOffsets()
	n, index := len(m.Channels()), m.Offset(raster.Index)
	for p := m.Pix; len(p) > 0; p = p[n:] {
		if c := m.Palette[int(p[index])]; c.Red != p[r] || c.Green != p[g] || c.Blue != p[b] {
			t.Fatalf("the color %v in the palette is not %v", c, p[:n])
		}
	}
}

// TestRemap compares the function with the C program.
func TestRemap(t *testing.T) {
	magick := reftest.Find(t)
	colors := scene(t, 7, 5, raster.SRGB)
	var file bytes.Buffer
	fmt.Fprintf(&file, "P6 %d %d 255\n", colors.Width(), colors.Height())
	for _, v := range colors.Pix {
		file.WriteByte(raster.To8(v))
	}
	path := filepath.Join(t.TempDir(), "colors.ppm")
	if err := os.WriteFile(path, file.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, space := range []raster.Colorspace{raster.SRGB, raster.GRAY, raster.CMYK, raster.RGB} {
		for name, dither := range map[string]Dither{"Riemersma": Riemersma, "FloydSteinberg": FloydSteinberg, "None": NoDither} {
			t.Run(fmt.Sprintf("%v-%s", space, name), func(t *testing.T) {
				m := scene(t, 50, 40, space)
				got, err := Remap([]*raster.Image{m}, colors, ReduceOptions{Dither: dither})
				if err != nil {
					t.Fatal(err)
				}
				compare(t, got[0], magick.Convert(t, m, "-dither", name, "-remap", path), 0)
			})
		}
	}
}

// TestReduceAll compares one palette for two images with the C program.
func TestReduceAll(t *testing.T) {
	magick := reftest.Find(t)
	first, second := scene(t, 50, 40, raster.SRGB, raster.Alpha), sample(t, 50, 40, raster.SRGB, raster.Alpha)
	both, err := raster.New(50, 80, raster.SRGB, raster.Alpha)
	if err != nil {
		t.Fatal(err)
	}
	copy(both.Pix[copy(both.Pix, first.Pix):], second.Pix)
	want := magick.Convert(t, both, "-crop", "50x40", "+repage", "+dither", "-colors", "300", "+remap", "-append")
	// The program has no option for the number of colors without a reduction of each image.
	options, images := ReduceOptions{Colors: 300, Dither: NoDither}, []*raster.Image{first, second}
	for i, m := range images {
		if images[i], err = Reduce(m, options); err != nil {
			t.Fatal(err)
		}
	}
	got, err := ReduceAll(images, options)
	if err != nil {
		t.Fatal(err)
	}
	if len(got[0].Palette) != len(got[1].Palette) {
		t.Fatalf("the palettes have %d and %d colors", len(got[0].Palette), len(got[1].Palette))
	}
	joined := *both
	joined.Pix = nil
	r, g, b := got[0].ColorOffsets()
	a, n := got[0].Offset(raster.Alpha), len(got[0].Channels())
	for _, m := range got {
		for p := m.Pix; len(p) > 0; p = p[n:] {
			joined.Pix = append(joined.Pix, p[r], p[g], p[b], p[a])
		}
	}
	compare(t, &joined, want, 0)
}

// BenchmarkReduce measures the dither methods.
func BenchmarkReduce(b *testing.B) {
	m := scene(b, 1920, 1080, raster.SRGB)
	for name, dither := range map[string]Dither{"Riemersma": Riemersma, "FloydSteinberg": FloydSteinberg, "None": NoDither} {
		b.Run(name, func(b *testing.B) {
			for b.Loop() {
				if _, err := Reduce(m, ReduceOptions{Colors: 256, Dither: dither}); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

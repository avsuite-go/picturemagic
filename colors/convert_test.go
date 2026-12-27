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
	"math/rand/v2"
	"testing"

	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
)

// allSpaces returns all color spaces.
func allSpaces() []raster.Colorspace {
	var all []raster.Colorspace
	for c := raster.SRGB; c <= raster.YUV; c++ {
		all = append(all, c)
	}
	return all
}

// sample returns an image with special colors, usual colors, and colors that are outside of the range.
//
// Parameters:
//   - space: the color space of the image.
//   - more: the other channels.
func sample(t testing.TB, width, height int, space raster.Colorspace, more ...raster.Channel) *raster.Image {
	t.Helper()
	m, err := raster.New(width, height, space, more...)
	if err != nil {
		t.Fatal(err)
	}
	special := []float32{0, raster.Max, raster.Max / 2, 257, 1179, 1180, 65534.5, 0.3}
	random := rand.New(rand.NewPCG(1, 2))
	n := len(m.Channels())
	for i := range m.Pix {
		pixel := i / n
		switch {
		case pixel < 512: // All combinations of the special values.
			m.Pix[i] = special[pixel>>(3*(i%n%3))&7]
		case pixel%4 == 0:
			m.Pix[i] = 257 * float32(random.IntN(256))
		case pixel%16 == 1 && i%n > 0: // Gray.
			m.Pix[i] = m.Pix[i-1]
		case pixel%16 == 2:
			m.Pix[i] = float32(random.Float64()*2-0.5) * raster.Max
		default:
			m.Pix[i] = float32(random.Float64() * raster.Max)
		}
	}
	return m
}

// compare reports the largest difference between two images.
func compare(t *testing.T, got *raster.Image, want reftest.Image, tolerance float64) {
	t.Helper()
	if got.Space.String() != want.Space {
		t.Fatalf("the color space is %v, the C program has %s", got.Space, want.Space)
	}
	reftest.SamePixels(t, got, want, tolerance)
}

// TestConvert compares the two directions of all color spaces with the C program.
func TestConvert(t *testing.T) {
	magick := reftest.Find(t)
	for _, space := range allSpaces() {
		for _, direction := range [][2]raster.Colorspace{
			{raster.SRGB, space}, {space, raster.SRGB}, {raster.CMYK, space}, {space, raster.Transparent}, {raster.GRAY, space},
		} {
			from, to := direction[0], direction[1]
			t.Run(fmt.Sprintf("%v-%v", from, to), func(t *testing.T) {
				t.Parallel()
				m := sample(t, 64, 64, from, raster.Alpha)
				got, err := Convert(m, to, Options{})
				if err != nil {
					t.Fatal(err)
				}
				compare(t, got, magick.Convert(t, m, "-colorspace", to.String()), max(tolerance(from), tolerance(to)))
			})
		}
	}
}

// tolerance returns the permitted difference for a color space. The mathematical functions of C and Go round in different ways.
func tolerance(space raster.Colorspace) float64 {
	switch space {
	case raster.HSI, raster.Lab, raster.LCH, raster.LCHab, raster.Luv, raster.LCHuv, raster.Jzazbz, raster.Oklab, raster.Oklch,
		raster.Log:
		return 1e-6
	default:
		return 0
	}
}

// TestSettings compares the settings of the color spaces with the C program.
func TestSettings(t *testing.T) {
	magick := reftest.Find(t)
	tests := []struct {
		space      raster.Colorspace
		name       string
		value      string
		illuminant Illuminant
	}{
		{raster.Lab, "color:illuminant", "D50", D50},
		{raster.LCHuv, "color:illuminant", "F11", F11},
		{raster.Jzazbz, "white-luminance", "200", D65},
		{raster.Jzazbz, "white-luminance", "-1", D65},
		{raster.Log, "film-gamma", "0.8", D65},
		{raster.Log, "reference-black", "200", D65},
		{raster.Log, "reference-white", "50", D65},
		{raster.Log, "reference-white", "text", D65},
	}
	for _, test := range tests {
		for _, direction := range [][2]raster.Colorspace{{raster.SRGB, test.space}, {test.space, raster.SRGB}} {
			t.Run(fmt.Sprintf("%v-%v-%s=%s", direction[0], direction[1], test.name, test.value), func(t *testing.T) {
				m := sample(t, 32, 32, direction[0])
				setting := []string{"-set", test.name, test.value}
				if test.illuminant != D65 {
					setting = []string{"-define", test.name + "=" + test.value}
				} else {
					m.Properties.Set(test.name, test.value)
				}
				got, err := Convert(m, direction[1], Options{Illuminant: test.illuminant})
				if err != nil {
					t.Fatal(err)
				}
				compare(t, got, magick.Convert(t, m, append(setting, "-colorspace", direction[1].String())...), 1e-6)
			})
		}
	}
}

// TestRoundTrip changes colors to each color space and back. It also examines the metadata.
func TestRoundTrip(t *testing.T) {
	m := sample(t, 40, 40, raster.SRGB, raster.Alpha)
	for i := range m.Pix {
		m.Pix[i] = min(max(m.Pix[i], 0), raster.Max)
	}
	m.Profiles.Set("icc", []byte{1})
	m.Properties.Set("comment", "text")
	for _, space := range allSpaces() {
		there, err := Convert(m, space, Options{})
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := there.Profiles.Get("icc"); ok && space != raster.SRGB {
			t.Errorf("%v: the image keeps a profile that is not correct", space)
		}
		if text, _ := there.Properties.Get("comment"); text != "text" {
			t.Errorf("%v: the comment is missing", space)
		}
		back, err := Convert(there, raster.SRGB, Options{})
		if err != nil {
			t.Fatal(err)
		}
		limit := 0.002
		switch space {
		case raster.GRAY, raster.LinearGRAY: // These have no colors.
			continue
		case raster.YCC, raster.Log, raster.YDbDr: // The C program has the same loss.
			continue
		case raster.HCLp, raster.OHTA:
			limit = 0.01
		}
		for i, v := range back.Pix {
			if d := math.Abs(float64(v-m.Pix[i])) / raster.Max; !(d <= limit) {
				t.Errorf("%v: sample %d is %v, not %v", space, i, v, m.Pix[i])
				break
			}
		}
	}
}

// TestConvertColor changes one color.
func TestConvertColor(t *testing.T) {
	red := raster.Color{Red: raster.Max, Alpha: 100}
	tests := []struct {
		space raster.Colorspace
		want  raster.Color
	}{
		{raster.SRGB, red},
		{raster.RGB, red},
		{raster.CMYK, raster.Color{Green: raster.Max, Blue: raster.Max, Black: 7.51676e-05, Alpha: 100}},
		{raster.HSL, raster.Color{Green: raster.Max, Blue: raster.Max / 2.0, Alpha: 100}},
		{raster.GRAY, raster.Color{Red: 13936.411, Green: 13936.411, Blue: 13936.411, Alpha: 100}},
	}
	for _, test := range tests {
		if got := ConvertColor(red, raster.SRGB, test.space, Options{}); got != test.want {
			t.Errorf("%v: %v, not %v", test.space, got, test.want)
		}
	}
}

// BenchmarkConvert measures one color space of each kind.
func BenchmarkConvert(b *testing.B) {
	m, err := raster.New(1920, 1080, raster.SRGB)
	if err != nil {
		b.Fatal(err)
	}
	random := rand.New(rand.NewPCG(1, 2))
	for i := range m.Pix {
		m.Pix[i] = 257 * float32(random.IntN(256))
	}
	for _, space := range []raster.Colorspace{raster.GRAY, raster.RGB, raster.CMYK, raster.HSL, raster.YCbCr, raster.Rec601YCbCr,
		raster.Lab, raster.Oklab, raster.Log} {
		there, err := Convert(m, space, Options{})
		if err != nil {
			b.Fatal(err)
		}
		for _, direction := range []*raster.Image{m, there} {
			to := space
			if direction == there {
				to = raster.SRGB
			}
			b.Run(fmt.Sprintf("%v-%v", direction.Space, to), func(b *testing.B) {
				for b.Loop() {
					if _, err := Convert(direction, to, Options{}); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}

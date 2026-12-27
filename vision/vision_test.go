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

package vision

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// work is an operation, and channels is the selection of the user.
type work func(m *raster.Image, channels raster.Selection) (*raster.Image, error)

// compare compares some operations with the C program.
//
// Parameters:
//   - images: the images.
//   - list: the operations. The keys are the arguments for the C program.
func compare(t *testing.T, images map[string]*raster.Image, list map[string]work) {
	magick := reftest.Find(t)
	for name, m := range images {
		for text, run := range list {
			for _, channels := range []raster.Selection{0, raster.Select(raster.Green, raster.Alpha)} {
				t.Run(fmt.Sprintf("%s/%s/%d", text, name, channels), func(t *testing.T) {
					t.Parallel()
					var args []string
					if channels != 0 {
						args = append(args, "-channel", "GA")
					}
					got, err := run(m, channels)
					if err != nil {
						t.Fatal(err)
					}
					want := magick.Convert(t, m, append(append(args, strings.Fields(text)...), "+channel")...)
					reftest.SamePixels(t, got, want, 1e-6)
				})
			}
		}
	}
}

// TestIntegral compares the sums of the samples.
func TestIntegral(t *testing.T) {
	images := reftest.Kinds(t, 37, 26)
	images["CMYK"] = reftest.Noise(t, 20, 9, raster.CMYK, raster.Alpha)
	compare(t, images, map[string]work{"-integral": func(m *raster.Image, channels raster.Selection) (*raster.Image, error) {
		return Integral(m, channels), nil
	}})
}

// page returns an image with lines of dark pixels that are not horizontal.
//
// Parameters:
//   - width, height: the size of the image.
//   - slope: the vertical distance for each pixel to the right.
func page(t testing.TB, width, height int, slope float64) *raster.Image {
	t.Helper()
	m := reftest.Noise(t, width, height, raster.SRGB)
	numbers := rand.New(rand.NewPCG(3, 4))
	for i := range m.Pix {
		m.Pix[i] = 60000 + m.Pix[i]/20
	}
	for y := range height {
		row := m.Row(y)
		for x := range width {
			line := int(float64(y)+slope*float64(x)+1000) % 12
			if x > 9 && x < width-9 && y > 9 && y < height-9 && line < 6 && numbers.IntN(4) > 0 {
				copy(row[3*x:3*x+3], []float32{3000, 5000, 1000})
			}
		}
	}
	return m
}

// TestDeskew compares the rotation of scanned pages.
func TestDeskew(t *testing.T) {
	images := reftest.Kinds(t, 37, 26)
	for _, slope := range []float64{0, 0.1, -0.23, 0.8} {
		images[fmt.Sprint("page ", slope)] = page(t, 150, 110, slope)
	}
	delete(images, "color alpha") // The filter does not use the alpha values for the channels that are not selected.
	delete(images, "gray alpha")
	list := map[string]work{}
	for _, crop := range []string{"", "true", "3"} {
		o, define := DeskewOptions{Threshold: 26214}, ""
		if crop != "" {
			o.AutoCrop = true
			define = "-fuzz 25% -define deskew:auto-crop=" + crop + " "
			o.Trim.Fuzz = 0.25 * (raster.Max + 1)
			_, _ = fmt.Sscan(crop, &o.Border)
			if crop == "3" {
				o.AutoCrop = false
			}
		}
		list[define+"-deskew 26214"] = func(m *raster.Image, channels raster.Selection) (*raster.Image, error) {
			o.Channels = channels
			result, _, err := Deskew(m, o)
			return result, err
		}
	}
	compare(t, images, list)
}

// blobs returns an image with several areas of the same color.
func blobs(t testing.TB, width, height int, space raster.Colorspace, more ...raster.Channel) *raster.Image {
	t.Helper()
	small := reftest.Noise(t, width/5, height/5, space, more...)
	for i, v := range small.Pix {
		small.Pix[i] = 20000 * float32(int(v/raster.Max*2.99))
	}
	m, err := transform.Sample(small, width, height, 0.5, 0.5)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// TestComponents compares the areas with the same color.
func TestComponents(t *testing.T) {
	images := reftest.Kinds(t, 20, 14)
	images["blobs"] = blobs(t, 70, 60, raster.SRGB)
	images["gray blobs"] = blobs(t, 90, 80, raster.GRAY)
	images["alpha blobs"] = blobs(t, 50, 60, raster.SRGB, raster.Alpha)
	images["CMYK"] = blobs(t, 50, 40, raster.CMYK)
	two, five := 2, 5
	list := map[string]work{}
	for name, o := range map[string]ComponentOptions{
		"":                                  {},
		"mean-color=true":                   {MeanColor: true},
		"area-threshold=60":                 {Area: &Limits{60, 1e9}},
		"area-threshold=30-90":              {Area: &Limits{30, 90}},
		"background-id=2 area-threshold=60": {Background: &two, Area: &Limits{60, 1e9}},
		"keep-top=5 mean-color=true":        {KeepTop: &five, MeanColor: true},
		"keep-ids=0,3-6,-2":                 {KeepIDs: []IDRange{{0, 0}, {3, 6}, {-2, -2}}},
		"remove-ids=1,8-4":                  {RemoveIDs: []IDRange{{1, 1}, {8, 4}}},
		"keep-colors=black;white":           {KeepColors: []raster.Color{{Alpha: raster.Max}, raster.White}},
		"remove-colors=black":               {RemoveColors: []raster.Color{{Alpha: raster.Max}}},
		"perimeter-threshold=30-90":         {Limits: []MetricLimits{{Perimeter, Limits{30, 90}}}},
		"circularity-threshold=0.5":         {Limits: []MetricLimits{{Circularity, Limits{0.5, 1e9}}}},
		"diameter-threshold=7":              {Limits: []MetricLimits{{Diameter, Limits{7, 1e9}}}},
		"major-axis-threshold=6-20":         {Limits: []MetricLimits{{MajorAxis, Limits{6, 20}}}},
		"minor-axis-threshold=6-20":         {Limits: []MetricLimits{{MinorAxis, Limits{6, 20}}}},
		"eccentricity-threshold=0.1-0.8":    {Limits: []MetricLimits{{Eccentricity, Limits{0.1, 0.8}}}},
		"angle-threshold=10-100":            {Limits: []MetricLimits{{Angle, Limits{10, 100}}}},
	} {
		text := ""
		for part := range strings.FieldsSeq(name) {
			text += "-define connected-components:" + part + " "
		}
		for _, connectivity := range []int{4, 8} {
			for _, fuzz := range []float64{0, 9000} {
				o := o
				o.Diagonal, o.Fuzz = connectivity == 8, fuzz
				list[fmt.Sprintf("%s -fuzz %v -connected-components %d", text, fuzz, connectivity)] = func(m *raster.Image, _ raster.Selection) (*raster.Image, error) {
					result, _, err := Components(m, o)
					return result, err
				}
			}
		}
	}
	compare(t, images, list)
}

// Benchmark measures the operations with a color image.
func Benchmark(b *testing.B) {
	m := page(b, 1920, 1080, 0.1)
	areas, err := transform.Sample(blobs(b, 480, 270, raster.SRGB), 1920, 1080, 0.5, 0.5)
	if err != nil {
		b.Fatal(err)
	}
	for name, run := range map[string]func() error{
		"Integral": func() error { Integral(m, 0); return nil },
		"Skew":     func() error { Skew(m, 26214); return nil },
		"Deskew":   func() error { _, _, err := Deskew(m, DeskewOptions{Threshold: 26214}); return err },
		"Components": func() error {
			_, _, err := Components(areas, ComponentOptions{Area: &Limits{60, 1e9}})
			return err
		},
	} {
		b.Run(name, func(b *testing.B) {
			for b.Loop() {
				if err := run(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

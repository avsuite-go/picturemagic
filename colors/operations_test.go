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
	"strconv"
	"testing"

	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
)

// operation is one call of a function, and the arguments of the C program for it.
type operation struct {
	args []string
	work func(m *raster.Image, channels raster.Selection) (*raster.Image, error)
}

// simple returns an operation for a function without an error and without other parameters.
func simple(work func(*raster.Image, raster.Selection) *raster.Image, args ...string) operation {
	return operation{args, func(m *raster.Image, s raster.Selection) (*raster.Image, error) { return work(m, s), nil }}
}

// whole returns an operation for a function that ignores the selected channels.
func whole(work func(*raster.Image) (*raster.Image, error), args ...string) operation {
	return operation{args, func(m *raster.Image, _ raster.Selection) (*raster.Image, error) { return work(m) }}
}

// operations returns the calls for [TestOperations].
func operations() []operation {
	type image = raster.Image
	const half = 0.5 * raster.Max
	var all []operation
	for o := OpAbs; o <= OpXor; o++ { // The operators for noise need a seed. Refer to TestSelected.
		for _, value := range []float64{0, 0.4, 1, 2.2, 3, 900.7, -2, -500, 40000} {
			all = append(all, operation{
				[]string{"-evaluate", o.String(), strconv.FormatFloat(value, 'g', -1, 64)},
				func(m *image, s raster.Selection) (*image, error) {
					return Evaluate(m, o, value, EvaluateOptions{Channels: s})
				},
			})
		}
	}
	for f, texts := range map[Function][]string{
		Polynomial: {"4,-4,1", "-25,24,0.1", "0.3"}, Sinusoid: {"3,-90", "1", "3.5,20,0.2,0.7"},
		ArcSin: {"1", "2,0.25,0.5,0.4"}, ArcTan: {"1", "10,0.7,0.9,0.5"},
	} {
		for _, text := range texts {
			var p []float64
			for _, part := range splitComma(text) {
				v, _ := strconv.ParseFloat(part, 64)
				p = append(p, v)
			}
			all = append(all, operation{[]string{"-function", f.String(), text},
				func(m *image, s raster.Selection) (*image, error) { return Apply(m, f, p, s) }})
		}
	}
	color := raster.Color{Red: raster.Max, Green: 0x8080, Blue: 0x4040, Alpha: raster.Max}
	level := func(black, white, gamma float64) func(m *image, s raster.Selection) *image {
		return func(m *image, s raster.Selection) *image { return Level(m, Range{black, white, gamma}, s) }
	}
	return append(all,
		operation{[]string{"-define", "evaluate:clamp=true", "-evaluate", "Multiply", "2"}, func(m *image, s raster.Selection) (*image, error) {
			return Evaluate(m, OpMultiply, 2, EvaluateOptions{Channels: s, Clamp: true})
		}},
		operation{[]string{"-gamma", "1.7"}, func(m *image, s raster.Selection) (*image, error) { return Gamma(m, 1.7, s) }},
		simple(level(1000, 50000, 1), "-level", "1000,50000"),
		simple(level(9000, 40000, 1.8), "-level", "9000,40000,1.8"),
		simple(level(50000, 1000, 1), "-level", "50000,1000"),
		simple(func(m *image, s raster.Selection) *image { return Compress(m, Range{9000, 40000, 1.8}, s) }, "+level", "9000,40000,1.8"),
		operation{[]string{"-level-colors", "#102030,#e0ffd0"}, func(m *image, s raster.Selection) (*image, error) {
			return LevelColors(m, raster.Color{Red: 0x1010, Green: 0x2020, Blue: 0x3030, Alpha: raster.Max},
				raster.Color{Red: 0xe0e0, Green: raster.Max, Blue: 0xd0d0, Alpha: raster.Max}, false, s)
		}},
		operation{[]string{"+level-colors", "#102030,#e0ffd0"}, func(m *image, s raster.Selection) (*image, error) {
			return LevelColors(m, raster.Color{Red: 0x1010, Green: 0x2020, Blue: 0x3030, Alpha: raster.Max},
				raster.Color{Red: 0xe0e0, Green: raster.Max, Blue: 0xd0d0, Alpha: raster.Max}, true, s)
		}},
		simple(AutoLevel, "-auto-level"),
		simple(AutoGamma, "-auto-gamma"),
		simple(Equalize, "-equalize"),
		simple(func(m *image, s raster.Selection) *image { return LinearStretch(m, 200, 300, s) }, "-linear-stretch", "200x300"),
		operation{[]string{"-brightness-contrast", "10x-30"}, func(m *image, s raster.Selection) (*image, error) {
			return BrightnessContrast(m, 10, -30, s)
		}},
		operation{[]string{"-brightness-contrast", "-20x40"}, func(m *image, s raster.Selection) (*image, error) {
			return BrightnessContrast(m, -20, 40, s)
		}},
		simple(func(m *image, s raster.Selection) *image { return SigmoidalContrast(m, 5, half, false, s) }, "-sigmoidal-contrast", "5,50%"),
		simple(func(m *image, s raster.Selection) *image { return SigmoidalContrast(m, 7, 0.3*raster.Max, true, s) },
			"+sigmoidal-contrast", "7,30%"),
		simple(func(m *image, s raster.Selection) *image { return Negate(m, false, s) }, "-negate"),
		simple(func(m *image, s raster.Selection) *image { return Negate(m, true, s) }, "+negate"),
		simple(Clamp, "-clamp"),
		operation{[]string{"-solarize", "30000"}, func(m *image, s raster.Selection) (*image, error) { return Solarize(m, 30000, s) }},
		operation{[]string{"-black-threshold", "20000,30000,40000"}, func(m *image, s raster.Selection) (*image, error) {
			return BlackThreshold(m, raster.Color{Red: 20000, Green: 30000, Blue: 40000, Black: 20000, Alpha: 100}, s)
		}},
		operation{[]string{"-white-threshold", "20000,30000,40000"}, func(m *image, s raster.Selection) (*image, error) {
			return WhiteThreshold(m, raster.Color{Red: 20000, Green: 30000, Blue: 40000, Black: 20000, Alpha: 100}, s)
		}},
		operation{[]string{"-range-threshold", "10000,20000,40000,50000"}, func(m *image, s raster.Selection) (*image, error) {
			return RangeThreshold(m, 10000, 20000, 40000, 50000, s)
		}},
		operation{[]string{"-posterize", "4"}, func(m *image, s raster.Selection) (*image, error) { return Posterize(m, 4, Riemersma, s) }},
		operation{[]string{"+dither", "-posterize", "5"}, func(m *image, s raster.Selection) (*image, error) {
			return Posterize(m, 5, NoDither, s)
		}},
		operation{[]string{"-dither", "FloydSteinberg", "-posterize", "20"}, func(m *image, s raster.Selection) (*image, error) {
			return Posterize(m, 20, FloydSteinberg, s)
		}},
		whole(func(m *image) (*image, error) { return Contrast(m, true), nil }, "-contrast"),
		whole(func(m *image) (*image, error) { return Contrast(m, false), nil }, "+contrast"),
		operation{[]string{"-sepia-tone", "80%"}, func(m *image, s raster.Selection) (*image, error) {
			return Sepia(m, 0.8*(raster.Max+1), s)
		}},
		operation{[]string{"-normalize"}, Normalize},
		operation{[]string{"-threshold", "40%"}, func(m *image, s raster.Selection) (*image, error) {
			return Threshold(m, 0.4*(raster.Max+1), s)
		}},
		operation{[]string{"-contrast-stretch", "50x100"}, func(m *image, s raster.Selection) (*image, error) {
			return Stretch(m, 50, float64(m.Width()*m.Height())-100, s)
		}},
		whole(func(m *image) (*image, error) { return WhiteBalance(m, 0) }, "-white-balance"),
		whole(func(m *image) (*image, error) { return WhiteBalance(m, 0.02*raster.Max) }, "-define", "white-balance:vibrance=2%", "-white-balance"),
		whole(func(m *image) (*image, error) {
			return ColorMatrix(m, [][]float64{{0.5, 0.2, 0.3}, {0.1, 1.2}, {0, 0, 0.7}})
		},
			"-color-matrix", "3x3:0.5,0.2,0.3 0.1,1.2,0 0,0,0.7"),
		whole(func(m *image) (*image, error) {
			return ColorMatrix(m, [][]float64{{1, 0, 0, 0, 0, 0.1}, {0, 1, 0, 0, 0, 0}, {0, 0, 1, 0, 0, 0}, {0, 0.1, 0, 1, 0, 0},
				{0.3, 0, 0, 0, 0.5, 0}, {0, 0, 0, 0, 0, 1}})
		}, "-color-matrix", "6x6:1,0,0,0,0,0.1 0,1,0,0,0,0 0,0,1,0,0,0 0,0.1,0,1,0,0 0.3,0,0,0,0.5,0 0,0,0,0,0,1"),
		operation{[]string{"-fill", "#ff8040", "-colorize", "30"}, func(m *image, s raster.Selection) (*image, error) {
			return Colorize(m, color, raster.Color{Red: 30, Green: 30, Blue: 30, Black: 30}, s)
		}},
		whole(func(m *image) (*image, error) {
			return Tint(m, color, raster.Color{Red: 70, Green: 70, Blue: 70, Black: 70})
		}, "-fill", "#ff8040", "-tint", "70"),
		whole(func(m *image) (*image, error) {
			return Tint(m, raster.Color{Red: 0x8080, Green: 0x8080, Blue: 0x8080, Alpha: raster.Max}, raster.Color{Red: 40, Green: 40, Blue: 40, Black: 40})
		}, "-fill", "#808080", "-tint", "40"),
	)
}

// splitComma returns the parts of a text between commas.
func splitComma(text string) []string {
	var parts []string
	for start, i := 0, 0; i <= len(text); i++ {
		if i == len(text) || text[i] == ',' {
			parts = append(parts, text[start:i])
			start = i + 1
		}
	}
	return parts
}

// TestOperations compares the operations with the C program, for all channels and for some.
func TestOperations(t *testing.T) {
	magick := reftest.Find(t)
	selections := map[string]raster.Selection{"": 0, "RB": raster.Select(raster.Red, raster.Blue), "GA": raster.Select(raster.Green, raster.Alpha)}
	images := levelImages(t)
	for _, name := range []string{"color", "alpha", "gray", "gray alpha", "cmyk", "noise"} {
		m := images[name]
		for text, channels := range selections {
			for _, o := range operations() {
				t.Run(fmt.Sprintf("%s-%s%v", name, text, o.args), func(t *testing.T) {
					t.Parallel()
					args := o.args
					if text != "" {
						args = append([]string{"-channel", text}, args...)
					}
					got, err := o.work(m, channels)
					if err != nil {
						t.Fatal(err)
					}
					compare(t, got, magick.Convert(t, m, append(args, "+channel")...), 1e-7)
				})
			}
		}
	}
}

// TestModulate compares the changes of brightness, saturation and hue with the C program.
func TestModulate(t *testing.T) {
	magick := reftest.Find(t)
	spaces := []raster.Colorspace{raster.HCL, raster.HCLp, raster.HSB, raster.HSI, raster.HSL, raster.HSV, raster.HWB, raster.LCH, raster.LCHuv}
	for name, m := range levelImages(t) {
		for _, space := range spaces {
			t.Run(name+"-"+space.String(), func(t *testing.T) {
				t.Parallel()
				got, err := Modulate(m, 110, 70, 130, space, Options{})
				if err != nil {
					t.Fatal(err)
				}
				compare(t, got, magick.Convert(t, m, "-define", "modulate:colorspace="+space.String(), "-modulate", "110,70,130"), 1e-6)
			})
		}
	}
}

// TestPalette examines that an operation also changes the colors of the palette.
func TestPalette(t *testing.T) {
	m, err := Reduce(scene(t, 40, 30, raster.SRGB), ReduceOptions{Colors: 9, Dither: NoDither})
	if err != nil {
		t.Fatal(err)
	}
	solarized, err := Solarize(m, 30000, 0)
	if err != nil {
		t.Fatal(err)
	}
	for name, got := range map[string]*raster.Image{
		"level": Level(m, Range{Black: 9000, White: 40000}, 0), "negate": Negate(m, false, 0), "gray": Negate(m, true, 0),
		"contrast": Contrast(m, true), "equalize": Equalize(m, 0), "solarize": solarized,
	} {
		if !got.Has(raster.Index) {
			t.Fatalf("%s: the palette is missing", name)
		}
		for p := got.Pix; len(p) > 0; p = p[4:] {
			if c := got.Palette[int(p[3])]; c.Red != p[0] || c.Green != p[1] || c.Blue != p[2] {
				t.Fatalf("%s: the pixel %v has the color %v in the palette", name, p[:3], c)
			}
		}
	}
}

// BenchmarkOperations measures typical operations with a color image.
func BenchmarkOperations(b *testing.B) {
	m := scene(b, 1920, 1080, raster.SRGB)
	for name, work := range map[string]func() (*raster.Image, error){
		"add":      func() (*raster.Image, error) { return Evaluate(m, OpAdd, 1000, EvaluateOptions{}) },
		"gamma":    func() (*raster.Image, error) { return Gamma(m, 1.7, 0) },
		"level":    func() (*raster.Image, error) { return Level(m, Range{Black: 1000, White: 50000}, 0), nil },
		"equalize": func() (*raster.Image, error) { return Equalize(m, 0), nil },
		"modulate": func() (*raster.Image, error) { return Modulate(m, 110, 90, 100, raster.HSL, Options{}) },
		"sigmoid":  func() (*raster.Image, error) { return SigmoidalContrast(m, 5, raster.Max/2, false, 0), nil },
		"matrix": func() (*raster.Image, error) {
			return ColorMatrix(m, [][]float64{{0.5, 0.2, 0.3}, {0.1, 0.8, 0.1}, {0.2, 0.2, 0.6}})
		},
	} {
		b.Run(name, func(b *testing.B) {
			for b.Loop() {
				if _, err := work(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

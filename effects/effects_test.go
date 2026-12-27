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

package effects

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// work is an effect with fixed parameters.
type work func(*raster.Image, Options) (*raster.Image, error)

// TestEffects compares the effects with the C program.
func TestEffects(t *testing.T) {
	magick := reftest.Find(t)
	seed := uint64(42)
	list := map[string]work{
		"-enhance": Enhance,
	}
	for _, v := range []float64{0.3, 1.5, 4} {
		list[fmt.Sprint("-blue-shift ", v)] = func(m *raster.Image, _ Options) (*raster.Image, error) { return BlueShift(m, v) }
	}
	for _, v := range []float64{0, 40, -200, 1000} {
		list[fmt.Sprint("-swirl ", v)] = func(m *raster.Image, o Options) (*raster.Image, error) { return Swirl(m, v, o) }
	}
	for _, v := range []float64{0, 0.5, -1, 3} {
		list[fmt.Sprint("-implode ", v)] = func(m *raster.Image, o Options) (*raster.Image, error) { return Implode(m, v, o) }
	}
	for _, v := range [][2]float64{{4, 20}, {-3.3, 11}, {0, 1}, {2, 0}} {
		list[fmt.Sprintf("-wave %vx%v", v[0], v[1])] = func(m *raster.Image, o Options) (*raster.Image, error) { return Wave(m, v[0], v[1], o) }
	}
	for _, v := range []float64{0, 1, 5} {
		list[fmt.Sprint("-spread ", v)] = func(m *raster.Image, o Options) (*raster.Image, error) { return Spread(m, v, o) }
	}
	for _, v := range [][2]float64{{30, 30}, {120, 45}, {0, 0}, {200, 90}, {10, -20}} {
		list[fmt.Sprintf("-shade %vx%v", v[0], v[1])] = func(m *raster.Image, o Options) (*raster.Image, error) {
			return Shade(m, true, Light{v[0], v[1]}, o)
		}
	}
	for _, v := range [][2]int{{3, 5}, {11, 2}, {0, 4}, {5, 0}} {
		for sign, sunk := range map[string]bool{"-": false, "+": true} {
			list[fmt.Sprintf("%sraise %vx%v", sign, v[0], v[1])] = func(m *raster.Image, o Options) (*raster.Image, error) {
				return Raise(m, v[0], v[1], sunk, o)
			}
		}
	}
	for _, v := range [][4]float64{{80, 1, 4, 4}, {50, 2.3, -3, 7}, {150, 0, 0, 0}} {
		list[fmt.Sprintf("-shadow %vx%v%+g%+g", v[0], v[1], v[2], v[3])] = func(m *raster.Image, o Options) (*raster.Image, error) {
			return Shadow(m, v[0], v[1], int(v[2]), int(v[3]), o)
		}
	}
	for _, v := range [][2]float64{{0, 1}, {2, 0.7}, {1, 0}} {
		list[fmt.Sprintf("-charcoal %vx%v", v[0], v[1])] = func(m *raster.Image, o Options) (*raster.Image, error) { return Charcoal(m, v[0], v[1], o) }
	}
	for _, v := range [][3]float64{{0, 1, 0}, {0, 3, 120}, {4, 2, -45}, {2, 0, 90}} {
		text := fmt.Sprintf("%vx%v%+g", v[0], v[1], v[2])
		list["-motion-blur "+text] = func(m *raster.Image, o Options) (*raster.Image, error) { return MotionBlur(m, v[0], v[1], v[2], o) }
		list["-sketch "+text] = func(m *raster.Image, o Options) (*raster.Image, error) { return Sketch(m, v[0], v[1], v[2], o) }
	}
	for _, v := range []float64{0, 5, -30, 300} {
		list[fmt.Sprint("-rotational-blur ", v)] = func(m *raster.Image, o Options) (*raster.Image, error) { return RotationalBlur(m, v, o) }
	}
	for _, v := range [][2]float64{{1, 0}, {3, 0}, {0, 1.2}} {
		list[fmt.Sprintf("-paint %vx%v", v[0], v[1])] = func(m *raster.Image, o Options) (*raster.Image, error) { return Paint(m, v[0], v[1], o) }
	}

	for _, v := range [][3]float64{{0, 1, 20000}, {2, 0.8, 9000}, {1, 0, 0}, {3, 2, 70000}} {
		list[fmt.Sprintf("-selective-blur %vx%v%+g", v[0], v[1], v[2])] = func(m *raster.Image, o Options) (*raster.Image, error) {
			return SelectiveBlur(m, v[0], v[1], v[2], o)
		}
	}
	for _, v := range [][4]float64{{5, 5, 30, 2}, {4, 3, 100, 1}, {0, 1, 5, 5}} {
		list[fmt.Sprintf("-bilateral-blur %vx%v%+g%+g", v[0], v[1], v[2], v[3])] = func(m *raster.Image, o Options) (*raster.Image, error) {
			return BilateralBlur(m, BilateralOptions{int(v[0]), int(v[1]), v[2], v[3]}, o)
		}
	}
	for _, v := range [][2]float64{{1, 0.5}, {3, 1.5}, {0, 1}} {
		list[fmt.Sprintf("-kuwahara %vx%v", v[0], v[1])] = func(m *raster.Image, o Options) (*raster.Image, error) { return Kuwahara(m, v[0], v[1], o) }
	}
	for _, v := range [][2]float64{{10, 50}, {100, 20}, {0, 12.5}, {2000, 30}} {
		list[fmt.Sprintf("-local-contrast %vx%v", v[0], v[1])] = func(m *raster.Image, o Options) (*raster.Image, error) {
			return LocalContrast(m, v[0], v[1], o)
		}
	}
	for _, v := range [][2]float64{{10000, 0}, {30000, 0.4}, {500, 1}} {
		list[fmt.Sprintf("-wavelet-denoise %vx%v", v[0], v[1])] = func(m *raster.Image, _ Options) (*raster.Image, error) {
			return WaveletDenoise(m, v[0], v[1])
		}
	}
	for _, v := range [][4]float64{{0, 1, 1, 0}, {3, 2, 0, 0}, {0, 3, -5, 0}, {0, 1, 0, 0}} {
		list[fmt.Sprintf("-vignette %vx%v%+g%+g", v[0], v[1], v[2], v[3])] = func(m *raster.Image, o Options) (*raster.Image, error) {
			return Vignette(m, v[0], v[1], int(v[2]), int(v[3]), o)
		}
	}
	list["-despeckle"] = Despeckle
	for _, v := range [][2]float64{{0, 1}, {2, 0.6}, {3, 4}, {1, 0}} {
		text := fmt.Sprintf(" %vx%v", v[0], v[1])
		list["-adaptive-blur"+text] = func(m *raster.Image, o Options) (*raster.Image, error) { return AdaptiveBlur(m, v[0], v[1], o) }
		list["-adaptive-sharpen"+text] = func(m *raster.Image, o Options) (*raster.Image, error) { return AdaptiveSharpen(m, v[0], v[1], o) }
	}

	images := reftest.Kinds(t, 37, 26)
	images["large"] = reftest.Noise(t, 70, 65, raster.SRGB, raster.Alpha)
	images["high"] = reftest.Noise(t, 19, 31, raster.SRGB)
	images["CMYK"] = reftest.Noise(t, 25, 25, raster.CMYK, raster.Alpha)
	images["small"] = reftest.Noise(t, 2, 1, raster.SRGB)
	// These effects do not use the alpha values for the channels that are not selected. The port always uses them.
	moves := []string{"-implode", "-kuwahara", "-spread", "-swirl", "-wave"}
	for name, m := range images {
		for text, run := range list {
			for _, channels := range []raster.Selection{0, raster.Select(raster.Green, raster.Alpha)} {
				if option, _, _ := strings.Cut(text, " "); channels != 0 && m.Has(raster.Alpha) && slices.Contains(moves, option) {
					continue
				}
				t.Run(fmt.Sprintf("%s/%s/%d", text, name, channels), func(t *testing.T) {
					t.Parallel()
					args := []string{"-limit", "thread", "1", "-seed", "42"} // With more threads, the C program uses the same numbers several times.
					if channels != 0 {
						args = append(args, "-channel", "GA")
					}
					got, err := run(m, Options{Channels: channels, Seed: &seed})
					if err == ErrBevel {
						return
					}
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

// TestShadeColor compares the two results of [Shade]. The command line of ImageMagick has only the gray result.
func TestShadeColor(t *testing.T) {
	m := reftest.Noise(t, 20, 20, raster.SRGB)
	light := Light{Azimuth: 30, Elevation: 40}
	gray, err := Shade(m, true, light, Options{})
	if err != nil {
		t.Fatal(err)
	}
	color, err := Shade(m, false, light, Options{})
	if err != nil {
		t.Fatal(err)
	}
	for i, v := range color.Pix {
		if want := float64(gray.Pix[i]) * float64(m.Pix[i]) / raster.Max; math.Abs(float64(v)-want) > 0.01 {
			t.Fatalf("sample %d is %v, not %v", i, v, want)
		}
	}
}

// TestLimits makes sure that numbers that are too large give an error.
func TestLimits(t *testing.T) {
	m := reftest.Noise(t, 5, 5, raster.SRGB)
	for name, run := range map[string]work{
		"wave":       func(m *raster.Image, o Options) (*raster.Image, error) { return Wave(m, 1e18, 10, o) },
		"shadow":     func(m *raster.Image, o Options) (*raster.Image, error) { return Shadow(m, 80, math.Inf(1), 0, 0, o) },
		"rotational": func(m *raster.Image, o Options) (*raster.Image, error) { return RotationalBlur(m, 1e18, o) },
		"raise":      func(m *raster.Image, o Options) (*raster.Image, error) { return Raise(m, 3, 1, false, o) },
	} {
		if _, err := run(m, Options{}); err == nil {
			t.Errorf("%s gives no error", name)
		}
	}
}

// TestOutside compares the methods for the positions outside of the image and between the pixels with the C program.
func TestOutside(t *testing.T) {
	magick := reftest.Find(t)
	list := map[string]work{
		"-implode -2":               func(m *raster.Image, o Options) (*raster.Image, error) { return Implode(m, -2, o) },
		"-wave 5x9":                 func(m *raster.Image, o Options) (*raster.Image, error) { return Wave(m, 5, 9, o) },
		"-shade 40x40":              func(m *raster.Image, o Options) (*raster.Image, error) { return Shade(m, true, Light{40, 40}, o) },
		"-paint 2":                  func(m *raster.Image, o Options) (*raster.Image, error) { return Paint(m, 2, 0, o) },
		"-motion-blur 0x2+30":       func(m *raster.Image, o Options) (*raster.Image, error) { return MotionBlur(m, 0, 2, 30, o) },
		"-rotational-blur 9":        func(m *raster.Image, o Options) (*raster.Image, error) { return RotationalBlur(m, 9, o) },
		"-enhance":                  Enhance,
		"-selective-blur 0x1+30000": func(m *raster.Image, o Options) (*raster.Image, error) { return SelectiveBlur(m, 0, 1, 30000, o) },
		"-bilateral-blur 5x5+40+2": func(m *raster.Image, o Options) (*raster.Image, error) {
			return BilateralBlur(m, BilateralOptions{5, 5, 40, 2}, o)
		},
		"-kuwahara 2":            func(m *raster.Image, o Options) (*raster.Image, error) { return Kuwahara(m, 2, 1.5, o) },
		"-local-contrast 100x30": func(m *raster.Image, o Options) (*raster.Image, error) { return LocalContrast(m, 100, 30, o) },
	}
	backgrounds := map[string]raster.Color{
		"white": {Red: raster.Max, Green: raster.Max, Blue: raster.Max, Alpha: raster.Max},
		"none":  {}, "blue": {Blue: raster.Max, Alpha: raster.Max},
	}
	for name, m := range reftest.Kinds(t, 21, 17) {
		for text, run := range list {
			for _, virtual := range []transform.VirtualPixel{transform.VirtualBackground, transform.VirtualTransparent, transform.VirtualMirror} {
				for background, color := range backgrounds {
					for _, method := range []transform.Interpolation{transform.InterpolateCatrom, transform.InterpolateNearest} {
						t.Run(fmt.Sprint(text, name, virtual, background, method), func(t *testing.T) {
							t.Parallel()
							m := m.Clone()
							m.Background = color
							got, err := run(m, Options{Virtual: virtual, Interpolation: method})
							if err != nil {
								t.Fatal(err)
							}
							args := []string{"-background", background, "-virtual-pixel", virtual.String(), "-interpolate", method.String()}
							reftest.SamePixels(t, got, magick.Convert(t, m, append(args, strings.Fields(text)...)...), 1e-6)
						})
					}
				}
			}
		}
	}
}

// BenchmarkEffects measures the effects with a color image.
func BenchmarkEffects(b *testing.B) {
	m := reftest.Noise(b, 1920, 1080, raster.SRGB)
	for name, run := range map[string]work{
		"swirl":      func(m *raster.Image, o Options) (*raster.Image, error) { return Swirl(m, 90, o) },
		"wave":       func(m *raster.Image, o Options) (*raster.Image, error) { return Wave(m, 10, 100, o) },
		"shade":      func(m *raster.Image, o Options) (*raster.Image, error) { return Shade(m, false, Light{30, 30}, o) },
		"raise":      func(m *raster.Image, o Options) (*raster.Image, error) { return Raise(m, 20, 20, false, o) },
		"blue shift": func(m *raster.Image, _ Options) (*raster.Image, error) { return BlueShift(m, 1.5) },
		"shadow":     func(m *raster.Image, o Options) (*raster.Image, error) { return Shadow(m, 80, 3, 5, 5, o) },
		"charcoal":   func(m *raster.Image, o Options) (*raster.Image, error) { return Charcoal(m, 0, 1, o) },
		"sketch":     func(m *raster.Image, o Options) (*raster.Image, error) { return Sketch(m, 0, 10, 120, o) },
		"paint 2":    func(m *raster.Image, o Options) (*raster.Image, error) { return Paint(m, 2, 0, o) },
		"paint 10":   func(m *raster.Image, o Options) (*raster.Image, error) { return Paint(m, 10, 0, o) },
		"selective":  func(m *raster.Image, o Options) (*raster.Image, error) { return SelectiveBlur(m, 0, 1, 10000, o) },
		"bilateral": func(m *raster.Image, o Options) (*raster.Image, error) {
			return BilateralBlur(m, BilateralOptions{7, 7, 30, 3}, o)
		},
		"kuwahara":       func(m *raster.Image, o Options) (*raster.Image, error) { return Kuwahara(m, 3, 2.5, o) },
		"local contrast": func(m *raster.Image, o Options) (*raster.Image, error) { return LocalContrast(m, 10, 12.5, o) },
		"adaptive blur":  func(m *raster.Image, o Options) (*raster.Image, error) { return AdaptiveBlur(m, 0, 1, o) },
		"despeckle":      Despeckle,
		"wavelet":        func(m *raster.Image, _ Options) (*raster.Image, error) { return WaveletDenoise(m, 3000, 0) },
		"enhance":        Enhance,
		"motion":         func(m *raster.Image, o Options) (*raster.Image, error) { return MotionBlur(m, 0, 5, 30, o) },
		"vignette":       func(m *raster.Image, o Options) (*raster.Image, error) { return Vignette(m, 0, 10, 190, 108, o) },
		"rotational":     func(m *raster.Image, o Options) (*raster.Image, error) { return RotationalBlur(m, 5, o) },
	} {
		b.Run(name, func(b *testing.B) {
			for b.Loop() {
				if _, err := run(m, Options{}); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

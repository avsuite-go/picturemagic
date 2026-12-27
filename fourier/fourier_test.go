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

package fourier

import (
	"fmt"
	"math"
	"math/cmplx"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
)

// TestPlan compares the fast algorithms with the definition of the transform.
func TestPlan(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 2))
	for _, n := range []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 12, 15, 16, 25, 31, 32, 37, 49, 62, 74, 97, 120, 128, 289, 360} {
		values := make([]complex128, n)
		for i := range values {
			values[i] = complex(random.Float64(), random.Float64())
		}
		got := append([]complex128(nil), values...)
		p := newPlan(n)
		p.transform(got)
		for k, v := range got {
			want := 0i
			for i, value := range values {
				want += value * cmplx.Exp(complex(0, -2*math.Pi*float64(i*k%n)/float64(n)))
			}
			if cmplx.Abs(v-want) > 1e-11 {
				t.Fatalf("length %d: value %d is %v and not %v", n, k, v, want)
			}
		}
		p.inverse(got)
		for i, v := range got {
			if cmplx.Abs(v/complex(float64(n), 0)-values[i]) > 1e-13 {
				t.Fatalf("length %d: the inverse value %d is %v and not %v", n, i, v, values[i])
			}
		}
	}
}

// sizes are sizes with different factors. Some of them are odd.
var sizes = [][2]int{{1, 1}, {2, 2}, {9, 7}, {16, 12}, {37, 26}, {5, 40}}

// TestRoundTrip examines that the inverse transform gives the original image.
func TestRoundTrip(t *testing.T) {
	for _, size := range sizes {
		for kind, m := range reftest.Kinds(t, size[0], size[1]) {
			for _, o := range []Options{{}, {Cartesian: true}, {Normalize: NormalizeInverse}, {true, NormalizeInverse}} {
				first, second, err := Forward(m, o)
				if err != nil {
					t.Fatal(err)
				}
				got, err := Inverse(first, second, o)
				if err != nil {
					t.Fatal(err)
				}
				n := len(m.Channels())
				for y := range m.Height() {
					for i, want := range m.Row(y) {
						if v := got.Row(y)[i]; math.Abs(float64(v-want)) > 0.2 {
							t.Fatalf("%v %s %v: sample %d of row %d, channel %d is %v and not %v", size, kind, o, i/n, y, i%n, v, want)
						}
					}
				}
			}
		}
	}
}

// find returns the C program. It skips the test if the program does not have the library for the transform.
func find(t *testing.T) reftest.Program {
	program := reftest.Find(t)
	if !strings.Contains(string(program.Run(t, nil, "-version")), "fftw") {
		t.Skip("the C program does not have FFTW")
	}
	return program
}

// same compares the results. The tests always get 16 bits from the C program, thus the results must have the same depth.
func same(t *testing.T, got []*raster.Image, want []reftest.Image) {
	t.Helper()
	for _, m := range got {
		if m.Depth != 32 && len(got) == 2 {
			t.Errorf("the depth is %d", m.Depth)
		}
		m.Depth = 16
	}
	reftest.Same(t, got, want, 1e-6)
}

// kinds returns images of all kinds.
func kinds(t *testing.T, width, height int) map[string]*raster.Image {
	result := reftest.Kinds(t, width, height)
	result["ink"] = reftest.Noise(t, width, height, raster.CMYK, raster.Alpha)
	return result
}

// TestReference compares the transforms with the C program.
func TestReference(t *testing.T) {
	program := find(t)
	for _, size := range sizes {
		for kind, m := range kinds(t, size[0], size[1]) {
			for sign, cartesian := range map[string]bool{"-": false, "+": true} {
				for name, normalize := range map[string]Normalization{
					"forward": NormalizeForward, "inverse": NormalizeInverse, "none": NormalizeNone,
				} {
					t.Run(fmt.Sprint(size, kind, sign, name), func(t *testing.T) {
						t.Parallel()
						o := Options{cartesian, normalize}
						first, second, err := Forward(m, o)
						if err != nil {
							t.Fatal(err)
						}
						setting := "fourier:normalize=" + name
						same(t, []*raster.Image{first, second}, program.Apply(t, m, "-define", setting, sign+"fft"))
						// The inverse transform of images without a relation must also be the same.
						other := reftest.Noise(t, size[0], size[1], raster.SRGB)
						got, err := Inverse(m, other, o)
						if err != nil {
							t.Fatal(err)
						}
						same(t, []*raster.Image{got},
							program.ApplyList(t, []*raster.Image{m, other}, "-define", setting, sign+"ift"))
					})
				}
			}
		}
	}
}

// TestComplex compares the calculations with complex numbers with the C program.
func TestComplex(t *testing.T) {
	program := reftest.Find(t)
	list := kinds(t, 9, 7)
	small := reftest.Noise(t, 5, 12, raster.SRGB)
	for name, images := range map[string][]*raster.Image{
		"two":   {list["color"], small},
		"alpha": {list["color alpha"], list["gray alpha"]},
		"three": {list["gray"], list["color"], small},
		"four":  {list["color"], list["color alpha"], small, list["color"]},
		"ink":   {list["ink"], list["ink"], list["color"], list["ink"], small},
	} {
		for i, operator := range OperatorNames() {
			t.Run(name+"/"+operator, func(t *testing.T) {
				t.Parallel()
				first, second, err := Complex(images, Operator(i), ComplexOptions{Noise: 0.25})
				if err != nil {
					t.Fatal(err)
				}
				same(t, []*raster.Image{first, second},
					program.ApplyList(t, images, "-define", "complex:snr=0.25", "-complex", operator))
			})
		}
	}
}

// Benchmark measures the transforms.
func Benchmark(b *testing.B) {
	for _, size := range [][2]int{{1920, 1080}, {2048, 2048}, {1999, 1009}} {
		m := reftest.Noise(b, size[0], size[1], raster.SRGB)
		first, second, err := Forward(m, Options{})
		if err != nil {
			b.Fatal(err)
		}
		b.Run(fmt.Sprintf("Forward/%dx%d", size[0], size[1]), func(b *testing.B) {
			for b.Loop() {
				_, _, _ = Forward(m, Options{})
			}
		})
		b.Run(fmt.Sprintf("Inverse/%dx%d", size[0], size[1]), func(b *testing.B) {
			for b.Loop() {
				_, _ = Inverse(first, second, Options{})
			}
		})
	}
}

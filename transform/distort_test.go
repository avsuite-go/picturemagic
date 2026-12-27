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

package transform

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
)

// sizedPage has the arguments that give the page the size of the image. ImageMagick makes some results with a page of 0×0 pixels.
// This has the same meaning, but it is not the same in the comparison.
var sizedPage = []string{"-set", "page", "%wx%h%X%Y"}

// distorting returns the comparison of a distortion.
//
// Parameters:
//   - method: the method.
//   - args: the arguments of the method.
//   - options: the settings of the port.
//   - settings: the same settings for the C program.
func distorting(method Distortion, args string, options DistortOptions, settings ...string) comparison {
	option := "-distort"
	if options.Fit {
		option = "+distort"
	}
	var numbers []float64
	for _, text := range strings.FieldsFunc(args, func(r rune) bool { return r == ' ' || r == ',' }) {
		v, err := strconv.ParseFloat(text, 64)
		if err != nil {
			panic(err)
		}
		numbers = append(numbers, v)
	}
	if method == DistortResize { // The C program wants a geometry.
		args = strings.Replace(args, ",", "x", 1) + "!"
	}
	command := append(settings[:len(settings):len(settings)], option, method.String(), args)
	if method == DistortResize {
		command = append(command, sizedPage...)
	}
	return comparison{command, func(m *raster.Image) ([]*raster.Image, error) {
		return one(Distort(m, method, numbers, options))
	}}
}

// withBackground returns a comparison with a different background.
//
// Parameters:
//   - c: the comparison.
//   - name: the name of the color for the C program.
//   - color: the same color.
func withBackground(c comparison, name string, color raster.Color) comparison {
	return comparison{append([]string{"-background", name}, c.args...), func(m *raster.Image) ([]*raster.Image, error) {
		input := *m
		input.Metadata = m.Metadata.Clone()
		input.Background = color
		results, err := c.run(&input)
		for _, result := range results {
			result.Background = m.Background
		}
		return results, err
	}}
}

// distortArguments has arguments for each method. The images have 41×35 pixels.
var distortArguments = []struct {
	method Distortion
	args   []string
}{
	{DistortAffine, []string{"0,0 5,3.5", "0,0 5,3 40,0 38,9", "0,0 3,1 40,0 60,4 0,34 -5,50", "0,0 3,1 40,0 60,4 0,34 -5,50 40,34 55,57"}},
	{DistortRigidAffine, []string{"0,0 5,3 40,0 38,9", "0,0 3,1 40,0 60,4 0,34 -5,50"}},
	{DistortAffineProjection, []string{"0.9,0.3,-0.2,1.1,3,4", "2.5,0.1,0.4,0.3,0,0"}},
	{DistortScaleRotateTranslate, []string{"33", "0.7,-20", "10,12,140", "10,12,1.8,15", "10,12,1.8,0.4,15", "10,12,0.6,15,20,3", "10,12,1.8,0.4,15,1,2"}},
	{DistortPerspective, []string{"0,0 2,3 40,0 35,8 0,34 4,31 40,34 39,25", "0,0 10,20 40,0 30,20 0,34 0,34 40,34 40,34", "0,0 5,3"}},
	{DistortPerspectiveProjection, []string{"1.2,0.1,3,0.05,0.9,4,0.004,-0.003", "1,0,0,0,1,0,0.03,0.01"}},
	{DistortBilinearForward, []string{"0,0 2,3 40,0 35,8 0,34 4,31 40,34 39,25", "0,0 0,0 40,0 40,0 0,34 0,34 40,34 25,20"}},
	{DistortBilinearReverse, []string{"0,0 2,3 40,0 35,8 0,34 4,31 40,34 39,25"}},
	{DistortPolynomial, []string{
		"1 0,0 2,3 40,0 35,8 0,34 4,31", "1.5 0,0 2,3 40,0 35,8 0,34 4,31 40,34 39,25",
		"2 0,0 2,3 40,0 35,8 0,34 4,31 40,34 39,25 20,17 21,15 20,0 20,2 5,20 6,18",
	}},
	{DistortArc, []string{"60", "120,30", "400", "90,0,60", "90,180,60,10", "90,45,20,50"}},
	{DistortPolar, []string{"0", "-1", "15,3", "15,3,20,18", "15,3,20,18,-90,90"}},
	{DistortDePolar, []string{"0", "-1", "15,3", "15,3,20,18", "15,3,20,18,-90,90"}},
	{DistortBarrel, []string{"0.1,-0.2,0", "0.1,-0.2,0,1.1", "0.1,-0.2,0.1,10,12", "0,0.2,0.1,0.9,10,12", "0.1,0,0,1,0,0.1,0,0.9", "0.1,0,0,1,0,0.1,0,0.9,20,20"}},
	{DistortBarrelInverse, []string{"0.1,-0.2,0", "0,0.2,0.1,0.9,10,12", "0.1,0,0,1,0,0.1,0,0.9,20.5,17.5"}},
	{DistortCylinder2Plane, []string{"60", "110"}},
	{DistortPlane2Cylinder, []string{"60", "110"}},
	{DistortShepards, []string{"10,10 15,12", "10,10 15,12 30,30 28,33 5,30 5,30"}},
	{DistortResize, []string{"20,50", "80,13"}},
}

// TestDistort compares all methods for all kinds of images.
func TestDistort(t *testing.T) {
	var comparisons []comparison
	for _, c := range distortArguments {
		for _, args := range c.args {
			for _, fit := range []bool{false, true} {
				comparisons = append(comparisons, distorting(c.method, args, DistortOptions{Fit: fit}))
			}
		}
	}
	for _, page := range pages {
		compare(t, 41, 35, page, 0, comparisons)
	}
}

// TestDistortOptions compares the settings that change the area of the result.
func TestDistortOptions(t *testing.T) {
	red, clear := red, raster.Color{Red: raster.Max, Alpha: 0x8080}
	viewport := func(text string) func(geometry.Rect) geometry.Rect {
		return func(area geometry.Rect) geometry.Rect {
			geometry.Absolute(text, &area)
			return area
		}
	}
	var comparisons []comparison
	for _, c := range distortArguments {
		if c.method == DistortResize {
			continue
		}
		args := c.args[len(c.args)-1]
		comparisons = append(comparisons,
			distorting(c.method, args, DistortOptions{Scale: 2, Matte: &red}, "-define", "distort:scale=2", "-mattecolor", "red"),
			distorting(c.method, args, DistortOptions{Scale: 0.4, Fit: true, Matte: &clear}, "-define", "distort:scale=0.4", "-mattecolor", "#ff000080"),
			distorting(c.method, args, DistortOptions{Viewport: viewport("60x20-5-3")}, "-define", "distort:viewport=60x20-5-3"),
			distorting(c.method, args, DistortOptions{Viewport: viewport("30x40"), Fit: true}, "-define", "distort:viewport=30x40"),
		)
	}
	comparisons = append(comparisons, distorting(DistortShepards, "10,10 15,12 30,30 28,33", DistortOptions{Power: 5}, "-define", "shepards:power=5"))
	compare(t, 41, 35, raster.Page{}, 0, comparisons)
}

// TestVirtualPixels compares the colors outside of the image.
func TestVirtualPixels(t *testing.T) {
	var comparisons []comparison
	for virtual := range VirtualPixel(len(virtualPixels)) {
		if virtual == VirtualUnknown || virtual == VirtualRandom {
			continue
		}
		for _, args := range []string{"20,17,0.2,20", "20,17,0.005,20", "0,0,0.9,0,60,40"} {
			c := distorting(DistortScaleRotateTranslate, args, DistortOptions{Virtual: virtual}, "-virtual-pixel", virtual.String())
			comparisons = append(comparisons, c, withBackground(c, "red", red), withBackground(c, "none", none))
		}
	}
	compare(t, 41, 35, raster.Page{}, 0, comparisons)
}

// TestInterpolation compares the methods to calculate a color between the pixels.
func TestInterpolation(t *testing.T) {
	var comparisons []comparison
	for method := InterpolateAverage; int(method) < len(interpolations); method++ {
		options := DistortOptions{Interpolation: method, Filter: FilterOptions{Filter: FilterPoint}}
		comparisons = append(comparisons, distorting(DistortScaleRotateTranslate, "1.4,20", options, "-filter", "Point", "-interpolate", method.String()))
		for _, size := range [][2]int{{97, 80}, {20, 25}, {41, 35}} {
			comparisons = append(comparisons, resizing(size, func(m *raster.Image, width, height int) (*raster.Image, error) {
				return InterpolativeResize(m, width, height, method)
			}, "-interpolate", method.String(), "-interpolative-resize"))
		}
	}
	comparisons = append(comparisons, resizing([2]int{97, 80}, AdaptiveResize, "-adaptive-resize"))
	compare(t, 41, 35, raster.Page{}, 0, comparisons)
}

// TestDistortFilters compares the filters for an area.
func TestDistortFilters(t *testing.T) {
	var comparisons []comparison
	for f := FilterPoint; int(f) < len(filters); f++ {
		for _, args := range []string{"0.4,20", "2.4,20"} {
			comparisons = append(comparisons, distorting(DistortScaleRotateTranslate, args,
				DistortOptions{Filter: FilterOptions{Filter: f}}, "-filter", f.String()))
		}
	}
	compareImage(t, reftest.Find(t), "", reftest.Noise(t, 41, 35, raster.SRGB, raster.Alpha), 0, comparisons)
}

// TestRotate compares the rotation and the shear.
func TestRotate(t *testing.T) {
	var comparisons []comparison
	add := func(c comparison) {
		comparisons = append(comparisons, c, withBackground(c, "red", red), withBackground(c, "none", none))
	}
	for _, degrees := range []float64{0, 1, 30, 45, -45, 46, 90, -90, 135.5, 180, 271, 360, 725, -1000.25} {
		add(comparison{[]string{"-rotate", fmt.Sprint(degrees)}, func(m *raster.Image) ([]*raster.Image, error) {
			return one(Rotate(m, degrees, DistortOptions{}))
		}})
	}
	for _, d := range [][2]float64{{20, 0}, {0, 20}, {-30, 10}, {60, -50}, {0, 0}, {80, 80}, {200, 1}} {
		args := []string{"-shear", fmt.Sprintf("%gx%g", d[0], d[1])}
		if d != [2]float64{} {
			args = append(args, sizedPage...)
		}
		add(comparison{args, func(m *raster.Image) ([]*raster.Image, error) {
			return one(Shear(m, d[0], d[1]))
		}})
	}
	for _, page := range pages {
		compare(t, 41, 35, page, 0, comparisons)
	}
}

// TestDistortErrors makes sure that wrong arguments give an error and do not stop the program.
func TestDistortErrors(t *testing.T) {
	m := reftest.Noise(t, 8, 6, raster.SRGB)
	for method := range Distortion(len(distortions)) {
		for _, args := range [][]float64{{math.NaN()}, {math.Inf(1)}, make([]float64, 21)} {
			if _, err := Distort(m, method, args, DistortOptions{}); err == nil {
				t.Errorf("%v %v: no error", method, args)
			} else if err != nil && !errors.Is(err, ErrArguments) && !errors.Is(err, raster.ErrSize) {
				t.Errorf("%v %v: the error is %v", method, args, err)
			}
		}
		// These numbers are possible, but the positions are far away.
		for _, args := range [][]float64{{1e300}, {1e300, -1e300}, {0, 0, 1e300, 1e300}, {1e300, 0, 0, 1e300, 1e300, 1e300}} {
			for virtual := range VirtualPixel(len(virtualPixels)) {
				if _, err := Distort(m, method, args, DistortOptions{Virtual: virtual}); err != nil && !errors.Is(err, ErrArguments) && !errors.Is(err, raster.ErrSize) {
					t.Errorf("%v %v: the error is %v", method, args, err)
				}
			}
		}
	}
	for _, options := range []DistortOptions{{Scale: 0.01}, {Scale: math.NaN()}, {Power: -1}, {Power: math.NaN()}} {
		if _, err := Distort(m, DistortShepards, make([]float64, 4), options); !errors.Is(err, ErrArguments) {
			t.Errorf("%v: the error is %v", options, err)
		}
	}
	for _, v := range []float64{math.NaN(), math.Inf(1), 90} {
		if _, err := Shear(m, v, 0); !errors.Is(err, ErrArguments) {
			t.Errorf("shear by %v: the error is %v", v, err)
		}
	}
	if _, err := Rotate(m, math.Inf(-1), DistortOptions{}); !errors.Is(err, ErrArguments) {
		t.Errorf("the error is %v", err)
	}
}

// TestRandom makes sure that [VirtualRandom] uses only the pixels of the image.
func TestRandom(t *testing.T) {
	m := reftest.Noise(t, 5, 4, raster.GRAY)
	s, err := newSource(m, VirtualRandom, false, false)
	if err != nil {
		t.Fatal(err)
	}
	found := map[float32]bool{}
	for i := range 1000 {
		found[s.at(-1, i)[0]] = true
	}
	if len(found) < 10 || len(found) > len(m.Pix) {
		t.Errorf("%d different pixels", len(found))
	}
}

// TestParseMethods makes sure that each name has its method.
func TestParseMethods(t *testing.T) {
	for v := range VirtualPixel(len(virtualPixels)) {
		if got, known := ParseVirtualPixel(v.String()); got != v || !known {
			t.Errorf("%v gives %v, %v", v, got, known)
		}
	}
	for v := range Interpolation(len(interpolations)) {
		if got, known := ParseInterpolation(v.String()); got != v || !known {
			t.Errorf("%v gives %v, %v", v, got, known)
		}
	}
	for v := range Distortion(len(distortions)) {
		if got, known := ParseDistortion(v.String()); got != v || !known {
			t.Errorf("%v gives %v, %v", v, got, known)
		}
	}
	a, _ := ParseVirtualPixel("None")
	b, _ := ParseInterpolation("average-4")
	c, _ := ParseDistortion("SRT")
	if _, known := ParseDistortion("x"); a != VirtualTransparent || b != InterpolateAverage || c != DistortScaleRotateTranslate || known {
		t.Errorf("the other names give %v, %v, %v", a, b, c)
	}
}

// TestSpaces compares operations that add a color to images in different color spaces.
func TestSpaces(t *testing.T) {
	program := reftest.Find(t)
	extent := area("-extent", func(m *raster.Image, width, height, x, y int) (*raster.Image, error) {
		return Extent(m, width, height, x, y, m.Background)
	}, 60, 50, -5, -6)
	turn := distorting(DistortScaleRotateTranslate, "20", DistortOptions{})
	tiles := distorting(DistortScaleRotateTranslate, "0.3,20", DistortOptions{Virtual: VirtualHorizontalTile}, "-virtual-pixel", "HorizontalTile")
	horizon := distorting(DistortPerspectiveProjection, "1,0,0,0,1,0,0.03,0.01", DistortOptions{})
	rotate := comparison{[]string{"-rotate", "20"}, func(m *raster.Image) ([]*raster.Image, error) {
		return one(Rotate(m, 20, DistortOptions{}))
	}}
	shear := comparison{append([]string{"-shear", "20x10"}, sizedPage...), func(m *raster.Image) ([]*raster.Image, error) {
		return one(Shear(m, 20, 10))
	}}
	for _, space := range []raster.Colorspace{raster.CMYK, raster.RGB, raster.LinearGRAY} {
		for _, more := range [][]raster.Channel{nil, {raster.Alpha}} {
			var comparisons []comparison
			for _, c := range []comparison{extent, turn, tiles, horizon, rotate, shear} {
				comparisons = append(comparisons, c, withBackground(c, "red", red), withBackground(c, "#7f7f7f", raster.Color{Red: 0x7f7f, Green: 0x7f7f, Blue: 0x7f7f, Alpha: raster.Max}))
			}
			compareImage(t, program, fmt.Sprint(space, more), reftest.Noise(t, 41, 35, space, more...), 0, comparisons)
		}
	}
}

// BenchmarkDistort measures the operations that calculate the position of each pixel, for an image of 1920×1080 pixels.
func BenchmarkDistort(b *testing.B) {
	m := reftest.Noise(b, 1920, 1080, raster.SRGB)
	distort := func(method Distortion, o DistortOptions, args ...float64) func() (*raster.Image, error) {
		return func() (*raster.Image, error) { return Distort(m, method, args, o) }
	}
	for _, c := range []struct {
		name string
		run  func() (*raster.Image, error)
	}{
		{"Rotate", func() (*raster.Image, error) { return Rotate(m, 20, DistortOptions{}) }},
		{"Shear", func() (*raster.Image, error) { return Shear(m, 20, 10) }},
		{"Half", distort(DistortScaleRotateTranslate, DistortOptions{}, 0.5, 20)},
		{"Perspective", distort(DistortPerspective, DistortOptions{}, 0, 0, 100, 50, 1920, 0, 1800, 0, 0, 1080, 0, 1000, 1920, 1080, 1900, 1080)},
		{"Polar", distort(DistortPolar, DistortOptions{}, 0)},
		{"Barrel", distort(DistortBarrel, DistortOptions{}, 0.1, 0.1, 0)},
		{"PointFilter", distort(DistortScaleRotateTranslate, DistortOptions{Filter: FilterOptions{Filter: FilterPoint}}, 20)},
		{"InterpolativeResize", func() (*raster.Image, error) { return InterpolativeResize(m, 800, 450, InterpolateBilinear) }},
	} {
		b.Run(c.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if _, err := c.run(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

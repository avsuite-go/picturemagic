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
	"slices"
	"testing"

	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
)

// red and none are colors for new areas.
var (
	red  = raster.Color{Red: raster.Max, Alpha: raster.Max}
	none = raster.Color{}
)

// one makes a list from the result of a function with one image. The error [ErrOutside] is correct if there is also an image.
func one(m *raster.Image, err error) ([]*raster.Image, error) {
	if m == nil {
		return nil, err
	}
	if errors.Is(err, ErrOutside) {
		err = nil
	}
	return []*raster.Image{m}, err
}

// comparison is an operation of the port and the arguments for the same operation of the C program.
type comparison struct {
	args []string
	run  func(m *raster.Image) ([]*raster.Image, error)
}

// name returns a name for a test.
func (c comparison) name() string { return fmt.Sprint(c.args) }

// compare runs the operations with all kinds of images and compares the results with the C program.
//
// Parameters:
//   - width, height: the size of the images.
//   - page: the page of the images.
//   - tolerance: the permitted difference of a sample.
//   - comparisons: the operations.
func compare(t *testing.T, width, height int, page raster.Page, tolerance float64, comparisons []comparison) {
	program := reftest.Find(t)
	for kind, m := range reftest.Kinds(t, width, height) {
		m.Page = page
		compareImage(t, program, fmt.Sprint(kind, page), m, tolerance, comparisons)
	}
}

// compareImage compares the results for one image with the C program.
//
// Parameters:
//   - program: the C program.
//   - kind: the name of the image.
//   - m: the image.
//   - tolerance, comparisons: refer to [compare].
func compareImage(t *testing.T, program reftest.Program, kind string, m *raster.Image, tolerance float64, comparisons []comparison) {
	for _, c := range comparisons {
		t.Run(kind+c.name(), func(t *testing.T) {
			t.Parallel()
			before := slices.Clone(m.Pix)
			got, err := c.run(m)
			if errors.Is(err, ErrOutside) { // The C program shows a warning and keeps the image.
				got, err = []*raster.Image{m}, nil
			}
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(before, m.Pix) {
				t.Error("the operation changed its input")
			}
			reftest.Same(t, got, program.Apply(t, m, c.args...), tolerance)
		})
	}
}

// pages has an image that covers its page, and images at different positions on a page.
var pages = []raster.Page{{}, {Width: 60, Height: 50, X: 7, Y: 5}, {Width: 30, Height: 20, X: -4, Y: -3}}

// area returns an operation with the arguments of an option in the usual order.
//
// Parameters:
//   - option: the name of the option.
//   - run: the function of the port.
//   - width, height, x, y: the arguments.
func area(option string, run func(m *raster.Image, width, height, x, y int) (*raster.Image, error), width, height, x, y int) comparison {
	return comparison{[]string{option, fmt.Sprintf("%dx%d%+d%+d", width, height, x, y)}, func(m *raster.Image) ([]*raster.Image, error) {
		return one(run(m, width, height, x, y))
	}}
}

// TestTurn compares all operations that move full pixels.
func TestTurn(t *testing.T) {
	single := func(run func(*raster.Image) (*raster.Image, error), args ...string) comparison {
		return comparison{args, func(m *raster.Image) ([]*raster.Image, error) { return one(run(m)) }}
	}
	quarter := func(turns int, degrees string) comparison {
		return single(func(m *raster.Image) (*raster.Image, error) { return Quarter(m, turns) }, "-rotate", degrees)
	}
	roll := func(x, y int) comparison {
		return single(func(m *raster.Image) (*raster.Image, error) { return Roll(m, x, y) }, "-roll", fmt.Sprintf("%+d%+d", x, y))
	}
	for _, page := range pages {
		compare(t, 41, 35, page, 0, []comparison{
			single(Flip, "-flip"), single(Flop, "-flop"), single(Transpose, "-transpose"), single(Transverse, "-transverse"),
			quarter(0, "0"), quarter(1, "90"), quarter(2, "180"), quarter(3, "270"), quarter(-1, "-90"), quarter(5, "450"),
			roll(0, 0), roll(3, 5), roll(-3, -40), roll(100, 0),
		})
	}
}

// TestAutoOrient compares the result for each orientation.
func TestAutoOrient(t *testing.T) {
	program := reftest.Find(t)
	for orientation := raster.OrientationUnknown; orientation <= raster.LeftBottom; orientation++ {
		m := reftest.Noise(t, 9, 5, raster.SRGB)
		m.Orientation = orientation
		compareImage(t, program, orientation.String(), m, 0, []comparison{
			{[]string{"-auto-orient"}, func(m *raster.Image) ([]*raster.Image, error) { return one(AutoOrient(m)) }},
		})
	}
}

// TestCrop compares areas inside, at the edges and outside of the image, and also tiles.
func TestCrop(t *testing.T) {
	var comparisons []comparison
	for _, a := range [][4]int{
		{10, 8, 3, 4}, {10, 8, 0, 0}, {10, 8, -3, -4}, {100, 100, 5, 5}, {0, 0, 5, 6}, {0, 7, 10, 10}, {10, 10, 38, 33}, {5, 5, 200, 200},
		{5, 5, -20, 0}, {41, 35, 0, 0},
	} {
		comparisons = append(comparisons, area("-crop", Crop, a[0], a[1], a[2], a[3]))
	}
	tiles := func(argument string, run func(m *raster.Image) ([]*raster.Image, error)) {
		comparisons = append(comparisons, comparison{[]string{"-crop", argument}, run})
	}
	for _, size := range [][2]int{{10, 9}, {41, 0}, {0, 35}, {100, 100}, {20, 100}} {
		tiles(fmt.Sprintf("%dx%d", size[0], size[1]), func(m *raster.Image) ([]*raster.Image, error) { return Tiles(m, size[0], size[1]) })
	}
	for _, a := range [][4]int{{3, 2, 0, 0}, {4, 4, 3, 2}, {4, 4, -3, -2}, {2, 3, 1, -1}, {50, 1, 0, 0}} {
		for _, outside := range []bool{false, true} {
			argument := fmt.Sprintf("%dx%d%+d%+d@", a[0], a[1], a[2], a[3])
			if outside {
				argument += "!"
			}
			tiles(argument, func(m *raster.Image) ([]*raster.Image, error) { return Split(m, a[0], a[1], a[2], a[3], outside) })
		}
	}
	for _, page := range pages {
		compare(t, 41, 35, page, 0, comparisons)
	}
}

// TestCut compares the operations that remove a part of an image.
func TestCut(t *testing.T) {
	comparisons := []comparison{area("-shave", func(m *raster.Image, width, height, _, _ int) (*raster.Image, error) {
		return Shave(m, width, height)
	}, 4, 7, 0, 0)}
	for _, a := range [][4]int{{10, 8, 3, 4}, {10, 0, 3, 4}, {0, 8, 0, 0}, {10, 8, -3, -4}, {30, 30, 38, 30}, {5, 5, 41, 35}} {
		comparisons = append(comparisons, area("-chop", Chop, a[0], a[1], a[2], a[3]))
	}
	for _, page := range pages {
		compare(t, 41, 35, page, 0, comparisons)
	}
}

// TestExtent compares the operations that add an area with a color.
func TestExtent(t *testing.T) {
	var comparisons []comparison
	for name, color := range map[string]raster.Color{"white": raster.White, "red": red, "none": none} {
		add := func(option string, run func(*raster.Image, int, int, int, int, raster.Color) (*raster.Image, error), width, height, x, y int) {
			c := area(option, func(m *raster.Image, width, height, x, y int) (*raster.Image, error) {
				return run(m, width, height, x, y, color)
			}, width, height, x, y)
			c.args = append([]string{"-background", name}, c.args...)
			comparisons = append(comparisons, c)
		}
		for _, a := range [][4]int{{60, 50, -5, -6}, {20, 20, 5, 5}, {50, 20, 3, -3}, {10, 10, 100, 100}} {
			add("-extent", Extent, a[0], a[1], a[2], a[3])
		}
		for _, a := range [][4]int{{5, 6, 7, 8}, {5, 0, 41, 0}, {5, 6, -2, -3}, {5, 6, 100, 43}, {0, 6, 0, 35}} {
			add("-splice", Splice, a[0], a[1], a[2], a[3])
		}
	}
	for _, page := range pages {
		compare(t, 41, 35, page, 0, comparisons)
	}
}

// framed returns a kind of image with an edge in one color, and with a few different pixels in the edge.
//
// Parameters:
//   - m: the image. The function changes it.
func framed(m *raster.Image) *raster.Image {
	n := len(m.Channels())
	for y := range m.Height() {
		for x := range m.Width() {
			p := m.Row(y)[x*n : x*n+n]
			switch {
			case x == 2 && y%9 == 4 || y == 30 && x == 20: // Almost the same color.
				for i := range p {
					p[i] = 21000
				}
			case x < 6 || y < 4 || x > 31 || y > 29:
				for i := range p {
					p[i] = 20000
				}
			}
		}
	}
	return m
}

// TestTrim compares the methods to find an edge.
func TestTrim(t *testing.T) {
	white := raster.White
	cases := []struct {
		args    []string
		options TrimOptions
	}{
		{nil, TrimOptions{}},
		{[]string{"-fuzz", "5%"}, TrimOptions{Fuzz: 0.05 * raster.Max}},
		{[]string{"-fuzz", "60%"}, TrimOptions{Fuzz: 0.6 * raster.Max}},
		{[]string{"-define", "trim:edges=north,west"}, TrimOptions{Edges: North | West}},
		{[]string{"-define", "trim:edges=east,south"}, TrimOptions{Edges: East | South}},
		{[]string{"-define", "trim:percent-background=0%"}, TrimOptions{Background: &TrimBackground{Percent: 0}}},
		{[]string{"-define", "trim:percent-background=95%"}, TrimOptions{Background: &TrimBackground{Percent: 95}}},
		{[]string{"-fuzz", "5%", "-define", "trim:percent-background=100%"},
			TrimOptions{Fuzz: 0.05 * raster.Max, Background: &TrimBackground{Percent: 100}}},
		{[]string{"-define", "trim:percent-background=50%", "-define", "trim:background-color=white"},
			TrimOptions{Background: &TrimBackground{Percent: 50, Color: &white}}},
	}
	var comparisons []comparison
	add := func(args []string, options TrimOptions) {
		comparisons = append(comparisons, comparison{slices.Concat(args, []string{"-trim"}), func(m *raster.Image) ([]*raster.Image, error) {
			return one(Trim(m, options))
		}})
	}
	for _, c := range cases {
		add(c.args, c.options)
	}
	for gravity := geometry.NorthWest; gravity <= geometry.SouthEast; gravity++ {
		add([]string{"-fuzz", "5%", "-gravity", gravity.String(), "-define", "trim:minSize=33x31"},
			TrimOptions{Fuzz: 0.05 * raster.Max, Gravity: gravity, MinWidth: 33, MinHeight: 31})
	}
	program := reftest.Find(t)
	for kind, m := range reftest.Kinds(t, 41, 35) {
		for _, page := range pages {
			frame, err := Quarter(m, 0)
			if err != nil {
				t.Fatal(err)
			}
			frame.Page = page
			compareImage(t, program, fmt.Sprint(kind, page), framed(frame), 0, comparisons)
		}
	}
	for _, size := range [][2]int{{1, 1}, {5, 1}, {1, 6}, {7, 7}} { // Images with one color.
		m, err := raster.New(size[0], size[1], raster.SRGB)
		if err != nil {
			t.Fatal(err)
		}
		compareImage(t, program, fmt.Sprint(size), m, 0, comparisons[:9])
	}
}

// TestErrors makes sure that impossible areas give an error and do not stop the program.
func TestErrors(t *testing.T) {
	m := reftest.Noise(t, 4, 3, raster.SRGB)
	const most, least = int(^uint(0) >> 1), -int(^uint(0)>>1) - 1
	for i, run := range []func() (*raster.Image, error){
		func() (*raster.Image, error) { return Crop(m, 2, 2, 4, 0) },
		func() (*raster.Image, error) { return Crop(m, most, most, most, least) },
		func() (*raster.Image, error) { return Shave(m, 2, 0) },
		func() (*raster.Image, error) { return Shave(m, most, 0) },
		func() (*raster.Image, error) { return Shave(m, -1, 0) },
		func() (*raster.Image, error) { return Chop(m, 9, 9, 0, 0) },
		func() (*raster.Image, error) { return Chop(m, 1, 1, most, 0) },
		func() (*raster.Image, error) { return Chop(m, 1, 1, least, 0) },
		func() (*raster.Image, error) { return Splice(m, most, 1, 0, 0, red) },
		func() (*raster.Image, error) { return Splice(m, -1, 1, 0, 0, red) },
		func() (*raster.Image, error) { return Extent(m, 0, 1, 0, 0, red) },
	} {
		if _, err := run(); !errors.Is(err, ErrOutside) && !errors.Is(err, raster.ErrSize) {
			t.Errorf("case %d: the error is %v", i, err)
		}
	}
	for _, x := range []int{most, least} {
		if got, err := Extent(m, 2, 2, x, x, red); err != nil || got.ColorAt(1, 1) != red {
			t.Errorf("extent at %d gives the error %v", x, err)
		}
		if _, err := Roll(m, x, x); err != nil {
			t.Error(err)
		}
	}
}

// BenchmarkTransform measures the operations with a color image of 1920×1080 pixels.
func BenchmarkTransform(b *testing.B) {
	m := reftest.Noise(b, 1920, 1080, raster.SRGB, raster.Alpha)
	for name, run := range map[string]func() (*raster.Image, error){
		"Flip":      func() (*raster.Image, error) { return Flip(m) },
		"Flop":      func() (*raster.Image, error) { return Flop(m) },
		"Transpose": func() (*raster.Image, error) { return Transpose(m) },
		"Quarter":   func() (*raster.Image, error) { return Quarter(m, 1) },
		"Crop":      func() (*raster.Image, error) { return Crop(m, 1000, 1000, 40, 40) },
		"Roll":      func() (*raster.Image, error) { return Roll(m, 100, 100) },
		"Extent":    func() (*raster.Image, error) { return Extent(m, 2000, 1200, -40, -60, red) },
		"Splice":    func() (*raster.Image, error) { return Splice(m, 80, 80, 500, 500, red) },
		"Trim":      func() (*raster.Image, error) { return Trim(m, TrimOptions{}) },
	} {
		b.Run(name, func(b *testing.B) {
			b.SetBytes(int64(len(m.Pix) * 4))
			for b.Loop() {
				if _, err := run(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

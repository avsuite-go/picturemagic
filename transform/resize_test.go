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
	"slices"
	"strings"
	"testing"

	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
)

// sizes has new sizes for an image of 41×35 pixels: smaller, larger, and a different shape.
var sizes = [][2]int{{17, 12}, {97, 80}, {9, 71}, {100, 3}}

// resizing returns an operation with a new size.
//
// Parameters:
//   - size: the width and the height.
//   - run: the function of the port.
//   - args: the arguments of the C program. The function adds the size.
func resizing(size [2]int, run func(m *raster.Image, width, height int) (*raster.Image, error), args ...string) comparison {
	args = append(args[:len(args):len(args)], fmt.Sprintf("%dx%d!", size[0], size[1]))
	return comparison{args, func(m *raster.Image) ([]*raster.Image, error) { return one(run(m, size[0], size[1])) }}
}

// filtered returns the function [Resize] with fixed settings.
func filtered(options FilterOptions) func(m *raster.Image, width, height int) (*raster.Image, error) {
	return func(m *raster.Image, width, height int) (*raster.Image, error) {
		return Resize(m, width, height, options)
	}
}

// TestFilters compares each filter.
func TestFilters(t *testing.T) {
	var comparisons []comparison
	for f := FilterPoint; int(f) < len(filters); f++ {
		for _, size := range sizes {
			comparisons = append(comparisons, resizing(size, filtered(FilterOptions{Filter: f}), "-filter", f.String(), "-resize"))
		}
	}
	program := reftest.Find(t)
	compareImage(t, program, "alpha", reftest.Noise(t, 41, 35, raster.SRGB, raster.Alpha), 0, comparisons)
	compareImage(t, program, "color", reftest.Noise(t, 41, 35, raster.SRGB), 0, comparisons)
}

// TestFilterOptions compares the special settings of the filters.
func TestFilterOptions(t *testing.T) {
	var comparisons []comparison
	for _, c := range []struct {
		settings string
		options  FilterOptions
	}{
		{"filter:filter=Sinc", FilterOptions{Weight: FilterSinc}},
		{"filter:window=Jinc", FilterOptions{Window: FilterJinc}},
		{"filter:filter=Jinc filter:window=Gaussian filter:sigma=0.7", FilterOptions{Weight: FilterJinc, Window: FilterGaussian, Sigma: new(0.7)}},
		{"filter:filter=Gaussian filter:sigma=0.3", FilterOptions{Weight: FilterGaussian, Sigma: new(0.3)}},
		{"filter:window=Kaiser filter:kaiser-beta=8 filter:lobes=2", FilterOptions{Window: FilterKaiser, KaiserBeta: new(8.0), Lobes: new(2)}},
		{"filter:filter=Cubic filter:b=0.2", FilterOptions{Weight: FilterCubic, B: new(0.2)}},
		{"filter:filter=Cubic filter:c=0.7", FilterOptions{Weight: FilterCubic, C: new(0.7)}},
		{"filter:filter=Cubic filter:b=0.1 filter:c=0.6", FilterOptions{Weight: FilterCubic, B: new(0.1), C: new(0.6)}},
		{"filter:filter=Lagrange filter:support=3.5", FilterOptions{Weight: FilterLagrange, Support: new(3.5)}},
		{"filter:filter=CubicSpline filter:lobes=3", FilterOptions{Weight: FilterCubicSpline, Lobes: new(3)}},
		{"filter:filter=CubicSpline filter:lobes=4", FilterOptions{Weight: FilterCubicSpline, Lobes: new(4)}},
		{"filter:blur=0.4", FilterOptions{Blur: new(0.4)}},
		{"filter:blur=2.5 filter:win-support=4", FilterOptions{Blur: new(2.5), WindowSupport: new(4.0)}},
		{"filter:filter=MagicKernelSharp2013 filter:sharp-grid=output", FilterOptions{Weight: FilterMagicKernelSharp2013, SharpOutput: true}},
		{"filter:filter=MagicKernelSharp2021 filter:sharp-grid=output", FilterOptions{Weight: FilterMagicKernelSharp2021, SharpOutput: true}},
	} {
		var args []string
		for _, setting := range strings.Fields(c.settings) {
			args = append(args, "-define", setting)
		}
		for _, size := range sizes {
			comparisons = append(comparisons, resizing(size, filtered(c.options), append(args, "-resize")...))
		}
	}
	compareImage(t, reftest.Find(t), "", reftest.Noise(t, 41, 35, raster.GRAY), 0, comparisons)
}

// TestResize compares the operations for all kinds of images.
func TestResize(t *testing.T) {
	var comparisons []comparison
	for _, size := range append(sizes, [2]int{41, 35}, [2]int{41, 80}, [2]int{20, 35}, [2]int{1, 1}, [2]int{82, 70}) {
		comparisons = append(comparisons,
			resizing(size, filtered(FilterOptions{}), "-resize"),
			resizing(size, filtered(FilterOptions{Filter: FilterPoint}), "-filter", "Point", "-resize"),
			resizing(size, filtered(FilterOptions{Channels: raster.Select(raster.Green, raster.Alpha)}), "-channel", "GA", "-resize"),
			resizing(size, Scale, "-scale"),
			resizing(size, func(m *raster.Image, width, height int) (*raster.Image, error) {
				return Sample(m, width, height, 0.5, 0.5)
			}, "-sample"),
			resizing(size, func(m *raster.Image, width, height int) (*raster.Image, error) {
				return Sample(m, width, height, 0, 0.9)
			}, "-define", "sample:offset=0x90", "-sample"),
		)
	}
	for _, page := range pages {
		compare(t, 41, 35, page, 0, comparisons)
	}
}

// TestThumbnail compares images that are much larger than the result.
func TestThumbnail(t *testing.T) {
	var comparisons []comparison
	for _, size := range [][2]int{{40, 30}, {30, 20}, {16, 15}, {200, 150}, {250, 10}} {
		c := resizing(size, func(m *raster.Image, width, height int) (*raster.Image, error) {
			result, err := Thumbnail(m, width, height, FilterOptions{})
			if err == nil && result.Depth != 8 {
				t.Errorf("the depth is %d", result.Depth)
			}
			if err == nil {
				result.Depth = m.Depth // The comparison cannot read the depth of the C program.
			}
			return result, err
		}, "-thumbnail")
		// The page of the thumbnail has no size. This is not the same as in the comparison of the pages.
		c.args = append(c.args, "-repage", fmt.Sprintf("%dx%d+0+0", size[0], size[1]))
		comparisons = append(comparisons, c)
	}
	compare(t, 200, 150, raster.Page{}, 0, comparisons)
}

// TestResample compares a change of the resolution.
func TestResample(t *testing.T) {
	compare(t, 41, 35, raster.Page{}, 0, []comparison{
		{[]string{"-resample", "50x144"}, func(m *raster.Image) ([]*raster.Image, error) {
			return one(Resample(m, 50, 144, FilterOptions{}))
		}},
	})
	m := reftest.Noise(t, 4, 3, raster.SRGB)
	for _, x := range []float64{0, -1, math.NaN(), math.Inf(1), 1e300} {
		if _, err := Resample(m, x, 72, FilterOptions{}); !errors.Is(err, raster.ErrSize) {
			t.Errorf("%v: the error is %v", x, err)
		}
	}
}

// TestPalette makes sure that an operation keeps the palette only if it makes no new colors.
func TestPalette(t *testing.T) {
	m, err := raster.New(2, 1, raster.SRGB, raster.Index)
	if err != nil {
		t.Fatal(err)
	}
	m.Palette = []raster.Color{{Red: 1}, {Red: 9}}
	copy(m.Pix, []float32{1, 0, 0, 0, 9, 0, 0, 1})
	for _, c := range []struct {
		filter Filter
		keeps  bool
	}{{FilterPoint, true}, {FilterUnknown, false}} {
		got, err := Resize(m, 4, 1, FilterOptions{Filter: c.filter})
		if err != nil {
			t.Fatal(err)
		}
		if (got.Palette != nil) != c.keeps || got.Has(raster.Index) != c.keeps {
			t.Errorf("%v: the palette is %v", c.filter, got.Palette)
		}
		if want := []float32{1, 0, 0, 0, 1, 0, 0, 0, 9, 0, 0, 1, 9, 0, 0, 1}; c.keeps && !slices.Equal(got.Pix, want) {
			t.Errorf("%v: %v", c.filter, got.Pix)
		}
	}
}

// TestParseFilter makes sure that each name has its filter.
func TestParseFilter(t *testing.T) {
	for f := range Filter(len(filters)) {
		if got, known := ParseFilter(f.String()); got != f || !known {
			t.Errorf("%v gives %v, %v", f, got, known)
		}
	}
	for text, want := range map[string]Filter{"HANNING": FilterHann, "lanczos-2_sharp": FilterLanczos2Sharp, "x": FilterUnknown} {
		if got, known := ParseFilter(text); got != want || known == (text == "x") {
			t.Errorf("%s gives %v, %v", text, got, known)
		}
	}
}

// BenchmarkResize measures the operations with an image of 1920×1080 pixels.
func BenchmarkResize(b *testing.B) {
	color, alpha := reftest.Noise(b, 1920, 1080, raster.SRGB), reftest.Noise(b, 1920, 1080, raster.SRGB, raster.Alpha)
	for _, c := range []struct {
		name string
		run  func() (*raster.Image, error)
	}{
		{"Smaller", func() (*raster.Image, error) { return Resize(color, 800, 450, FilterOptions{}) }},
		{"SmallerAlpha", func() (*raster.Image, error) { return Resize(alpha, 800, 450, FilterOptions{}) }},
		{"Larger", func() (*raster.Image, error) { return Resize(color, 3840, 2160, FilterOptions{}) }},
		{"Scale", func() (*raster.Image, error) { return Scale(color, 800, 450) }},
		{"Sample", func() (*raster.Image, error) { return Sample(color, 800, 450, 0.5, 0.5) }},
		{"Thumbnail", func() (*raster.Image, error) { return Thumbnail(color, 160, 90, FilterOptions{}) }},
	} {
		b.Run(c.name, func(b *testing.B) {
			b.SetBytes(int64(len(color.Pix) * 4))
			for b.Loop() {
				if _, err := c.run(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

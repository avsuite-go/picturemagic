// Copyright 1999 ImageMagick Studio LLC, a non-profit organization dedicated to making software imaging solutions freely
// available.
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

package montage

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
)

// tiles returns three images with different sizes.
func tiles(t testing.TB) []Tile {
	t.Helper()
	list := make([]Tile, 3)
	for i := range list {
		m := reftest.Noise(t, 20+i*4, 30-i*5, raster.SRGB)
		list[i] = Tile{Image: m, Name: string(rune('a' + i))}
	}
	return list
}

// TestMake examines the sizes and the descriptions of the pages. The command line tests compare the pixels with ImageMagick.
func TestMake(t *testing.T) {
	for _, c := range []struct {
		options       Options
		pages         int
		width, height int
		geometry      string
		names         []string
	}{
		{Options{Geometry: DefaultGeometry}, 1, 384, 126, "128x126+0+0", []string{"a", "b", "c"}},
		{Options{Geometry: "+0+0"}, 1, 72, 30, "28x30+0+0", []string{"a", "b", "c"}},
		{Options{Geometry: "+0+0", Tile: "2x1"}, 2, 44, 30, "28x30+0+0", []string{"a", "b"}},
		{Options{Geometry: "50x50+1+2", Tile: "1x+3+4", Border: 2}, 1, 59, 178, "56x58+3+4", []string{"a", "b", "c"}},
		{Options{Geometry: "50x50+0+0", Frame: "6x5", Shadow: true}, 1, 190, 66, "62x66+0+0", []string{"a", "b", "c"}},
	} {
		c.options.Background = raster.White
		c.options.Gravity = geometry.Center
		pages, err := Make(tiles(t), c.options)
		if err != nil || len(pages) != c.pages {
			t.Errorf("%+v: %d pages, %v", c.options, len(pages), err)
			continue
		}
		m := pages[0]
		if m.Width() != c.width || m.Height() != c.height || m.Montage.Geometry != c.geometry || !slices.Equal(m.Montage.Names, c.names) {
			t.Errorf("%+v: the page is %dx%d, %+v", c.options, m.Width(), m.Height(), *m.Montage)
		}
	}
}

// TestOrder makes sure that the numbers of the scenes sort the images only if each image has a number.
func TestOrder(t *testing.T) {
	for _, c := range []struct {
		scenes [3]int
		want   string
	}{{[3]int{3, 1, 2}, "bca"}, {[3]int{3, 0, 2}, "abc"}} {
		list := tiles(t)
		for i := range list {
			list[i].Scene = c.scenes[i]
		}
		pages, err := Make(list, Options{Geometry: "+0+0"})
		if err != nil {
			t.Fatal(err)
		}
		got := ""
		for _, name := range pages[0].Montage.Names {
			got += name
		}
		if got != c.want {
			t.Errorf("%v: the order is %s", c.scenes, got)
		}
	}
}

// TestLimits makes sure that very large numbers give an error, and that they do not use much time.
func TestLimits(t *testing.T) {
	for _, tile := range []string{"9999999999x", "x9999999999", "99999x99999", "1000000x1"} {
		if _, err := Make(tiles(t), Options{Geometry: "9000x10", Tile: tile}); !errors.Is(err, raster.ErrSize) {
			t.Errorf("%s: the error is %v", tile, err)
		}
	}
}

// TestWall makes sure that the images are on the page, that they do not overlap, and that they stay in the page.
func TestWall(t *testing.T) {
	images := make([]*raster.Image, 40)
	for i := range images {
		images[i] = reftest.Noise(t, 20+i*13%50, 15+i*29%70, raster.SRGB)
	}
	for _, best := range []bool{false, true} {
		page := wallSize(images)
		stones := arrangeWall(images, page, best)
		if stones == nil {
			t.Fatal("there is no space")
		}
		for i, a := range stones {
			if a.X < 0 || a.Y < 0 || a.X+a.Width > page.Width || a.Y+a.Height > page.Height {
				t.Errorf("%v: %+v is not on the page %+v", best, a, page)
			}
			for _, b := range stones[:i] {
				if a.X < b.X+b.Width && b.X < a.X+a.Width && a.Y < b.Y+b.Height && b.Y < a.Y+a.Height {
					t.Errorf("%v: %+v is on %+v", best, a, b)
				}
			}
		}
		if _, err := Wall(images, WallOptions{BestFit: best, Background: raster.White}); err != nil {
			t.Error(err)
		}
	}
	if _, err := Wall(images, WallOptions{Size: "20x20+9+9"}); !errors.Is(err, ErrNoSpace) {
		t.Errorf("the error is %v", err)
	}
	if _, err := Wall(images, WallOptions{Size: "0x5"}); !errors.Is(err, geometry.ErrInvalid) {
		t.Errorf("the error is %v", err)
	}
}

// BenchmarkMake measures an overview of 20 pictures.
func BenchmarkMake(b *testing.B) {
	list := make([]Tile, 20)
	for i := range list {
		list[i] = Tile{Image: reftest.Noise(b, 640, 480, raster.SRGB)}
	}
	for _, c := range []struct {
		name    string
		options Options
	}{{"plain", Options{}}, {"frame", Options{Frame: "15x15+3+3"}}, {"shadow", Options{Shadow: true}}} {
		c.options.Geometry, c.options.Background = DefaultGeometry, raster.White
		b.Run(c.name, func(b *testing.B) {
			for b.Loop() {
				if _, err := Make(list, c.options); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// BenchmarkArrange measures the search for the positions of many images.
func BenchmarkArrange(b *testing.B) {
	images := make([]*raster.Image, 1000)
	for i := range images {
		images[i] = reftest.Noise(b, 20+i*13%50, 15+i*29%70, raster.SRGB)
	}
	for _, best := range []bool{false, true} {
		b.Run(fmt.Sprint(best), func(b *testing.B) {
			for b.Loop() {
				arrangeWall(images, wallSize(images), best)
			}
		})
	}
}

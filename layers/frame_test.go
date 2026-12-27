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

package layers

import (
	"errors"
	"fmt"
	"testing"

	"github.com/avsuite-go/picturemagic/composite"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// variants calls a function for images with different color spaces, with and without alpha.
func variants(t *testing.T, run func(t *testing.T, space raster.Colorspace, more ...raster.Channel)) {
	t.Helper()
	for _, space := range []raster.Colorspace{raster.SRGB, raster.GRAY, raster.CMYK} {
		for _, more := range [][]raster.Channel{nil, {raster.Alpha}} {
			t.Run(fmt.Sprint(space, more), func(t *testing.T) { run(t, space, more...) })
		}
	}
}

// TestAddFrame compares frames with different edges and colors.
func TestAddFrame(t *testing.T) {
	program := reftest.Find(t)
	gray := raster.Color{Red: 0x4040, Green: 0x4040, Blue: 0x4040, Alpha: raster.Max}
	red := raster.Color{Red: raster.Max, Green: 0x2020, Alpha: raster.Max}
	clear := raster.Color{Red: 0x1010, Green: 0x8080, Blue: 0xf0f0, Alpha: 0x6060}
	names := map[raster.Color]string{gray: "#404040", red: "#ff2000", clear: "#1080f060"}
	variants(t, func(t *testing.T, space raster.Colorspace, more ...raster.Channel) {
		m := reftest.Noise(t, 11, 7, space, more...)
		for _, f := range []Frame{
			{Width: 5, Height: 6, Outer: 2, Inner: 1, Color: gray, Inside: gray}, {Width: 5, Height: 6, Outer: 2, Inner: 3, Color: red, Inside: gray},
			{Width: 4, Height: 4, Inner: 4, Color: gray, Inside: red}, {Width: 4, Height: 9, Outer: 4, Color: clear, Inside: red},
			{Width: 3, Height: 2, Color: red, Inside: clear},
		} {
			got, err := AddFrame(m, f, composite.Over, composite.Options{})
			if err != nil {
				t.Fatal(err)
			}
			size := fmt.Sprintf("%dx%d+%d+%d", f.Width, f.Height, f.Outer, f.Inner)
			want := program.Apply(t, m, "-mattecolor", names[f.Color], "-bordercolor", names[f.Inside], "-frame", size)
			reftest.Same(t, []*raster.Image{got}, want, 0)
		}
		got, err := AddBorder(m, 3, 2, red, composite.Multiply, composite.Options{})
		if err != nil {
			t.Fatal(err)
		}
		reftest.Same(t, []*raster.Image{got}, program.Apply(t, m, "-compose", "multiply", "-bordercolor", names[red], "-border", "3x2"), 0)
	})
	for _, f := range []Frame{{Width: 3, Height: 3, Outer: 2, Inner: 2}, {Width: 3, Height: 3, Outer: -1}, {Width: 1, Height: 5, Inner: 2}} {
		if _, err := AddFrame(reftest.Noise(t, 3, 3, raster.SRGB), f, composite.Over, composite.Options{}); !errors.Is(err, ErrFrame) {
			t.Errorf("%+v gives the error %v", f, err)
		}
	}
}

// row returns images with different sizes and one gravity. Their edges are transparent if they have an alpha channel.
//
// Parameters:
//   - gravity: the gravity.
//   - space, more: the color space and the other channels.
func row(t testing.TB, gravity geometry.Gravity, space raster.Colorspace, more ...raster.Channel) (images []*raster.Image, list []Layer) {
	for i, m := range stack(t, 13, 9, space, more...) {
		m.Page = raster.Page{Width: m.Width(), Height: m.Height()}
		if alpha := m.Offset(raster.Alpha); alpha >= 0 {
			for y := range m.Height() {
				for x := range m.Width() {
					if 3*x < y+i || x+y > m.Width()+i {
						m.Row(y)[x*len(m.Channels())+alpha] = 0
					}
				}
			}
		}
		images, list = append(images, m), append(list, Layer{Image: m, Gravity: gravity})
	}
	return images, list
}

// TestAppend compares the two directions of [Append] and [Smush].
func TestAppend(t *testing.T) {
	program := reftest.Find(t)
	variants(t, func(t *testing.T, space raster.Colorspace, more ...raster.Channel) {
		for _, name := range []string{"NorthWest", "Center", "SouthEast"} {
			gravity, _ := geometry.ParseGravity(name)
			images, list := row(t, gravity, space, more...)
			for d, sign := range map[Direction]string{Down: "-", Right: "+"} {
				got, err := Append(list, d)
				if err != nil {
					t.Fatal(err)
				}
				reftest.Same(t, []*raster.Image{got}, program.ApplyList(t, images, "-gravity", name, sign+"append"), 0)
				for _, distance := range []int{0, 3, -2} {
					if got, err = Smush(list, d, distance, transform.VirtualUnknown, composite.Options{}); err != nil {
						t.Fatal(err)
					}
					reftest.Same(t, []*raster.Image{got}, program.ApplyList(t, images, "-gravity", name, sign+"smush", fmt.Sprint(distance)), 0)
				}
			}
		}
	})
}

// BenchmarkSides measures the operations that put images side by side, and the frame.
func BenchmarkSides(b *testing.B) {
	list := []Layer{}
	for _, m := range stack(b, 1920, 1080, raster.SRGB, raster.Alpha) {
		list = append(list, Layer{Image: m})
	}
	for name, run := range map[string]func() (*raster.Image, error){
		"Append": func() (*raster.Image, error) { return Append(list, Right) },
		"Smush": func() (*raster.Image, error) {
			return Smush(list, Right, 0, transform.VirtualUnknown, composite.Options{})
		},
		"AddFrame": func() (*raster.Image, error) {
			return AddFrame(list[0].Image, Frame{Width: 20, Height: 20, Outer: 5, Inner: 5, Color: raster.White, Inside: raster.White}, composite.Over, composite.Options{})
		},
	} {
		b.Run(name, func(b *testing.B) {
			for b.Loop() {
				if _, err := run(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

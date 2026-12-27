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
	"fmt"
	"slices"
	"testing"

	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
)

// frame describes a test image. It is a part of an animation.
type frame struct {
	space   raster.Colorspace
	alpha   bool
	width   int
	height  int
	x, y    int
	dispose raster.Dispose
}

// image makes the image. Some of its pixels are fully opaque, and some are fully transparent.
//
// Parameters:
//   - page: the size of the animation, or 0.
func (f frame) image(t testing.TB, page int) *raster.Image {
	var more []raster.Channel
	if f.alpha {
		more = []raster.Channel{raster.Alpha}
	}
	m := reftest.Noise(t, f.width, f.height, f.space, more...)
	if f.alpha {
		for i := m.Offset(raster.Alpha); i < len(m.Pix); i += len(m.Channels()) {
			m.Pix[i] = max(0, min(3*m.Pix[i]-raster.Max, raster.Max))
		}
	}
	m.Page = raster.Page{Width: page, Height: page, X: f.x, Y: f.y}
	m.Animation.Dispose, m.Animation.Delay = f.dispose, f.x+10
	return m
}

// animations are the lists of images for the tests.
var animations = map[string][]frame{
	"opaque": {{width: 20, height: 20}, {width: 8, height: 7, x: 3, y: 4}, {width: 5, height: 9, x: 12, y: 1}},
	"dispose": {
		{alpha: true, width: 18, height: 19, x: 1}, {alpha: true, width: 8, height: 7, x: 3, y: 4, dispose: raster.DisposeBackground},
		{alpha: true, width: 5, height: 9, x: 6, y: 1, dispose: raster.DisposePrevious},
		{alpha: true, width: 9, height: 9, x: 4, y: 4, dispose: raster.DisposeNone}, {alpha: true, width: 3, height: 3},
	},
	"clipped": {
		{alpha: true, width: 12, height: 12, x: -3, y: -2}, {alpha: true, width: 12, height: 12, x: 14, y: 12, dispose: raster.DisposeBackground},
		{width: 25, height: 5, x: -2, y: 5, dispose: raster.DisposeBackground}, {alpha: true, width: 30, height: 30, x: -5, y: -5},
	},
	"opaque and alpha": {
		{width: 20, height: 20, dispose: raster.DisposeBackground}, {alpha: true, width: 9, height: 9, x: 2, y: 2, dispose: raster.DisposePrevious},
		{width: 4, height: 4, x: 9, y: 9, dispose: raster.DisposeBackground}, {alpha: true, width: 20, height: 20},
	},
	"opaque clipped": {{width: 9, height: 9, x: 3, y: 3}, {alpha: true, width: 9, height: 9, x: 15, y: 15}, {width: 3, height: 3}},
	"gray first":     {{space: raster.GRAY, width: 20, height: 20}, {alpha: true, width: 9, height: 9, x: 2, y: 2}},
	"gray later": {{alpha: true, width: 20, height: 20}, {space: raster.GRAY, alpha: true, width: 9, height: 9, x: 2, y: 2},
		{space: raster.GRAY, width: 5, height: 5, x: 5, y: 2}},
	"single": {{alpha: true, width: 7, height: 5, x: 2, y: 3}},
}

// TestCoalesce compares the results with the C program.
func TestCoalesce(t *testing.T) {
	program := reftest.Find(t)
	type settings struct {
		page  int
		blend string // The property that a WebP file can have.
	}
	for name, frames := range animations {
		for _, s := range []settings{{}, {page: 20}, {20, "AtopBackgroundAlphaBlend"}, {20, "AtopPreviousAlphaBlend"}} {
			t.Run(fmt.Sprint(name, s), func(t *testing.T) {
				t.Parallel()
				args := []string{"-coalesce"}
				if s.blend != "" {
					args = []string{"-set", "webp:mux-blend", s.blend, "-coalesce"}
				}
				images := make([]*raster.Image, len(frames))
				before := make([][]float32, len(frames))
				for i, f := range frames {
					images[i] = f.image(t, s.page)
					if s.blend != "" {
						images[i].Properties.Set("webp:mux-blend", s.blend)
					}
					before[i] = slices.Clone(images[i].Pix)
				}
				got, err := Coalesce(images)
				if err != nil {
					t.Fatal(err)
				}
				reftest.Same(t, got, program.ApplyList(t, images, args...), 1e-6)
				for i, m := range images {
					if !slices.Equal(before[i], m.Pix) {
						t.Errorf("the operation changed the image %d", i)
					}
				}
			})
		}
	}
}

// TestOutside examines images that have no pixel on the page.
func TestOutside(t *testing.T) {
	first := frame{width: 4, height: 4}.image(t, 0)
	outside := frame{width: 2, height: 2, x: -9, y: 50, dispose: raster.DisposeBackground}.image(t, 0)
	results, err := Coalesce([]*raster.Image{first, outside, outside})
	if err != nil {
		t.Fatal(err)
	}
	for i, m := range results {
		if !slices.Equal(m.Pix, first.Pix) || m.Animation.Dispose != raster.DisposeNone {
			t.Errorf("the image %d is not the same as the first image", i)
		}
	}
	if results, err := Coalesce(nil); err != nil || len(results) != 0 {
		t.Errorf("no images give %d results and the error %v", len(results), err)
	}
}

// BenchmarkCoalesce measures an animation of 1920×1080 pixels.
func BenchmarkCoalesce(b *testing.B) {
	for _, alpha := range []bool{false, true} {
		b.Run(fmt.Sprintf("alpha=%v", alpha), func(b *testing.B) {
			m := frame{alpha: alpha, width: 1920, height: 1080}.image(b, 0)
			images := []*raster.Image{m, m, m, m}
			b.SetBytes(int64(len(images) * m.Width() * m.Height()))
			for b.Loop() {
				if _, err := Coalesce(images); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

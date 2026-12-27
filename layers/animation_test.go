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
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/avsuite-go/picturemagic/composite"
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
)

// methods are the functions for each method of -layers in the tests.
var methods = map[string]func([]*raster.Image, float64) ([]*raster.Image, error){
	"dispose": func(list []*raster.Image, _ float64) ([]*raster.Image, error) { return Dispose(list) },
	"optimize-frame": func(list []*raster.Image, fuzz float64) ([]*raster.Image, error) {
		return plain(Optimize(list, fuzz, false))
	},
	"optimize-plus": func(list []*raster.Image, fuzz float64) ([]*raster.Image, error) {
		return plain(Optimize(list, fuzz, true))
	},
	"compare-any": comparing(AnyChange), "compare-clear": comparing(ClearChange), "compare-overlay": comparing(OverlayChange),
	"optimize-transparency": func(list []*raster.Image, fuzz float64) ([]*raster.Image, error) {
		return HideUnchanged(list, func(int) composite.Options { return composite.Options{Fuzz: fuzz} })
	},
	"remove-dups": func(list []*raster.Image, fuzz float64) ([]*raster.Image, error) {
		return plain(RemoveDuplicates(list, fuzz), nil)
	},
	"remove-zero": func(list []*raster.Image, _ float64) ([]*raster.Image, error) {
		return plain(RemoveZeroDelay(list), nil)
	},
}

// comparing returns the function that uses [Compare] with a kind of change.
func comparing(kind Change) func([]*raster.Image, float64) ([]*raster.Image, error) {
	return func(list []*raster.Image, fuzz float64) ([]*raster.Image, error) {
		return plain(Compare(list, kind, fuzz))
	}
}

// plain returns the images of a list of parts.
func plain(parts []Part, err error) ([]*raster.Image, error) {
	list := make([]*raster.Image, len(parts))
	for i, part := range parts {
		list[i] = part.Image
	}
	return list, err
}

// film returns an animation of full images. Each image changes some areas of the image before it: it gives them other colors, or makes
// them transparent. Some images change nothing.
//
// Parameters:
//   - size: the width and the height.
//   - count: the number of images.
//   - alpha: the images have an alpha channel.
//   - seed: selects the areas.
func film(t testing.TB, size, count int, alpha bool, seed uint64) []*raster.Image {
	random := rand.New(rand.NewPCG(seed, 1))
	list := []*raster.Image{frame{alpha: alpha, width: size, height: size}.image(t, size)}
	for i := 1; i < count; i++ {
		m := list[i-1].Clone()
		m.Animation.Delay = random.IntN(3) * 7
		for range random.IntN(3) {
			side := 1 + random.IntN(size/3)
			left, top, clears := random.IntN(size-side), random.IntN(size-side), alpha && random.IntN(2) == 0
			color := []float32{random.Float32() * raster.Max, random.Float32() * raster.Max, random.Float32() * raster.Max, raster.Max}
			if clears {
				color[3] = 0
			}
			for y := top; y < top+side; y++ {
				for x := left; x < left+side; x++ {
					copy(m.Row(y)[x*len(m.Channels()):], color[:len(m.Channels())])
				}
			}
		}
		list = append(list, m)
	}
	return list
}

// TestMethods compares the methods for animations with the C program.
func TestMethods(t *testing.T) {
	program := reftest.Find(t)
	lists := map[string][]*raster.Image{}
	for name, frames := range animations {
		for _, f := range frames {
			lists[name] = append(lists[name], f.image(t, 20))
		}
		full, err := Coalesce(lists[name])
		if err != nil {
			t.Fatal(err)
		}
		lists["full "+name] = full
	}
	for seed := range uint64(12) {
		lists[fmt.Sprint("film", seed)] = film(t, 17, 9, seed%4 != 0, seed)
	}
	for name, list := range lists {
		for method, change := range methods {
			for _, fuzz := range []float64{0, 9000} {
				t.Run(fmt.Sprint(name, method, fuzz), func(t *testing.T) {
					t.Parallel()
					before := make([]*raster.Image, len(list))
					for i, m := range list {
						before[i] = m.Clone()
					}
					got, err := change(list, fuzz)
					if errors.Is(err, ErrSize) || errors.Is(err, ErrPage) {
						t.Skip("this method is only for full images")
					}
					if err != nil {
						t.Fatal(err)
					}
					reftest.Same(t, got, program.ApplyList(t, list, "-fuzz", fmt.Sprint(fuzz), "-layers", method), 1e-6)
					for i, m := range list {
						if !slices.Equal(before[i].Pix, m.Pix) || before[i].Animation != m.Animation {
							t.Errorf("the operation changed the image %d", i)
						}
					}
				})
			}
		}
	}
}

// TestNoImages examines the functions with an empty list.
func TestNoImages(t *testing.T) {
	for name, change := range methods {
		if results, err := change(nil, 0); err != nil || len(results) != 0 {
			t.Errorf("%s gives %d results and the error %v", name, len(results), err)
		}
	}
}

// BenchmarkMethods measures the methods for eight images of 1440×1440 pixels.
func BenchmarkMethods(b *testing.B) {
	list := film(b, 1440, 8, true, 3)
	for _, method := range []string{"dispose", "compare-any", "optimize-frame", "optimize-plus", "optimize-transparency", "remove-dups"} {
		b.Run(method, func(b *testing.B) {
			b.SetBytes(int64(len(list) * list[0].Width() * list[0].Height()))
			for b.Loop() {
				if _, err := methods[method](list, 0); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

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

package lookup

import (
	"errors"
	"fmt"
	"math"
	"testing"

	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// selections has the arguments of "-channel" for the tests.
var selections = []string{"default", "R", "GA", "B", "K"}

// settings returns the options of this package and the same options for the C program.
//
// Parameters:
//   - channels: the argument of "-channel".
func settings(channels string, virtual transform.VirtualPixel, method transform.Interpolation) (Options, []string) {
	selection, _ := raster.ParseSelection(channels)
	return Options{Virtual: virtual, Interpolation: method, Channels: selection},
		[]string{"-channel", channels, "-virtual-pixel", virtual.String(), "-interpolate", method.String()}
}

// kinds returns images with different channels.
//
// Parameters:
//   - width, height: the size in pixels.
func kinds(t *testing.T, width, height int) map[string]*raster.Image {
	images := reftest.Kinds(t, width, height)
	images["ink"] = reftest.Noise(t, width, height, raster.CMYK)
	images["ink alpha"] = reftest.Noise(t, width, height, raster.CMYK, raster.Alpha)
	images["linear"] = reftest.Noise(t, width, height, raster.RGB)
	return images
}

// TestReference compares the operations with the C program.
func TestReference(t *testing.T) {
	program := reftest.Find(t)
	operations := []struct {
		option        string
		width, height int
		work          func(m, table *raster.Image, o Options) (*raster.Image, error)
	}{{"-clut", 7, 5, Clut}, {"-clut", 9, 1, Clut}, {"-hald-clut", 8, 8, Hald}, {"-hald-clut", 27, 29, Hald}}
	for name, m := range kinds(t, 11, 9) {
		for i, operation := range operations {
			for kind, table := range kinds(t, operation.width, operation.height) {
				file := reftest.File(t, table)
				check := func(channels string, virtual transform.VirtualPixel, method transform.Interpolation) {
					title := fmt.Sprintf("%s %d/%s %s/%s %v %v", operation.option, i, name, kind, channels, virtual, method)
					t.Run(title, func(t *testing.T) {
						t.Parallel()
						o, args := settings(channels, virtual, method)
						got, err := operation.work(m, table, o)
						if err != nil {
							t.Fatal(err)
						}
						want := program.Apply(t, m, append(args, file, operation.option)...)
						reftest.Same(t, []*raster.Image{got}, want, 1e-7)
					})
				}
				for _, channels := range selections {
					check(channels, transform.VirtualUnknown, transform.InterpolateUnknown)
				}
				if i%2 != 0 { // The size of the table has no effect on the interpolation.
					continue
				}
				for method := transform.InterpolateUnknown; method <= transform.InterpolateSpline; method++ {
					check("default", transform.VirtualTile, method)
				}
			}
		}
	}
}

// TestFarPosition checks that a damaged value gives an error and not a panic.
func TestFarPosition(t *testing.T) {
	m, table := reftest.Noise(t, 2, 2, raster.SRGB), reftest.Noise(t, 8, 8, raster.SRGB)
	m.Pix[2] = float32(math.Inf(1))
	if _, err := Hald(m, table, Options{}); err != nil && !errors.Is(err, ErrTable) {
		t.Fatal(err)
	}
	if _, err := Clut(m, table, Options{}); err != nil {
		t.Fatal(err)
	}
}

// BenchmarkLookup measures both operations with a color image.
func BenchmarkLookup(b *testing.B) {
	m := reftest.Noise(b, 1920, 1080, raster.SRGB)
	line, cube := reftest.Noise(b, 256, 1, raster.SRGB), reftest.Noise(b, 512, 512, raster.SRGB)
	b.Run("clut", func(b *testing.B) {
		for b.Loop() {
			if _, err := Clut(m, line, Options{}); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("hald", func(b *testing.B) {
		for b.Loop() {
			if _, err := Hald(m, cube, Options{}); err != nil {
				b.Fatal(err)
			}
		}
	})
}

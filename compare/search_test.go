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

package compare

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// searchPairs returns pairs of a large image and a small image.
func searchPairs(t testing.TB) map[string][2]*raster.Image {
	kinds := reftest.Kinds(t, 13, 9)
	part, err := transform.Crop(kinds["color"], 5, 4, 6, 3)
	if err != nil {
		t.Fatal(err)
	}
	part.Page = raster.Page{}
	paged, err := transform.Crop(kinds["color alpha"], 9, 7, 2, 1)
	if err != nil {
		t.Fatal(err)
	}
	return map[string][2]*raster.Image{
		"part":  {kinds["color"], part},
		"alpha": {kinds["color alpha"], reftest.Noise(t, 5, 3, raster.SRGB, raster.Alpha)},
		"gray":  {kinds["gray"], reftest.Noise(t, 4, 4, raster.SRGB)},
		"equal": {kinds["color"], reftest.Noise(t, 13, 9, raster.SRGB)},
		"page":  {paged, reftest.Noise(t, 3, 3, raster.SRGB)},
	}
}

// TestSearch compares the position, the value and the image of the values with those of the C program.
func TestSearch(t *testing.T) {
	program := reftest.Find(t)
	half := 0.5
	for name, m := range searchPairs(t) {
		files := [2]string{reftest.File(t, m[0]), reftest.File(t, m[1])}
		for metric := Undefined + 1; int(metric) < len(metrics); metric++ {
			for _, o := range []SearchOptions{{Overlap: UsualOverlap}, {Overlap: 0.1}, {Overlap: 0.8, Threshold: &half}, {Overlap: 0.3, InsideOnly: true}} {
				t.Run(fmt.Sprintf("%s/%v/%v", name, metric, o.Overlap), func(t *testing.T) {
					t.Parallel()
					output := filepath.Join(t.TempDir(), "out.miff")
					args := []string{"compare", "-precision", "17", "-metric", metric.String(), "-virtual-pixel", "mirror", "-subimage-search",
						"-define", fmt.Sprintf("compare:subimage-overlap=%v", o.Overlap)}
					if o.InsideOnly {
						args = append(args, "-define", "compare:virtual-pixels=false")
					}
					if o.Threshold != nil {
						args = append(args, "-similarity-threshold", fmt.Sprint(*o.Threshold))
					}
					text, err := program.Messages(append(args, files[0], files[1], output)...)
					var x, y int
					var want float64
					_, position, _ := strings.Cut(text, "@ ")
					if _, problem := fmt.Sscanf(position, "%d,%d [%g]", &x, &y, &want); problem != nil {
						t.Fatal(err, text)
					}
					side := func(m *raster.Image) Side { return Side{Image: m, Virtual: transform.VirtualMirror} }
					got, err := Search(side(m[0]), side(m[1]), metric, o)
					if err != nil {
						t.Fatal(err)
					}
					if got.X != x || got.Y != y || math.Abs(got.Value-want) > 1e-10*max(1, math.Abs(want)) {
						t.Fatalf("got %d,%d [%v], want %d,%d [%v]", got.X, got.Y, got.Value, x, y, want)
					}
					if o.Threshold != nil {
						return // The C program does not calculate the last rows of the image. They have random samples.
					}
					data, err := os.ReadFile(output)
					if err != nil {
						t.Fatal(err)
					}
					images := program.Read(t, data, "MIFF")
					reftest.SamePixels(t, got.Map, images[1], 1e-6)
				})
			}
		}
	}
	small := Side{Image: reftest.Noise(t, 3, 3, raster.SRGB)}
	if _, err := Search(small, Side{Image: reftest.Noise(t, 2, 4, raster.SRGB)}, Undefined, SearchOptions{}); !errors.Is(err, ErrSmall) {
		t.Errorf("the error for a small image is %v", err)
	}
}

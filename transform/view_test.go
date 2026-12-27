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
	"slices"
	"testing"

	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
)

// TestView compares the rows of a window with single pixels, for all methods with a fixed result.
func TestView(t *testing.T) {
	m := reftest.Noise(t, 5, 4, raster.SRGB)
	m.Background = raster.Color{Red: 1, Green: 2, Blue: 3, Alpha: 4}
	for virtual := range VirtualPixel(len(virtualPixels)) {
		if virtual == VirtualRandom {
			continue
		}
		view, err := NewView(m, virtual)
		if err != nil {
			t.Fatal(err)
		}
		if got, want := view.Image().Has(raster.Alpha), virtual == VirtualBackground || virtual == VirtualTransparent; got != want {
			t.Errorf("%v: the image has an alpha channel: %v", virtual, got)
		}
		for _, x := range []int{-7, -2, 0, 3, 9} {
			for _, width := range []int{1, 2, 14} {
				window := view.Window(x, width, 3)
				for _, y := range []int{-6, -5, -3, 0, 1, 3, 2, 8} {
					for i, row := range window.Rows(y) {
						var want []float32
						for j := range width {
							want = append(want, view.s.at(x+j, y+i)...)
						}
						if !slices.Equal(row, want) {
							t.Fatalf("%v: %d pixels from (%d,%d) are %v, not %v", virtual, width, x, y+i, row, want)
						}
					}
				}
			}
		}
	}
}

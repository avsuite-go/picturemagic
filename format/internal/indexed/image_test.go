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

package indexed

import (
	"slices"
	"testing"

	"github.com/avsuite-go/picturemagic/raster"
)

// TestUnpack makes sure that the first pixel comes from the highest bits.
func TestUnpack(t *testing.T) {
	for bits, want := range map[int][]byte{1: {1, 0, 1, 1, 0, 0, 0, 1, 0}, 2: {2, 3, 0, 1, 1, 1}, 4: {11, 1, 5}, 8: {0xb1, 0x5a}} {
		got := make([]byte, len(want))
		if Unpack(got, []byte{0xb1, 0x5a}, bits); !slices.Equal(got, want) {
			t.Errorf("%d bits: %v, not %v", bits, got, want)
		}
	}
}

// TestPalettes examines the palettes for files without colors, and for files with fewer colors than the image.
func TestPalettes(t *testing.T) {
	if p := Ramp(3); p[0].Red != 0 || p[1].Green != raster.Max/2.0 || p[2].Blue != raster.Max || p[0].Alpha != raster.Max {
		t.Errorf("the ramp is %v", p)
	}
	if p := Bytes([]byte{255, 0, 1, 9}, 2); p[0].Red != raster.Max || p[0].Blue != 257 || p[1] != (raster.Color{Alpha: raster.Max}) {
		t.Errorf("the palette is %v", p)
	}
}

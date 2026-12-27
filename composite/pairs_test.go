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

package composite

import (
	"errors"
	"testing"

	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// TestAnaglyph examines the channels of an image for 3D glasses.
func TestAnaglyph(t *testing.T) {
	left, right := picture(t, 4, 3, 1, raster.SRGB, true), picture(t, 4, 3, 2, raster.SRGB, true)
	got, err := Anaglyph(left, right, 1, 0, transform.VirtualEdge)
	if err != nil {
		t.Fatal(err)
	}
	for x := range 4 {
		p, a, b := got.Row(1)[x*4:], left.Row(1)[max(x-1, 0)*4:], right.Row(1)[x*4:]
		if p[0] != a[0] || p[1] != b[1] || p[2] != b[2] || p[3] != (a[3]+b[3])/2 {
			t.Errorf("pixel %d is %v for %v and %v", x, p[:4], a[:4], b[:4])
		}
	}
	if _, err := Anaglyph(left, picture(t, 3, 3, 1, raster.SRGB, false), 0, 0, transform.VirtualEdge); !errors.Is(err, ErrSize) {
		t.Errorf("the error for different sizes is %v", err)
	}
}

// TestHide examines an offset that is not in the image. The comparison with the C program is in cmd/picmagic.
func TestHide(t *testing.T) {
	m, mark := picture(t, 4, 3, 1, raster.SRGB, false), picture(t, 2, 2, 2, raster.SRGB, false)
	for _, offset := range []int{-1, 12, 1 << 40} {
		if _, err := Hide(m, mark, offset); err != nil {
			t.Errorf("offset %d: %v", offset, err)
		}
	}
}

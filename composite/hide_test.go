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
	"fmt"
	"testing"

	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
)

// TestHide compares images that have a hidden image with those of the C program.
func TestHide(t *testing.T) {
	program := reftest.Find(t)
	hidden := reftest.Kinds(t, 5, 3)
	for kind, m := range reftest.Kinds(t, 9, 7) {
		for _, m := range []*raster.Image{m, reftest.Noise(t, 7, 10, m.Space)} {
			round(m)
			for name, mark := range hidden {
				for _, offset := range []int{0, 5, 62, 80, 1 << 40} {
					t.Run(fmt.Sprint(kind, m.Width(), "/", name, offset), func(t *testing.T) {
						t.Parallel()
						got, err := Hide(m, mark, offset)
						if err != nil {
							t.Fatal(err)
						}
						// The result has 16 bits. The usual numbers for the comparison are not exact for this depth.
						want := program.Composite(t, m, mark, "-define", "quantum:format=unsigned", "-stegano", fmt.Sprint(offset))
						reftest.SamePixels(t, got, want, 0)
					})
				}
			}
		}
	}
}

// round changes all samples of an image to integers.
func round(m *raster.Image) {
	for i, v := range m.Pix {
		m.Pix[i] = float32(raster.To16(v))
	}
}

// TestReveal hides an image and gets it back.
func TestReveal(t *testing.T) {
	m, hidden := reftest.Noise(t, 40, 30, raster.SRGB), reftest.Noise(t, 9, 7, raster.GRAY)
	round(hidden)
	result, err := Hide(m, hidden, 100)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Reveal(result, 9, 7, 100)
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range hidden.Pix {
		if v := got.Pix[i*len(got.Channels())]; v != want && v != want-1 { // The brightness is not always exact.
			t.Fatalf("pixel %d is %v and not %v", i, v, want)
		}
	}
	if _, err := Hide(m, hidden, -1); err != nil {
		t.Error(err)
	}
	for _, offset := range []int{-1, 1200} {
		if _, err := Reveal(result, 9, 7, offset); !errors.Is(err, ErrOffset) {
			t.Errorf("offset %d: the error is %v", offset, err)
		}
	}
}

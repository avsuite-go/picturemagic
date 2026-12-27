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

package stream

import (
	"errors"
	"testing"

	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
)

// TestErrors examines maps that are not correct. The comparison with the C program is in cmd/picmagic.
func TestErrors(t *testing.T) {
	m := reftest.Noise(t, 2, 2, raster.SRGB)
	for text, want := range map[string]error{"cmyk": ErrSpace, "rgx": ErrMap, "r g": ErrMap} {
		if _, err := Encode(m, Options{Map: text}); !errors.Is(err, want) {
			t.Errorf("%q: the error is %v, not %v", text, err, want)
		}
	}
}

// BenchmarkEncode measures an integer type and a type with a scale.
func BenchmarkEncode(b *testing.B) {
	m := reftest.Noise(b, 1920, 1080, raster.SRGB, raster.Alpha)
	for name, o := range map[string]Options{"char": {Map: "rgb"}, "float": {Map: "rgba", Storage: Float, Scale: raster.Max}} {
		b.Run(name, func(b *testing.B) {
			for b.Loop() {
				if _, err := Encode(m, o); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

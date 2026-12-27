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

package cipher

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
)

// Test compares unreadable images with those of the C program, and makes them readable again.
func Test(t *testing.T) {
	program := reftest.Find(t)
	images := reftest.Kinds(t, 9, 7)
	images["ink"] = reftest.Noise(t, 5, 3, raster.CMYK, raster.Alpha)
	for kind, m := range images {
		for _, depth := range []int{1, 5, 8, 12, 16, 32, 48, 64} {
			for _, length := range []int{0, 1, 2, 5, 33, 47, 48, 64, 100} {
				t.Run(fmt.Sprint(kind, depth, "/", length), func(t *testing.T) {
					t.Parallel()
					key := bytes.Repeat([]byte("Key 1, "), 20)[:length]
					m := m.Clone()
					m.Depth = depth
					got, err := Encipher(m, key)
					if length < 2 {
						if !errors.Is(err, ErrKey) {
							t.Errorf("the error is %v", err)
						}
						return
					}
					if err != nil {
						t.Fatal(err)
					}
					file := filepath.Join(t.TempDir(), "key")
					if err := os.WriteFile(file, key, 0o600); err != nil {
						t.Fatal(err)
					}
					// The option "-set depth" does not change the samples.
					reftest.SamePixels(t, got, program.Apply(t, m, "-set", "depth", fmt.Sprint(depth), "-encipher", file)[0], 0)
					back, err := Decipher(got, key)
					if err != nil {
						t.Fatal(err)
					}
					if back.Properties.Len() != m.Properties.Len() {
						t.Error("the image has properties that tell about the method")
					}
					reftest.SamePixels(t, back, program.Apply(t, m, "-set", "depth", fmt.Sprint(depth), "-encipher", file, "-decipher", file)[0], 0)
				})
			}
		}
	}
}

// Benchmark measures the time for one image.
func Benchmark(b *testing.B) {
	m := reftest.Noise(b, 1920, 1080, raster.SRGB)
	for b.Loop() {
		_, _ = Encipher(m, []byte("the key"))
	}
}

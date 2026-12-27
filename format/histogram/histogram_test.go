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

package histogram

import (
	"io"
	"strings"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/miff"
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
)

// TestNew compares the pictures with those of the C program.
func TestNew(t *testing.T) {
	program := reftest.Find(t)
	list := reftest.Kinds(t, 61, 40)
	list["cmyk"] = reftest.Noise(t, 20, 20, raster.CMYK)
	list["small"] = reftest.Noise(t, 1, 1, raster.SRGB)
	for name, m := range list {
		for i, v := range m.Pix { // The file has integers with 16 bits.
			m.Pix[i] = raster.From16(raster.To16(v))
		}
		for _, size := range []struct {
			text          string
			width, height int
		}{{"256x200", 256, 200}, {"300x31", 300, 31}, {"100x500", 100, 500}, {"1x1", 1, 1}} {
			t.Run(name+size.text, func(t *testing.T) {
				got, err := New(m, size.width, size.height, 0)
				if err != nil {
					t.Fatal(err)
				}
				var file strings.Builder
				if err := format.Encode(&file, []*raster.Image{m}, "MIFF", nil); err != nil {
					t.Fatal(err)
				}
				result := program.Run(t, []byte(file.String()), "-", "-density", size.text, "histogram:-")
				reftest.SamePixels(t, got, program.Read(t, result, "MIFF")[0], 0)
			})
		}
	}
}

// TestEncode examines the comment of the file.
func TestEncode(t *testing.T) {
	for size, want := range map[int]bool{10: true, 40: false} {
		var file strings.Builder
		if err := format.Encode(&file, []*raster.Image{reftest.Noise(t, size, size, raster.SRGB)}, Name, nil); err != nil {
			t.Fatal(err)
		}
		images, err := format.Decode([]byte(file.String()), "", nil)
		if err != nil {
			t.Fatal(err)
		}
		text, found := images[0].Properties.Get("comment")
		if found != want || found && strings.Count(text, "\n") != size*size {
			t.Errorf("the comment for %d×%d pixels is %q", size, size, text)
		}
	}
}

// Benchmark measures an image with 1000×1000 pixels.
func Benchmark(b *testing.B) {
	m := []*raster.Image{reftest.Noise(b, 1000, 1000, raster.SRGB)}
	for b.Loop() {
		if err := format.Encode(io.Discard, m, Name, nil); err != nil {
			b.Fatal(err)
		}
	}
}

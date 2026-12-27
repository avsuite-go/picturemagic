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

package hald

import (
	"errors"
	"slices"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
)

// TestReference compares the tables with those of the C program.
func TestReference(t *testing.T) {
	program := reftest.Find(t)
	for _, level := range []string{"2", "3", "6", "7", "", "300", "x"} {
		images, err := format.Find("HALD").Make(level, nil)
		if err != nil {
			t.Fatal(err)
		}
		images[0].Depth = 32 // The C program gives this depth for the file with 64 bits.
		file := program.Run(t, nil, "hald:"+level, "-depth", "64", "-define", "quantum:format=floating-point", "miff:-")
		reftest.Same(t, images, program.Read(t, file, "miff"), 0)
	}
}

// TestTable examines the palette, the copies and the limits.
func TestTable(t *testing.T) {
	o := &format.DecodeOptions{Limits: &format.Limits{Memory: 4 * 1000 * 64 * 4}}
	o.Defines.Set("scene", "3")
	images, err := format.Find("HALD").Make("4", o)
	if err != nil || len(images) != 4 || images[0].Width() != 27 {
		t.Fatalf("%d images, %v", len(images), err)
	}
	m := images[3]
	index := slices.Index(m.Channels(), raster.Index)
	for i, c := range m.Palette {
		p := m.Pix[i*4:]
		if p[index] != float32(i) || p[0] != c.Red || p[1] != c.Green || p[2] != c.Blue {
			t.Fatalf("the color %d is %v, and the pixel is %v", i, c, p[:4])
		}
	}
	o.Defines.Set("scene", "200")
	if _, err := format.Find("HALD").Make("", o); !errors.Is(err, format.ErrLimit) {
		t.Errorf("the error is %v", err)
	}
}

// Benchmark measures the table with 512×512 pixels.
func Benchmark(b *testing.B) {
	for b.Loop() {
		if _, err := format.Find("HALD").Make("8", nil); err != nil {
			b.Fatal(err)
		}
	}
}

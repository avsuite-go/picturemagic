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

package cals_test

import (
	"bytes"
	"fmt"
	"math/rand/v2"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/cals" // The format to test.
	_ "github.com/avsuite-go/picturemagic/format/miff" // The source of the test for the writer.
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/internal/reftest/filetest"
	"github.com/avsuite-go/picturemagic/raster"
)

const headerSize = 1400 // The bytes that the test for damaged files changes.

// file makes a file with stripes.
//
// Parameters:
//   - width, height: the size in pixels.
//   - header: the texts of the header.
func file(t testing.TB, width, height int, header ...string) []byte {
	m, err := raster.New(width, height, raster.GRAY)
	if err != nil {
		t.Fatal(err)
	}
	for y := range height {
		for x := range width {
			if (x*x/7+y*y/5)%9 < 4 {
				m.Row(y)[x] = raster.Max
			}
		}
	}
	var b bytes.Buffer
	for i := range 16 {
		text := ""
		if i < len(header) {
			text = header[i]
		}
		fmt.Fprintf(&b, "%-128s", text)
	}
	if err := format.Encode(&b, []*raster.Image{m}, "GROUP4", nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// files returns the files for the tests.
func files(t testing.TB) map[string][]byte {
	size := "rpelcnt: 000070,000040"
	list := map[string][]byte{
		"simple":  file(t, 70, 40, "srcdocid: NONE", "rtype: 1", size, "rdensty: 0300"),
		"capital": file(t, 70, 40, "SRCDOCID: NONE", "RPELCNT:  70,  40", "RDENSTY:72"),
	}
	for _, path := range []int{0, 45, 90, 180, 270} {
		for _, direction := range []int{0, 90, 180, 270} {
			turn := fmt.Sprintf("rorient: %03d,%03d", path, direction)
			list[turn] = file(t, 70, 40, turn, size, "rdensty: 0200")
		}
	}
	return list
}

// TestEncode compares the writer with the C program.
func TestEncode(t *testing.T) {
	program := reftest.Find(t)
	for name, m := range reftest.Kinds(t, 61, 23) {
		for i := range 9 {
			t.Run(fmt.Sprint(name, " ", i), func(t *testing.T) {
				m.Orientation = raster.Orientation(i)
				m.Resolution = raster.Resolution{X: 60.5 * float64(i), Y: 10, Unit: raster.Unit(i % 3)}
				var file bytes.Buffer
				if err := format.Encode(&file, []*raster.Image{m}, "MIFF", nil); err != nil {
					t.Fatal(err)
				}
				o := format.EncodeOptions{}
				if i > 6 {
					o.Defines.Set("density", fmt.Sprint(1250.5*float64(i)))
				}
				filetest.SameWriter(t, program, file.Bytes(), "MIFF", "CALS", o)
			})
		}
	}
}

// Benchmark measures the reader and the writer.
func Benchmark(b *testing.B) {
	data := file(b, 1024, 1024, "rpelcnt: 1024,1024", "rdensty: 0300")
	var images []*raster.Image
	b.Run("decode", func(b *testing.B) {
		for b.Loop() {
			var err error
			if images, err = format.Decode(data, "CALS", nil); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("encode", func(b *testing.B) {
		for b.Loop() {
			if err := format.Encode(&bytes.Buffer{}, images, "CALS", nil); err != nil {
				b.Fatal(err)
			}
		}
	})
}

// TestDecode compares the reader with the C program.
func TestDecode(t *testing.T) {
	program := reftest.Find(t)
	for name, data := range files(t) {
		t.Run(name, func(t *testing.T) {
			if filetest.SameReader(t, program, data, "CALS") == nil {
				t.Error("there is no image")
			}
		})
	}
}

// TestDamaged compares files with errors with the C program.
func TestDamaged(t *testing.T) {
	program := reftest.Find(t)
	for name, data := range files(t) {
		for i := range uint64(25) {
			r := rand.New(rand.NewPCG(i, uint64(len(data))))
			bad := bytes.Clone(data)
			if i%5 == 4 {
				bad = bad[:i*90]
			}
			for range i % 4 {
				bad[r.IntN(min(len(bad), headerSize))] = byte(r.Uint32())
			}
			t.Run(fmt.Sprint(name, " ", i), func(t *testing.T) { filetest.SameReader(t, program, bad, "CALS") })
		}
	}
}

// FuzzDecode makes sure that no file stops the program.
func FuzzDecode(f *testing.F) {
	for _, data := range files(f) {
		f.Add(data)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		o := &format.DecodeOptions{Limits: &format.Limits{Width: 1000, Height: 1000, Memory: 1 << 26}}
		format.Decode(data, "CALS", o)
	})
}

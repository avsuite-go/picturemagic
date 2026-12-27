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

package txt

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/miff"
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/internal/reftest/filetest"
	"github.com/avsuite-go/picturemagic/raster"
)

// files has files that the reader accepts.
var files = []string{
	"3,1,0,255,srgb\n0,0: (1,2,3)  #010203  x\n1,0: (300,4%,5.9)\n2,0: (7,8,9)\n",
	"2,2,255,srgb\r\n1,1: (1,2,3)\r\n0,1: (4,5,6)\r\n0,1: (7,8,9)\r\n9,9: (1,1,1)\r\n",
	"2,2,0,65535,srgba\n(1,1) (1,2,3,4)\n0,0: 5 6 7 8 9\n\n-1,-1: (4)\nend",
	"2,1,0,1,gray\n0,0: (1)\n1,0: (0)\n",
	"2,1,0,1000,graya\n0,0: (900,1)\n1,0: (0,1000)\n",
	"2,1,0,4294967295,cmyka\n0,0: (1e9,0x1fff,3,4,5)\n1,0: (0,1000,1,2,4294967295)\n",
	"2,1,0,255,lab\n0,0: (1,2,3)\n1,0: srgb(5%,1000,1)\n",
	"1,1,0,255,srgb\n0,0: (1,2,3)\n" + signature + " 1,1,0,65535,gray\n0,0: (1000)\n",
	"1,1,0,300.5,srgb\n0,0: \"12\" 5,'8',{9} a(1,2) 6 b\n",
}

// TestReadReference compares the reader with the C program.
func TestReadReference(t *testing.T) {
	program := reftest.Find(t)
	for i, text := range files {
		for _, background := range []string{"", "red", "rgba(1,2,3,0.5)"} {
			t.Run(fmt.Sprintf("%d%s", i, background), func(t *testing.T) {
				var settings []string
				o := &format.DecodeOptions{}
				if background != "" {
					o.Defines.Set("background", background)
					settings = []string{"-background", background}
				}
				data := []byte(signature + " " + text)
				got, err := format.Decode(data, "", o)
				if err != nil {
					t.Fatal(err)
				}
				reftest.Same(t, got, program.Read(t, data, "TXT", settings...), 0)
			})
		}
	}
}

// images returns images with many kinds of colors.
func images(t testing.TB) map[string]*raster.Image {
	list := reftest.Kinds(t, 9, 7)
	list["cmyk"] = reftest.Noise(t, 5, 4, raster.CMYK)
	list["cmyka"] = reftest.Noise(t, 5, 4, raster.CMYK, raster.Alpha)
	list["lab"] = reftest.Noise(t, 5, 4, raster.Lab)
	list["hsl"] = reftest.Noise(t, 5, 4, raster.HSL, raster.Alpha)
	names, err := raster.New(700, 1, raster.SRGB, raster.Alpha)
	if err != nil {
		t.Fatal(err)
	}
	x := 0
	for n := range colors.All() {
		copy(names.Pix[4*x:], []float32{n.Red, n.Green, n.Blue, n.Alpha})
		x++
	}
	list["names"] = names
	return list
}

// TestWriteReference compares the bytes of the writer with the C program.
func TestWriteReference(t *testing.T) {
	program := reftest.Find(t)
	for name, m := range images(t) {
		var file strings.Builder
		if err := format.Encode(&file, []*raster.Image{m, m}, "MIFF", nil); err != nil {
			t.Fatal(err)
		}
		for _, to := range []string{"TXT", "SPARSE-COLOR"} {
			for _, settings := range [][2]string{{}, {"precision", "3"}} {
				t.Run(name+to+settings[0], func(t *testing.T) {
					o := format.EncodeOptions{}
					if settings[0] != "" {
						o.Defines.Set(settings[0], settings[1])
					}
					filetest.SameWriter(t, program, []byte(file.String()), "MIFF", to, o)
				})
			}
		}
	}
}

// TestDamaged makes sure that the reader gives an error for a damaged file.
func TestDamaged(t *testing.T) {
	for text, want := range map[string]error{
		"1,1,0,255,srgb":                               format.ErrCorrupt,
		"1,1,0,255,zork\n0,0: (1,2,3)\n":               format.ErrCorrupt,
		"1,1,0,255,zorka\n0,0: (1,2,3)\n":              format.ErrCorrupt,
		"1,1,0,0,srgb\n0,0: (1,2,3)\n":                 format.ErrCorrupt,
		"1,1,0,nan,srgb\n0,0: (1,2,3)\n":               format.ErrCorrupt,
		"1,1,0,1e99,srgb\n0,0: (1,2,3)\n":              format.ErrCorrupt,
		"0,1,0,255,srgb\n0,0: (1,2,3)\n":               format.ErrCorrupt,
		"9999,9999,0,255,srgb\n0,0: (1,2,3)\n":         format.ErrCorrupt,
		"99999999999999,9999999999999,0,255,srgb\n0,0": format.ErrCorrupt,
		"1,1,3,255,srgb\n0,0: (1,2,3)\n":               format.ErrUnsupported,
		"1,1":                                          format.ErrCorrupt,
	} {
		if _, err := format.Decode([]byte(signature+" "+text), "TXT", nil); !errors.Is(err, want) {
			t.Errorf("%q: the error is %v", text, err)
		}
	}
	if _, err := format.Decode([]byte("other text"), "TXT", nil); !errors.Is(err, format.ErrCorrupt) {
		t.Errorf("the error is %v", err)
	}
}

// FuzzDecode makes sure that no file stops the program.
func FuzzDecode(f *testing.F) {
	for _, text := range files {
		f.Add([]byte(signature + " " + text))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		o := &format.DecodeOptions{Limits: &format.Limits{Memory: 1 << 20}}
		images, err := format.Find("TXT").Read(data, o)
		if err != nil {
			return
		}
		if err := format.Encode(io.Discard, images, "TXT", nil); err != nil {
			t.Error(err)
		}
	})
}

// Benchmark measures an image with 1000×1000 pixels.
func Benchmark(b *testing.B) {
	m := reftest.Noise(b, 1000, 1000, raster.SRGB)
	var file strings.Builder
	if err := format.Encode(&file, []*raster.Image{m}, "TXT", nil); err != nil {
		b.Fatal(err)
	}
	b.Run("read", func(b *testing.B) {
		for b.Loop() {
			if _, err := format.Decode([]byte(file.String()), "", nil); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("write", func(b *testing.B) {
		for b.Loop() {
			if err := format.Encode(io.Discard, []*raster.Image{m}, "TXT", nil); err != nil {
				b.Fatal(err)
			}
		}
	})
}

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

package jbig_test

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/jbig"
	_ "github.com/avsuite-go/picturemagic/format/pnm"
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
)

// picture returns a black and white image with lines, areas and a regular pattern of dots.
//
// Parameters:
//   - width, height: the size.
func picture(t testing.TB, width, height int) *raster.Image {
	m, err := raster.New(width, height, raster.GRAY)
	if err != nil {
		t.Fatal(err)
	}
	for y := range height {
		for x, row := 0, m.Row(y); x < width; x++ {
			black := (x-y)%37 < 3 || (x-60)*(x-60)+(y-50)*(y-50) < 900 || x > width/2 && y > height/2 && (x%6-3)*(x%6-3)+(y%6-3)*(y%6-3) < 5
			if !black {
				row[x] = raster.Max
			}
		}
	}
	return m
}

// cases has the files of the C program for [picture], with the settings of the writer. The library of the C program selected all options.
var cases = []struct {
	file          string
	width, height int
	settings      string
}{
	{"small.jbig", 150, 133, ""}, {"layers.jbig", 300, 257, "density=100x90"}, {"three.jbig", 97, 200, "scene=3"},
	{"density.jbig", 200, 40, "density=70"},
}

// TestFiles compares the files with those of the C program. To make the files again, set the variable JBIG_REFERENCE to a program
// "magick" with the library for JBIG.
func TestFiles(t *testing.T) {
	program := os.Getenv("JBIG_REFERENCE")
	for _, c := range cases {
		m, o, path := picture(t, c.width, c.height), &format.EncodeOptions{}, filepath.Join("testdata", c.file)
		name, value, found := strings.Cut(c.settings, "=")
		if found {
			o.Defines.Set(name, value)
		}
		if program != "" {
			var file bytes.Buffer
			if err := format.Encode(&file, []*raster.Image{m}, "PGM", nil); err != nil {
				t.Fatal(err)
			}
			args := []string{"PGM:-"}
			if found {
				args = append(args, "-"+name, value)
			}
			command := exec.Command(program, append(args, path)...)
			command.Stdin = &file
			if out, err := command.CombinedOutput(); err != nil {
				t.Fatalf("%v: %s", err, out)
			}
		}
		want, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var got bytes.Buffer
		if err := format.Encode(&got, []*raster.Image{m}, "JBIG", o); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got.Bytes(), want) {
			t.Errorf("%s: the files are different, with %d and %d bytes", c.file, got.Len(), len(want))
		}
		images, err := format.Decode(want, "JBIG", nil)
		if err != nil {
			t.Fatal(err)
		}
		result := images[0]
		if len(result.Palette) != 2 || result.Compression != raster.CompressionJBIG2 || result.Resolution.X != 300 {
			t.Errorf("%s: the information is %v, %v, %v", c.file, result.Palette, result.Compression, result.Resolution)
		}
		for y := range m.Height() {
			for x, v := range m.Row(y) {
				if result.Row(y)[x*len(result.Channels())] != v {
					t.Fatalf("%s: the pixel %d,%d is different", c.file, x, y)
				}
			}
		}
	}
}

// TestList writes two images into one file.
func TestList(t *testing.T) {
	list := []*raster.Image{reftest.Noise(t, 40, 30, raster.SRGB), reftest.Noise(t, 7, 90, raster.GRAY)}
	var file bytes.Buffer
	if err := format.Encode(&file, list, "JBG", nil); err != nil {
		t.Fatal(err)
	}
	images, err := format.Decode(file.Bytes(), "JBG", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(images) != 2 || images[1].Width() != 7 || images[1].Height() != 90 {
		t.Errorf("the result has %d images", len(images))
	}
	size := first(t, list[0])
	for n := range file.Len() {
		if _, err := format.Decode(file.Bytes()[:n], "JBG", nil); err == nil && n != size {
			t.Fatalf("a file with %d bytes gives no error", n)
		}
	}
	if _, err := format.Decode(file.Bytes(), "JBG", &format.DecodeOptions{Limits: &format.Limits{Width: 20}}); !errors.Is(err, format.ErrLimit) {
		t.Errorf("a large image gives the error %v", err)
	}
}

// first returns the number of bytes for an image.
func first(t *testing.T, m *raster.Image) int {
	var file bytes.Buffer
	if err := format.Encode(&file, []*raster.Image{m}, "JBG", nil); err != nil {
		t.Fatal(err)
	}
	return file.Len()
}

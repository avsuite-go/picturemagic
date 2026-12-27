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

package fax_test

import (
	"bytes"
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/fax"
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
)

// options returns the options with the setting "size".
func options(size string) *format.DecodeOptions {
	o := &format.DecodeOptions{}
	if size != "" {
		o.Defines.Set("size", size)
	}
	return o
}

// TestReference compares the reader and the writer with the C program.
func TestReference(t *testing.T) {
	program := reftest.Find(t)
	r := rand.New(rand.NewPCG(1, 2))
	noise := make([]byte, 3000)
	for i := range noise {
		noise[i] = byte(r.Uint32() & r.Uint32() & r.Uint32()) // Many zeros give many marks.
	}
	for _, size := range [][2]int{{1, 1}, {33, 20}, {1728, 5}, {2700, 9}, {5300, 3}} {
		m := reftest.Noise(t, size[0], size[1], raster.GRAY)
		for x := range m.Row(0) { // Long runs.
			m.Row(0)[x] = 0
			if x > 2 && size[1] > 2 {
				m.Row(1)[x] = raster.Max
			}
		}
		for _, name := range []string{"FAX", "G3", "G4"} {
			var got bytes.Buffer
			if err := format.Encode(&got, []*raster.Image{m}, name, nil); err != nil {
				t.Fatal(err)
			}
			want, err := program.TryEncode(m, name)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got.Bytes(), want) {
				t.Errorf("%s: the files for %v are different", name, size)
			}
			if name != "FAX" {
				continue
			}
			for _, area := range []string{"", "1728x100", "1728x5", "40x20", "x7", "3000"} {
				read(t, program, want, name, area)
			}
			read(t, program, want[:len(want)-9], name, "1728x3")
			read(t, program, want[:len(want)/2], name, "1728x100")
		}
	}
	for _, size := range []string{"100x50", "1728x300", "3x2000"} {
		read(t, program, noise, "FAX", size)
	}
}

// read compares the reader with the C program.
//
// Parameters:
//   - data: the file.
//   - name: the format.
//   - size: the setting "size", or an empty text.
func read(t *testing.T, program reftest.Program, data []byte, name, size string) {
	t.Helper()
	images, err := format.Decode(data, name, options(size))
	var settings []string
	if size != "" {
		settings = []string{"-size", size}
	}
	// ImageMagick does not find the end of the data if they come from the standard input.
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, fail := program.Try(nil, append(settings, name+":"+file, "null:")...); fail != nil || err != nil {
		if (fail == nil) != (err == nil) {
			t.Errorf("%s with %d bytes, %q: the errors are %v and %v", name, len(data), size, err, fail)
		}
		return
	}
	reftest.Same(t, images, program.Read(t, data, name, settings...), 0)
}

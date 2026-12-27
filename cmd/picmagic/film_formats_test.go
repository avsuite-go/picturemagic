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

package main

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

// filmFormats are the command lines that write formats for films and for science, and read them again. The character ; is between two
// command lines.
const filmFormats = `noise.ppm out.fl32;pair.pam out.fl32;gray.pgm out.fl32;noise.ppm out.hdr;gray.pgm out.hdr;pair.pam out.hdr;noise.ppm -resize 7x9! out.hdr;
noise.ppm out.vicar;gray.pgm out.vicar;pair.pam out.vicar;noise.ppm out.fits;gray.pgm out.fits;pair.pam out.fts;gray.pgm -depth 16 out.fits;gray.pgm -depth 32 out.fits;
noise.ppm out.viff;gray.pgm out.viff;pair.pam out.viff;noise.ppm -colors 4 out.viff;noise.ppm -monochrome out.xv;
noise.ppm out.cin;noise.ppm -depth 10 out.cin;gray.pgm out.cin;pair.pam out.cin;noise.ppm -define dpx:film.format=35 out.cin;
noise.ppm out.dpx;noise.ppm -depth 10 out.dpx;noise.ppm -depth 12 -endian lsb out.dpx;gray.pgm out.dpx;gray.pgm -type truecolor out.dpx;pair.pam out.dpx;
noise.ppm -colorspace gray out.dpx;noise.ppm -colorspace ycbcr out.dpx;noise.ppm -alpha on -colorspace ycbcr -sampling-factor 2x2 out.dpx;noise.ppm -colorspace log out.dpx;
noise.ppm -set dpx:orientation.x_offset 7 out.dpx;noise.ppm -set dpx:orientation.x_offset 7 -crop 5x5+1+1 out.dpx;noise.ppm -set dpx:user.id me -orient left-top out.dpx`

// TestFilmFormats compares the results for [filmFormats] with those of the C program. The two programs write the same time.
func TestFilmFormats(t *testing.T) {
	t.Setenv("SOURCE_DATE_EPOCH", "1234567890")
	var lines [][]string
	for text := range strings.SplitSeq(filmFormats, ";") {
		lines = append(lines, strings.Fields(text))
	}
	compareAll(t, lines)
}

// TestEXR writes OpenEXR files and reads them again. The usual C program does not have this format, thus the test compares the image
// with the one before.
func TestEXR(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile("noise.ppm", []byte(sources["noise.ppm"]), 0o644); err != nil {
		t.Fatal(err)
	}
	// convert runs the program and returns the contents of the last file.
	convert := func(args ...string) string {
		var stderr bytes.Buffer
		if code := run(args, strings.NewReader(""), &bytes.Buffer{}, &stderr); code != 0 {
			t.Fatalf("%q: the result is %d, %s", args, code, &stderr)
		}
		data, err := os.ReadFile(args[len(args)-1])
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	want := convert("noise.ppm", "out.ppm")
	for _, method := range []string{"none", "rle", "zip", "piz"} {
		convert("noise.ppm", "-compress", method, "out.exr")
		if convert("out.exr", "-depth", "8", "out.ppm") != want {
			t.Errorf("%s: the samples are different", method)
		}
	}
}

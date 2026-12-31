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

package braille_test

import (
	"bytes"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/braille" // The format to test.
	_ "github.com/avsuite-go/picturemagic/format/pnm"
	"github.com/avsuite-go/picturemagic/internal/reftest"
)

// TestEncode writes a letter with 5×5 pixels. ImageMagick 7.1.2-39 uses incorrect pixels for most pictures, because it calculates the position
// of a pixel with an incorrect number of channels.
func TestEncode(t *testing.T) {
	images, err := format.Decode([]byte("P1\n5 5\n1 0 0 0 1\n1 1 0 0 1\n1 0 1 0 1\n1 0 0 1 1\n1 0 0 0 1\n"), "PBM", nil)
	if err != nil {
		t.Fatal(err)
	}
	images[0].Page.X, images[0].Page.Y = 7, -2
	images[0].Properties.Set("label", "N")
	const header = "Title: N\nX: 7\nY: -2\nWidth: 6\nHeight: 5\n\n"
	for name, want := range map[string]string{
		"BRF": header + "R'L\nB@B\n", "UBRL": header + "⡗⢄⡇\n⠁⠀⠁\n", "UBRL6": header + "⠗⠄⠇\n⠃⠈⠃\n",
		"ISOBRL": "\x57\x84\x47\x01\x00\x01", "ISOBRL6": "\x17\x04\x07\x03\x08\x03",
	} {
		var b bytes.Buffer
		if err := format.Encode(&b, images, name, nil); err != nil || b.String() != want {
			t.Errorf("%s is %q, not %q: %v", name, b.String(), want, err)
		}
	}
}

// TestDark compares a dark picture with the C program.
func TestDark(t *testing.T) {
	magick := reftest.Find(t)
	file := []byte("P1\n5 4\n11111 11111 11111 11111\n")
	images, err := format.Decode(file, "PBM", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"BRF", "UBRL", "UBRL6", "ISOBRL", "ISOBRL6"} {
		var b bytes.Buffer
		if err := format.Encode(&b, images, name, nil); err != nil {
			t.Fatal(err)
		}
		if want := magick.Run(t, file, "PBM:-", name+":-"); !bytes.Equal(b.Bytes(), want) {
			t.Errorf("%s is %q, not %q", name, b.Bytes(), want)
		}
	}
}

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

package ora_test

import (
	"archive/zip"
	"bytes"
	"errors"
	"slices"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/ora" // The format to test.
	_ "github.com/avsuite-go/picturemagic/format/png"
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
)

// file makes an archive with one file.
//
// Parameters:
//   - name: the name of the file in the archive.
//   - data: the file.
func file(t testing.TB, name string, data []byte) []byte {
	var b bytes.Buffer
	archive := zip.NewWriter(&b)
	w, err := archive.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// TestDecode reads a file, and files that are not correct.
func TestDecode(t *testing.T) {
	m := reftest.Noise(t, 9, 7, raster.SRGB, raster.Alpha)
	var picture bytes.Buffer
	if err := format.Encode(&picture, []*raster.Image{m}, "PNG", nil); err != nil {
		t.Fatal(err)
	}
	good := file(t, "mergedimage.png", picture.Bytes())
	images, err := format.Decode(good, "ORA", nil)
	if err != nil {
		t.Fatal(err)
	}
	want, err := format.Decode(picture.Bytes(), "PNG", nil)
	if err != nil || !slices.Equal(images[0].Pix, want[0].Pix) {
		t.Errorf("the pixels are different: %v", err)
	}
	for name, bad := range map[string][]byte{
		"empty": nil, "short": good[:len(good)-30], "other name": file(t, "stack.xml", nil), "no picture": file(t, "mergedimage.png", nil),
	} {
		if _, err := format.Decode(bad, "ORA", nil); !errors.Is(err, format.ErrCorrupt) {
			t.Errorf("%s: the error is %v", name, err)
		}
	}
}

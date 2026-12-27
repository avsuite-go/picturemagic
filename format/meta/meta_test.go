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

package meta

import (
	"bytes"
	"errors"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
)

// TestReadReference compares the reader with the C program.
func TestReadReference(t *testing.T) {
	program := reftest.Find(t)
	data := reftest.Profile("virtual/sRGB")
	for _, name := range []string{"ICC", "ICM"} {
		for _, background := range []string{"white", "rgba(10,20,30,0.5)"} {
			o := &format.DecodeOptions{}
			o.Defines.Set("background", background)
			got, err := format.Decode(data, name, o)
			if err != nil {
				t.Fatal(err)
			}
			reftest.Same(t, got, program.Read(t, data, name, "-background", background), 0)
			program.SameMetadata(t, got[0], data, name)
		}
	}
}

// TestCopy makes sure that the reader and the writer do not change the profile.
func TestCopy(t *testing.T) {
	data := reftest.Profile("virtual/Lab4")
	images, err := format.Decode(data, "ICM", nil)
	if err != nil {
		t.Fatal(err)
	}
	var file bytes.Buffer
	if err := format.Encode(&file, images, "ICC", nil); err != nil || !bytes.Equal(file.Bytes(), data) {
		t.Errorf("%d bytes, not %d: %v", file.Len(), len(data), err)
	}
}

// TestErrors examines an image without a profile, and a color that is not correct.
func TestErrors(t *testing.T) {
	m, err := raster.New(1, 1, raster.SRGB)
	if err != nil {
		t.Fatal(err)
	}
	if err := format.Encode(&bytes.Buffer{}, []*raster.Image{m}, "ICC", nil); !errors.Is(err, ErrMissing) {
		t.Errorf("the error is %v", err)
	}
	o := &format.DecodeOptions{}
	o.Defines.Set("background", "no color")
	if _, err := format.Decode([]byte("x"), "ICC", o); err == nil {
		t.Error("the reader accepts a color that is not correct")
	}
}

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

package inline_test

import (
	"bytes"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/gif"
	"github.com/avsuite-go/picturemagic/format/inline"
	_ "github.com/avsuite-go/picturemagic/format/png"
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
)

// TestAddresses writes images as addresses with the port and reads them with the C program, and in the opposite direction.
func TestAddresses(t *testing.T) {
	magick := reftest.Find(t)
	m := reftest.Noise(t, 13, 9, raster.SRGB, raster.Alpha)
	m.Depth = 8
	path := filepath.Join(t.TempDir(), "address.txt")
	for _, name := range []string{"PNG", "GIF"} {
		var address bytes.Buffer
		o := &format.EncodeOptions{}
		o.Defines.Set("inline:format", name)
		if err := format.Encode(&address, []*raster.Image{m}, "DATA", o); err != nil {
			t.Fatal(err)
		}
		if want := "data:image/" + strings.ToLower(name) + ";base64,"; !strings.HasPrefix(address.String(), want) {
			t.Errorf("%.40s does not start with %s", address.String(), want)
		}
		if err := os.WriteFile(path, address.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
		images, err := inline.Read(address.String(), nil)
		if err != nil {
			t.Fatal(err)
		}
		reftest.SamePixels(t, images[0], magick.Read(t, magick.Run(t, nil, "inline:"+path, "miff:-"), "MIFF")[0], 0)
	}
	var file bytes.Buffer
	if err := format.Encode(&file, []*raster.Image{m}, "PNG", &format.EncodeOptions{}); err != nil {
		t.Fatal(err)
	}
	images, err := format.Find("INLINE").Read(magick.Run(t, file.Bytes(), "PNG:-", "INLINE:-"), nil)
	if err != nil {
		t.Fatal(err)
	}
	reftest.SamePixels(t, images[0], magick.Read(t, file.Bytes(), "PNG")[0], 0)
}

// TestRead examines different forms of an address, and addresses that are not correct.
func TestRead(t *testing.T) {
	var file bytes.Buffer
	if err := format.Encode(&file, []*raster.Image{reftest.Noise(t, 5, 4, raster.SRGB)}, "PNG", &format.EncodeOptions{}); err != nil {
		t.Fatal(err)
	}
	data := base64.StdEncoding.EncodeToString(file.Bytes())
	for address, want := range map[string]error{
		"data:image/png;base64," + data:                          nil,
		"DATA:image/x-png;base64," + data[:9] + "\n " + data[9:]: nil,
		"data:image/png," + strings.TrimRight(data, "="):         nil,
		"data:image/gif;base64," + data:                          nil, // The data select the format.
		"image/png;base64," + data:                               inline.ErrAddress,
		"data:image/png;base64":                                  inline.ErrAddress,
		"data:image/png;base64,":                                 inline.ErrAddress,
		"data:image/png;base64,***":                              inline.ErrAddress,
		"data:image/zork;base64," + data:                         format.ErrUnknown,
		"data:image/inline;base64," + data:                       format.ErrUnknown,
		"data:," + data:                                          format.ErrUnknown,
	} {
		images, err := inline.Read(address, nil)
		if !errors.Is(err, want) || want == nil && (len(images) != 1 || images[0].Width() != 5) {
			t.Errorf("%.40s: the error is %v", address, err)
		}
	}
	if images, err := format.Find("DATA").Generate("image/png;base64,"+data, nil); err != nil || images[0].Height() != 4 {
		t.Errorf("a name without its prefix gives %v", err)
	}
	o := &format.EncodeOptions{}
	o.Defines.Set("inline:format", "INLINE")
	if err := format.Encode(&file, []*raster.Image{reftest.Noise(t, 5, 4, raster.SRGB)}, "INLINE", o); !errors.Is(err, format.ErrUnsupported) {
		t.Errorf("an address in an address gives %v", err)
	}
}

// FuzzRead makes sure that no address stops the program.
func FuzzRead(f *testing.F) {
	f.Add("data:image/png;base64,iVBORw0KGgo=")
	f.Fuzz(func(t *testing.T, address string) {
		_, _ = inline.Read(address, &format.DecodeOptions{Limits: &format.Limits{Width: 200, Height: 200}})
	})
}

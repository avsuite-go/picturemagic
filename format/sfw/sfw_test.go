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

package sfw_test

import (
	"bytes"
	"errors"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/sfw" // The format to test.
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
)

// file makes a file from a JPEG file.
//
// Parameters:
//   - data: the JPEG file.
func file(data []byte) []byte {
	result := append([]byte("SFW94A"), make([]byte, 30)...)
	result = append(result, 0xff, 0xc8)
	for i := 2; ; {
		kind, size := data[i+1], int(data[i+2])<<8+int(data[i+3])+2
		marker := map[byte]byte{0xe0: 0xd0, 0xdb: 0xcb, 0xc0: 0xa0, 0xda: 0xca}[kind]
		if marker != 0 {
			result = append(append(result, 0xff, marker), data[i+2:i+size]...)
		}
		i += size
		if kind == 0xda {
			result = append(result, data[i:len(data)-2]...)
			return append(result, 0xff, 0xc9, 0, 0, 0)
		}
	}
}

// jpeg makes a JPEG file with the usual tables.
//
// Parameters:
//   - width, height: the size in pixels.
//   - space: the color space.
func jpeg(t testing.TB, width, height int, space raster.Colorspace) []byte {
	var b bytes.Buffer
	o := &format.EncodeOptions{Quality: 90}
	o.Defines.Set("jpeg:optimize-coding", "false")
	if err := format.Encode(&b, []*raster.Image{reftest.Noise(t, width, height, space)}, "JPEG", o); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// TestDecode compares the image with the JPEG file that it comes from. ImageMagick 7.1.2-39 cannot read the format, because it opens its
// temporary file only for writing.
func TestDecode(t *testing.T) {
	program := reftest.Find(t)
	for _, space := range []raster.Colorspace{raster.SRGB, raster.GRAY} {
		t.Run(space.String(), func(t *testing.T) {
			data := jpeg(t, 40, 30, space)
			images, err := format.Decode(file(data), "", nil)
			if err != nil {
				t.Fatal(err)
			}
			flipped := program.Run(t, data, "JPEG:-", "-flip", "MIFF:-")
			reftest.Same(t, images, program.Read(t, flipped, "MIFF"), 0)
		})
	}
}

// TestDamaged makes sure that incorrect files give an error.
func TestDamaged(t *testing.T) {
	data := file(jpeg(t, 40, 30, raster.SRGB))
	for name, bad := range map[string][]byte{
		"empty": nil, "short": data[:100], "no image": data[:200], "no end": data[:len(data)-5],
		"no scan":  bytes.ReplaceAll(data, []byte{0xff, 0xca}, []byte{0xff, 0xcb}),
		"no start": bytes.ReplaceAll(data, []byte{0xff, 0xc8}, []byte{0xff, 0xc7}),
	} {
		if _, err := format.Decode(bad, "SFW", nil); !errors.Is(err, format.ErrCorrupt) {
			t.Errorf("%s: the error is %v", name, err)
		}
	}
}

// FuzzDecode makes sure that no file stops the program.
func FuzzDecode(f *testing.F) {
	f.Add(file(jpeg(f, 40, 30, raster.SRGB)))
	f.Fuzz(func(t *testing.T, data []byte) {
		o := &format.DecodeOptions{Limits: &format.Limits{Width: 1000, Height: 1000, Memory: 1 << 26}}
		format.Decode(data, "SFW", o)
	})
}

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

package camera_test

import (
	_ "embed"
	"errors"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/jpeg"
	_ "github.com/avsuite-go/picturemagic/media/camera"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/statistics"
)

// small is a DNG file with 64×48 samples, properties, XMP data and a thumbnail.
//
//go:embed testdata/small.dng
var small []byte

// decode reads the small file.
//
// Parameters:
//   - t: the test.
//   - defines: the settings, in pairs of a name and a value.
func decode(t *testing.T, defines ...string) []*raster.Image {
	t.Helper()
	o := &format.DecodeOptions{}
	for i := 0; i < len(defines); i += 2 {
		o.Defines.Set(defines[i], defines[i+1])
	}
	images, err := format.Decode(small, "dng", o)
	if err != nil {
		t.Fatal(err)
	}
	return images
}

// TestDecode compares the pictures with those of ImageMagick.
func TestDecode(t *testing.T) {
	for _, c := range []struct{ name, value, want string }{
		{"dng:use-camera-wb", "true", "c4fd191d3057b3b131646c2522bc439d4ca464155d1d925f122b104705fd6d65"},
		{"dng:use-camera-wb", "false", "5d4896f674e4884a4b2726f64b74eaf798e7ef91ca45570b7080928fe388f041"},
		{"dng:use_auto_wb", "true", "c4fd191d3057b3b131646c2522bc439d4ca464155d1d925f122b104705fd6d65"},
		{"dng:no-auto-bright", "true", "b1ffaba971ab0b1f0221d4148fcd2c7efbb0b3da26755934fea37938a2a5dfa2"},
		{"dng:output-color", "0", "7ae32d8bbce58e22a15719553e6d29126d4209e8b3e3f126b4958c10781551bf"},
		{"dng:output-color", "5", "51660415e3cced62d56c50a94686d7272ca2905db402c6acbaa38fa65996c910"},
		{"dng:interpolation-quality", "0", "3ed164ac69e5091f9e24e8b2c068bbca49b2c26f321514cfe6ba707779348bdc"},
		{"dng:interpolation-quality", "-1", "e69902ba80dcee9ce071f6bce8c9aba82df9aa537131a89d7093ec0ccffb4336"},
		{"dng:interpolation-quality", "12", "c5c191a5fca9d3cd73dff91e961bb19dfdc5eba490cc06a759716d005f8a7be0"},
	} {
		t.Run(c.name+c.value, func(t *testing.T) {
			m := decode(t, c.name, c.value)[0]
			if got := statistics.Signature(m, 0); got != c.want {
				t.Errorf("the signature is %s, want %s", got, c.want)
			}
		})
	}
}

// TestProperties examines the properties and the profiles.
func TestProperties(t *testing.T) {
	m := decode(t, "dng:read-thumbnail", "true")[0]
	for name, want := range map[string]string{
		"dng:make":                        "Example",
		"dng:camera.model.name":           "Camera One",
		"dng:software":                    "Firmware 1.0",
		"dng:serial.number":               "SN12345",
		"dng:create.date":                 "2020-05-17T10:20:30+00:00",
		"dng:exposure.time":               "1/125",
		"dng:f.number":                    "5.6",
		"dng:max.aperture.value":          "2.8",
		"dng:iso.setting":                 "200",
		"dng:focal.length":                "50.0 mm",
		"dng:focal.length.in.35mm.format": "75 mm",
		"dng:wb.rb.levels":                "2 1.5 1 0",
		"dng:thumbnail.type":              "jpeg",
	} {
		if got, _ := m.Properties.Get(name); got != want {
			t.Errorf("%s is %q, want %q", name, got, want)
		}
	}
	if want := (raster.Page{Width: 64, Height: 48, X: 2, Y: 2}); m.Page != want {
		t.Errorf("the page is %v, want %v", m.Page, want)
	}
	if m.Orientation != raster.RightTop {
		t.Errorf("the orientation is %v", m.Orientation)
	}
	for name, want := range map[string]int{"dng:thumbnail": 329, "xmp": 106} {
		data, _ := m.Profiles.Get(name)
		if got := len(data); got != want {
			t.Errorf("the profile %s has %d bytes, want %d", name, got, want)
		}
	}
}

// TestThumbnails reads only the thumbnail.
func TestThumbnails(t *testing.T) {
	images := decode(t, "dng:read-thumbnails", "true")
	if len(images) != 1 || images[0].Width() != 32 || images[0].Height() != 24 {
		t.Errorf("there are %d images, want one with 32×24 pixels", len(images))
	}
}

// TestDetect examines which format the start of a file selects.
func TestDetect(t *testing.T) {
	for want, start := range map[string]string{
		"CR2": "II*\x00\x10\x00\x00\x00CR\x02", "CR3": "\x00\x00\x00\x18ftypcrx ", "MRW": "\x00MRM", "RAF": "FUJIFILMCCD-RAW ",
		"RW2": "IIU\x00\x18\x00\x00\x00", "ORF": "IIRO\x08\x00\x00\x00", "CRW": "II\x1a\x00\x00\x00HEAPCCDR",
	} {
		if f, err := format.Detect([]byte(start+"................"), ""); err != nil || f.Name != want {
			t.Errorf("the format is %v (%v), want %s", f, err, want)
		}
	}
}

// TestErrors examines files that the package cannot read.
func TestErrors(t *testing.T) {
	limits := format.DefaultLimits
	limits.Width = 10
	for _, c := range []struct {
		name   string
		data   []byte
		limits *format.Limits
		want   error
	}{
		{"x3f", small, nil, format.ErrUnsupported},
		{"nef", []byte("not a photo"), nil, nil},
		{"dng", small[:3000], nil, format.ErrCorrupt},
		{"dng", small, &limits, format.ErrLimit},
	} {
		if _, err := format.Decode(c.data, c.name, &format.DecodeOptions{Limits: c.limits}); err == nil || c.want != nil && !errors.Is(err, c.want) {
			t.Errorf("%s: the error is %v, want %v", c.name, err, c.want)
		}
	}
}

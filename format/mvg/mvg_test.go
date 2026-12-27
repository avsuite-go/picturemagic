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

package mvg_test

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/avsuite-go/picturemagic/draw"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/mvg"
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
)

// drawing is a small drawing with a size.
const drawing = "viewbox 0 0 24 18\nfill red stroke blue stroke-width 1.5\ncircle 12,9 12,3\nfill none path 'M 1,1 Q 9,20 22,3'\n"

// options makes the options of a reader or writer from pairs of names and values.
func options(settings ...string) *format.DecodeOptions {
	o := &format.DecodeOptions{}
	for i := 0; i < len(settings); i += 2 {
		o.Defines.Set(settings[i], settings[i+1])
	}
	return o
}

// TestRead compares the images with the C program.
func TestRead(t *testing.T) {
	magick := reftest.Find(t)
	for _, test := range []struct {
		text     string
		settings []string
	}{
		{drawing, nil},
		{drawing, []string{"size", "30x25"}},
		{drawing, []string{"density", "192"}},
		{drawing, []string{"density", "192x48"}},
		{drawing, []string{"density", "72", "size", "30x25"}},
		{drawing, []string{"background", "none"}},
		{drawing, []string{"background", "#1234"}},
		{"viewbox 2,3,12.4,9.6\nrectangle 3,3 8,8", nil},
		{"\t VIEWBOX 0 0 8 9 \nfill lime point 3,3", nil},
		{"viewbox 0 0 0 0\nviewbox 0 0 5 5\npoint 1,1", nil},
		{"rectangle 3,3 8,8\x00bogus", []string{"size", "12x12"}},
	} {
		t.Run(test.text+strings.Join(test.settings, " "), func(t *testing.T) {
			got, err := format.Find("MVG").Read([]byte(test.text), options(test.settings...))
			if err != nil {
				t.Fatal(err)
			}
			var args []string
			for i := 0; i < len(test.settings); i += 2 {
				args = append(args, "-"+test.settings[i], test.settings[i+1])
			}
			reftest.SamePixels(t, got[0], magick.Read(t, []byte(test.text), "MVG", args...)[0], 1e-6)
		})
	}
}

// TestWrite makes sure that the writer writes the drawing of an image.
func TestWrite(t *testing.T) {
	images, err := format.Find("MVG").Read([]byte(drawing), nil)
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := format.Encode(&b, images, "MVG", &format.EncodeOptions{}); err != nil || b.String() != drawing {
		t.Errorf("%q, %v", b.String(), err)
	}
	b.Reset()
	o := &format.EncodeOptions{}
	o.Defines.Set(mvg.Setting, "point 1,1")
	if err := format.Encode(&b, images, "MVG", o); err != nil || b.String() != "point 1,1" {
		t.Errorf("the setting gives %q, %v", b.String(), err)
	}
	if err := format.Encode(&b, []*raster.Image{reftest.Noise(t, 3, 3, raster.SRGB)}, "MVG", &format.EncodeOptions{}); !errors.Is(err, mvg.ErrNone) {
		t.Errorf("an image without a drawing gives %v", err)
	}
}

// TestErrors makes sure that drawings without a size, with a size that is too large, and with a name of a file give an error.
func TestErrors(t *testing.T) {
	const file = "image over 0,0 0,0 'a.png'"
	for _, test := range []struct {
		text     string
		settings []string
		want     error
	}{
		{"point 1,1", nil, mvg.ErrSize},
		{"viewbox 0 0 0.4 9", nil, mvg.ErrSize},
		{"viewbox 0 0 9 9", []string{"density", "1"}, mvg.ErrSize},
		{"viewbox 0 0 90000 90000", nil, format.ErrLimit},
		{"viewbox 0 0 9 9", []string{"mvg:max-canvas-area", "80"}, format.ErrLimit},
		{"@a.mvg", []string{"size", "9x9"}, mvg.ErrHeader},
		{"bogus", []string{"size", "9x9"}, draw.ErrSyntax},
		{file, []string{"size", "9x9"}, draw.ErrDenied},
		{file, []string{"size", "9x9", "mvg:external-references", "false"}, draw.ErrDenied},
		{file, []string{"size", "9x9", "mvg:external-references", "true", "svg:external-references", "false"}, draw.ErrDenied},
		{file, []string{"size", "9x9", "mvg:external-references", "true"}, os.ErrNotExist},
		{"image over 0,0 0,0 'data:image/png;base64,AAAA'", []string{"size", "9x9"}, format.ErrUnknown},
	} {
		o := options(test.settings...)
		o.Open = func(string) ([]*raster.Image, error) { return nil, os.ErrNotExist }
		if _, err := format.Find("MVG").Read([]byte(test.text), o); !errors.Is(err, test.want) {
			t.Errorf("%s %v: the error is %v", test.text, test.settings, err)
		}
	}
}

// FuzzRead makes sure that no drawing stops the program.
func FuzzRead(f *testing.F) {
	f.Add(drawing)
	f.Fuzz(func(t *testing.T, text string) {
		o := &format.DecodeOptions{Limits: &format.Limits{Width: 200, Height: 200}}
		_, _ = format.Find("MVG").Read([]byte(text), o)
	})
}

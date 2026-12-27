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

package canvas

import (
	"errors"
	"testing"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
)

// TestReference compares the images with those of the C program.
func TestReference(t *testing.T) {
	program := reftest.Find(t)
	for _, test := range []struct{ name, text, size, background string }{
		{"XC", "red", "", ""},
		{"XC", "gray(50%)", "7x3", ""},
		{"CANVAS", "rgba(10,20,30,0.25)", "5x5", ""},
		{"XC", "", "3x2", "#123456789abc"},
		{"XC", "cmyk(10%,20%,30%,40%)", "3x2", ""},
		{"NULL", "", "4x4", "navy"},
	} {
		o := &format.DecodeOptions{}
		var args []string
		for name, value := range map[string]string{"size": test.size, "background": test.background} {
			if value != "" {
				o.Defines.Set(name, value)
				args = append(args, "-"+name, value)
			}
		}
		images, err := format.Find(test.name).Make(test.text, o)
		if err != nil {
			t.Fatal(err)
		}
		images[0].Depth = 32 // The file for the comparison has this depth.
		reftest.Same(t, images, program.Read(t, program.Run(t, nil, append(args, test.name+":"+test.text, "-depth", "32", "-define", "quantum:format=floating-point", "miff:-")...), "miff"), 0)
	}
}

// TestErrors examines colors and sizes that are not permitted.
func TestErrors(t *testing.T) {
	if _, err := format.Find("XC").Make("nothing", nil); !errors.Is(err, colors.ErrUnknown) {
		t.Errorf("the error is %v", err)
	}
	o := &format.DecodeOptions{Limits: &format.Limits{Width: 10}}
	o.Defines.Set("size", "11x1")
	if _, err := format.Find("XC").Make("red", o); !errors.Is(err, format.ErrLimit) {
		t.Errorf("the error is %v", err)
	}
	images, err := format.Find("NULL").Make("", nil)
	if err != nil || images[0].Pix[3] != raster.Max || images[0].Pix[0] != raster.Max {
		t.Errorf("the image is %v, %v", images, err)
	}
	if err := format.Encode(nil, images, "NULL", nil); err != nil {
		t.Error(err)
	}
}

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

package html_test

import (
	"bytes"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/html" // The format to test.
	_ "github.com/avsuite-go/picturemagic/format/png"
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
)

// page is the file of ImageMagick for a picture with 20×10 pixels and a label.
const page = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE html PUBLIC "-//W3C//DTD XHTML 1.0 Strict//EN" "http://www.w3.org/TR/xhtml1/DTD/xhtml1-strict.dtd">
<html>
<head>
<title>a&lt;b</title>
</head>
<body style="text-align: center;">
<h1>o&apos;ut.html</h1><div>
<img usemap="#o&apos;ut" src="o&apos;ut.png" style="border: 0;" alt="Image map" />
<map id="o&apos;ut" name="o&apos;ut">
  <area href="o&apos;ut.html" shape="rect" coords="0,0,19,9" alt="" />
</map>
</div>
</body>
</html>
`

// TestEncode examines the three files of a page.
func TestEncode(t *testing.T) {
	m := reftest.Noise(t, 20, 10, raster.SRGB)
	m.Properties.Set("label", "a<b")
	files := map[string][]byte{}
	var b bytes.Buffer
	o := &format.EncodeOptions{Path: "directory/o'ut.html", Beside: func(extension string, data []byte) error {
		files[extension] = data
		return nil
	}}
	if err := format.Encode(&b, []*raster.Image{m}, "HTML", o); err != nil || b.String() != page {
		t.Errorf("the page is %s, %v", b.String(), err)
	}
	want := `<map id="o&apos;ut" name="o&apos;ut">
  <area href="o&apos;ut_map.shtml" shape="rect" coords="0,0,19,9" alt="" />
</map>
`
	if got := string(files["_map.shtml"]); got != want {
		t.Errorf("the map is %s", got)
	}
	images, err := format.Decode(files[".png"], "PNG", nil)
	if err != nil || images[0].Width() != 20 {
		t.Errorf("the picture is not correct: %v", err)
	}
	if err := format.Encode(&b, []*raster.Image{m}, "HTML", nil); err == nil {
		t.Error("the writer accepts a page without a file name")
	}
}

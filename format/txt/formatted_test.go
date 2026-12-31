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

package txt

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/miff"
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/internal/reftest/filetest"
	"github.com/avsuite-go/picturemagic/raster"
)

// formatted is a text for FTXT with its settings.
type formatted struct{ text, space, pattern, separator, alpha string }

// options returns the settings for the reader, and for the C program.
func (f formatted) options() (*format.DecodeOptions, []string) {
	o, arguments := &format.DecodeOptions{}, []string{"-size", "3x2", "-colorspace", f.space}
	o.Defines.Set("size", "3x2")
	o.Defines.Set("colorspace", f.space)
	for name, value := range map[string]string{"ftxt:format": f.pattern, "ftxt:chsep": f.separator, "ftxt:hasalpha": f.alpha} {
		if value != "" {
			o.Defines.Set(name, value)
			arguments = append(arguments, "-define", name+"="+value)
		}
	}
	return o, arguments
}

// correct has texts that are correct. The size of the image is 3×2 pixels.
var correct = []formatted{
	{"0,0:1,2,3\n1,0:10.5,2e3,-3\n2,1:100%,5%,#fF\n0,1:0x1.8p+3,0xA,0x.8P4 \r\n9,9:1,2,3", "sRGB", "", "", ""},
	{"0,1:7\n", "Gray", "", "", ""},
	{"0,1:7;8;9;10;500|", "CMYK", `\x,\y:\c|`, ";", "on"},
	{"1 2 3 4\n5 6 7 8\n9 10 11 12\n13 14 15 16\n", "sRGB", `\v\n`, " ", "true"},
	{"a\\10%/20%/30%!junk\na\\0%/200%/-30%!\n", "Lab", `a\\\p!\j\n`, "/", ""},
	{"0.25\n0.5\r\n1!\n1\n0\n0!\n", "sRGB", `\o!\n`, `\n`, ""},
	{"#1,#ff,#FFFF|#10000,#0,7|", "sRGB", `\h|`, "", ""},
	{"0x1p+0,0x1.fp15,0x0|", "RGB", `\f|`, "", ""},
	{"red\nsrgb(10%,20%,30%)\n#123456\nhsl(120,50%,50%)\ngray(77)\nblue\n", "sRGB", `\s\n`, "", ""},
	{"red\nsrgba(10%,20%,30%,0.5)\n#12345678\n", "HSL", `\s\n`, "", "1"},
	{"red\nrgb(10%,20%,30%)\n#123456\ncmyk(10,20,30,40)\n", "RGB", `\H\n`, "", ""},
	{"red\ncmyk(10,20,30,40)\n", "CMYK", `\H\n`, "", ""},
	{"y=1 x=2 white\ny=0 x=1 lime\n", "Gray", `y=\y x=\x \s\n`, "", ""},
}

// TestPatternReference compares the reader with the C program.
func TestPatternReference(t *testing.T) {
	program := reftest.Find(t)
	for _, f := range correct {
		o, arguments := f.options()
		got, err := format.Find("FTXT").Read([]byte(f.text), o)
		if err != nil {
			t.Errorf("%q: %v", f.text, err)
			continue
		}
		reftest.Same(t, got, program.Read(t, []byte(f.text), "FTXT", arguments...), 0.01)
	}
}

// TestPatternDamaged makes sure that the reader and the C program refuse a text that does not agree with the pattern.
func TestPatternDamaged(t *testing.T) {
	program := reftest.Find(t)
	for _, f := range []formatted{
		{"", "sRGB", "", "", ""},
		{"0,0:1,2\n", "sRGB", "", "", ""},
		{"0,0:1,2,3,4\n", "sRGB", "", "", ""},
		{"0,0:1,2,z\n", "sRGB", "", "", ""},
		{"0,0:1,2,3 z\n", "sRGB", "", "", ""},
		{"0,a:1,2,3\n", "sRGB", "", "", ""},
		{"0,99999999999999999999:1,2,3\n", "sRGB", "", "", ""},
		{"0;0:1,2,3\n", "sRGB", "", "", ""},
		{"0,0", "sRGB", "", "", ""},
		{"1,2,3|", "sRGB", `\p|`, "", ""},
		{"1%,2%,3%|", "sRGB", `\v|`, "", ""},
		{"1%,2%,3%|", "sRGB", `\o|`, "", ""},
		{"#1,#2,#|", "sRGB", `\h|`, "", ""},
		{"0x1p+0,0x1.fp15,0x|", "sRGB", `\f|`, "", ""},
		{"notacolor|", "sRGB", `\s|`, "", ""},
		{"abc", "sRGB", `\q`, "", ""},
	} {
		o, arguments := f.options()
		if _, err := format.Find("FTXT").Read([]byte(f.text), o); !errors.Is(err, format.ErrCorrupt) {
			t.Errorf("%q: the error is %v", f.text, err)
		}
		if _, err := program.Try([]byte(f.text), append(arguments, "FTXT:-", "MIFF:-")...); err == nil {
			t.Errorf("%q: the C program gives no error", f.text)
		}
	}
	for _, f := range []formatted{{"1", "Gray", `\c\`, "", ""}, {"1", "Gray", "", "", ""}} {
		o, _ := f.options()
		if f.pattern == "" {
			o.Defines.Delete("size")
		}
		if _, err := format.Find("FTXT").Read([]byte(f.text), o); err == nil {
			t.Errorf("%q: there is no error", f.text)
		}
	}
}

// TestPatternWriteReference compares the bytes of the writer with the C program, and reads the exact files again.
func TestPatternWriteReference(t *testing.T) {
	program := reftest.Find(t)
	for name, m := range images(t) {
		var file strings.Builder
		if err := format.Encode(&file, []*raster.Image{m}, "MIFF", nil); err != nil {
			t.Fatal(err)
		}
		for _, pattern := range []string{"", `\v|\p|\o|\h|\f|\j\n`, `\s|\H|\|\q|\y \x\n`} {
			t.Run(name+pattern, func(t *testing.T) {
				o := format.EncodeOptions{}
				if pattern != "" {
					o.Defines.Set("ftxt:format", pattern)
					o.Defines.Set("ftxt:chsep", " ")
				}
				filetest.SameWriter(t, program, []byte(file.String()), "MIFF", "FTXT", o)
			})
		}
		exact := format.EncodeOptions{}
		exact.Defines.Set("ftxt:format", `\f\n`)
		var text bytes.Buffer
		if err := format.Encode(&text, []*raster.Image{m}, "FTXT", &exact); err != nil {
			t.Fatal(err)
		}
		o := &format.DecodeOptions{Defines: exact.Defines}
		o.Defines.Set("size", fmt.Sprintf("%dx%d", m.Width(), m.Height()))
		o.Defines.Set("colorspace", m.Space.String())
		if m.Has(raster.Alpha) {
			o.Defines.Set("ftxt:hasalpha", "true")
		}
		again, err := format.Find("FTXT").Read(text.Bytes(), o)
		if err != nil {
			t.Fatal(name, err)
		}
		if !m.Has(raster.Index) && !slices.Equal(again[0].Pix, m.Pix) {
			t.Errorf("%s: the pixels are different", name)
		}
	}
}

// FuzzPattern makes sure that no text and no pattern stops the program.
func FuzzPattern(f *testing.F) {
	for _, c := range correct {
		f.Add([]byte(c.text), c.pattern, c.separator)
	}
	f.Fuzz(func(t *testing.T, data []byte, pattern, separator string) {
		o, _ := formatted{space: "sRGB", pattern: pattern, separator: separator}.options()
		images, err := format.Find("FTXT").Read(data, o)
		if err != nil {
			return
		}
		if err := format.Encode(&bytes.Buffer{}, images, "FTXT", &format.EncodeOptions{Defines: o.Defines}); err != nil {
			t.Error(err)
		}
	})
}

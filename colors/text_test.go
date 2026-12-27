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

package colors

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/avsuite-go/picturemagic/raster"
)

// describe returns the text that the C program in testdata prints after the text of the color.
func describe(s Spec) string {
	alpha := 0
	if s.HasAlpha {
		alpha = 1
	}
	return fmt.Sprintf("%v\t%d\t%d\t%.9g %.9g %.9g %.9g %.9g\t%s\t%s\t%s",
		s.Space, s.Depth, alpha, s.Red, s.Green, s.Blue, s.Black, s.Alpha, s.Name(6), s.Function(6), s.Hex())
}

// TestGolden compares the colors with the results of the C library in testdata/golden.txt.
func TestGolden(t *testing.T) {
	data, err := os.ReadFile("testdata/golden.txt")
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.Lines(string(data)) {
		text, want, _ := strings.Cut(strings.TrimSuffix(line, "\n"), "\t")
		s, err := Parse(text)
		if want == "0" {
			if !errors.Is(err, ErrUnknown) || s.Color != (raster.Color{Alpha: raster.Max}) {
				t.Errorf("%q gives %v and the error %v", text, s, err)
			}
			continue
		}
		if got := "1\t" + describe(s); got != want || err != nil {
			t.Errorf("%q gives\n%s, not\n%s, error %v", text, got, want, err)
		}
	}
}

// TestAt examines an empty text and the color of a pixel.
func TestAt(t *testing.T) {
	if s, err := Parse(" "); err != nil || s.Name(6) != "white" {
		t.Errorf("an empty text gives %v, %v", s, err)
	}
	m, err := raster.New(2, 1, raster.CMYK, raster.Alpha)
	if err != nil {
		t.Fatal(err)
	}
	copy(m.Pix[5:], []float32{0, 257, 514, 771, raster.Max})
	if got := At(m, 1, 0).Function(6); got != "cmyka(0,1,2,3,1)" {
		t.Errorf("the pixel is %s", got)
	}
	if got := At(m, 1, 0).Tuple(false, 6); got != "(0,257,514,771,65535)" {
		t.Errorf("the components are %s", got)
	}
}

// FuzzParse makes sure that no text stops the program.
func FuzzParse(f *testing.F) {
	for _, text := range []string{"red", "#fff", "rgb(1,2%,3 / 4)", "color(cmyk 1 2)", "hsla(-1e300,1,1)", "device-(("} {
		f.Add(text)
	}
	f.Fuzz(func(t *testing.T, text string) {
		if s, err := Parse(text); err == nil {
			describe(s)
		}
	})
}

// BenchmarkParse measures three usual colors.
func BenchmarkParse(b *testing.B) {
	for b.Loop() {
		for _, text := range []string{"DarkSeaGreen", "#8080ff", "rgba(10%,20%,30%,0.5)"} {
			if _, err := Parse(text); err != nil {
				b.Fatal(err)
			}
		}
	}
}

// TestStandards makes sure that a name has the color of the permitted standards.
func TestStandards(t *testing.T) {
	if _, err := ParseStandard("RebeccaPurple", XPM); err == nil {
		t.Error("a name of a different standard has a color")
	}
	for text, want := range map[string]string{"#ff0000": "red", "#010203": ""} {
		s, err := ParseStandard(text, XPM)
		if name := s.StandardName(XPM); err != nil || name != want {
			t.Errorf("%s: the name %q and the error %v", text, name, err)
		}
	}
}

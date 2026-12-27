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

package label

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/avsuite-go/picturemagic/fonts"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/internal/testfonts"
	"github.com/avsuite-go/picturemagic/raster"
)

// options returns the options of a format, and the same options for the C program.
//
// Parameters:
//   - pairs: the names and the values.
func options(pairs ...string) (*format.DecodeOptions, []string) {
	o := &format.DecodeOptions{Typesetter: &fonts.Typesetter{}}
	var args []string
	for i := 0; i < len(pairs); i += 2 {
		name, value := pairs[i], pairs[i+1]
		o.Defines.Set(name, value)
		if strings.Contains(name, ":") {
			args = append(args, "-define", name+"="+value)
		} else {
			args = append(args, "-"+name, value)
		}
	}
	return o, args
}

// TestRandomTexts compares images from random texts with the C program.
func TestRandomTexts(t *testing.T) {
	magick := reftest.Find(t)
	font := testfonts.Path(t, testfonts.TrueType)
	blank := reftest.Noise(t, 1, 1, raster.SRGB)
	r := rand.New(rand.NewPCG(5, 6))
	pick := func(words ...string) string { return words[r.IntN(len(words))] }
	for i := range 400 {
		pairs := []string{"font", font}
		option := func(chance float64, name string, values ...string) {
			if r.Float64() < chance {
				pairs = append(pairs, name, pick(values...))
			}
		}
		name := []string{"LABEL", "CAPTION"}[i%2]
		option(0.6, "size", "100x", "120x80", "60x200", "201x33", "x50")
		option(0.4, "pointsize", "7", "12", "16.5", "31", "0")
		option(0.4, "gravity", "NorthWest", "North", "NorthEast", "West", "Center", "East", "SouthWest", "South", "SouthEast")
		option(0.3, "stroke", "red", "#12345680")
		option(0.3, "strokewidth", "0.5", "2", "3.3")
		option(0.2, "background", "none", "yellow", "#12345680")
		option(0.2, "undercolor", "yellow", "#12345680")
		option(0.2, "kerning", "-1", "2")
		option(0.2, "interword-spacing", "-3", "12.4")
		option(0.2, "interline-spacing", "-4", "9.6")
		option(0.2, "density", "100", "60x120")
		option(0.1, "direction", "right-to-left")
		option(0.2, "word-break", "break-word")
		option(0.2, strings.ToLower(name)+":max-pointsize", "20", "0")
		option(0.2, strings.ToLower(name)+":start-pointsize", "8", "60")
		option(0.2, "caption:split", "true")
		text := ""
		for range 1 + r.IntN(8) {
			text += pick("Hamburg", "A", "to", "of", "AVATAR", "To,", "é", "漢字", "Hamburgefonstiv") + pick(" ", " ", "  ", "\n", "\n\n")
		}
		text = strings.TrimSpace(text)
		t.Run(fmt.Sprintf("%s %q %q", name, text, pairs[2:]), func(t *testing.T) {
			t.Parallel()
			o, args := options(pairs...)
			got, err := format.Find(name).Make(text, o)
			if err != nil {
				t.Fatal(err)
			}
			want := magick.Apply(t, blank, append(args, name+":"+text, "-delete", "0")...)
			reftest.SamePixels(t, got[0], want[0], 0)
		})
	}
}

// TestPages compares the pages of a text file with the C program.
func TestPages(t *testing.T) {
	magick := reftest.Find(t)
	font := testfonts.Path(t, testfonts.TrueType)
	texts := map[string]string{
		"empty": "", "short": "Hamburg\nof", "long": strings.Repeat("Ham burg  of\r\n\r\nTo AVATAR", 60), "wide": strings.Repeat("Hamburg ", 1000),
	}
	list := [][]string{nil, {"page", "300x200+10+10"}, {"page", "420x595", "density", "100x50", "pointsize", "9"}, {"page", "300x200+10+10", "gravity", "center", "background", "yellow"}}
	for name, text := range texts {
		for _, pairs := range list {
			t.Run(fmt.Sprint(name, pairs), func(t *testing.T) {
				o, args := options(append([]string{"font", font}, pairs...)...)
				got, err := format.Find("TEXT").Read([]byte(text), o)
				if err != nil {
					t.Fatal(err)
				}
				want := magick.Read(t, []byte(text), "TEXT", args...)
				if len(got) != len(want) {
					t.Fatalf("the file has %d pages, not %d", len(got), len(want))
				}
				for i := range want {
					reftest.SamePixels(t, got[i], want[i], 0)
				}
			})
		}
	}
}

// TestErrors makes sure that the formats give an error if a text is not possible.
func TestErrors(t *testing.T) {
	o, _ := options("font", testfonts.Path(t, testfonts.TrueType))
	for _, name := range []string{"LABEL", "CAPTION"} {
		if _, err := format.Find(name).Make("a", nil); !errors.Is(err, format.ErrUnsupported) {
			t.Errorf("%s: without a typesetter, the error is %v", name, err)
		}
		if _, err := format.Find(name).Make(strings.Repeat("a", 1<<20), o); err == nil {
			t.Errorf("%s: a long text gives no error", name)
		}
	}
	if _, err := format.Find("LABEL").Make("", o); err == nil {
		t.Error("an empty label gives no error")
	}
}

// FuzzPages makes sure that no text file stops the program.
func FuzzPages(f *testing.F) {
	f.Add([]byte("Ham\nburg"))
	o, _ := options("font", testfonts.Path(f, testfonts.TrueType), "page", "90x50+3+3")
	f.Fuzz(func(t *testing.T, data []byte) { _, _ = format.Find("TEXT").Read(data, o) })
}

// BenchmarkCaption measures the time to select the size of the letters for an image with 1000 columns and 500 rows.
func BenchmarkCaption(b *testing.B) {
	text := strings.TrimSpace(strings.Repeat("Hamburg of AVATAR ", 20))
	o, _ := options("font", testfonts.Path(b, testfonts.TrueType), "size", "1000x500")
	for b.Loop() {
		if _, err := format.Find("CAPTION").Make(text, o); err != nil {
			b.Fatal(err)
		}
	}
}

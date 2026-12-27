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
package geometry

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/avsuite-go/picturemagic/raster"
)

// field returns the text that the C program in testdata prints for an area.
func field(flags Flags, r Rect) string {
	return fmt.Sprintf("%x %d %d %d %d", uint32(flags), r.Width, r.Height, r.X, r.Y)
}

// TestGolden compares all functions with the results of the C library in testdata/golden.txt.
func TestGolden(t *testing.T) {
	data, err := os.ReadFile("testdata/golden.txt")
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.Lines(string(data)) {
		want := strings.Split(strings.TrimSuffix(line, "\n"), "\t")
		var width, height, gravity int
		var page raster.Page
		if _, err := fmt.Sscan(want[0], &width, &height, &page.Width, &page.Height, &gravity); err != nil {
			t.Fatal(err)
		}
		m, err := raster.New(width, height, raster.GRAY)
		if err != nil {
			t.Fatal(err)
		}
		m.Page = page

		text := want[1]
		v, flags := Parse(text)
		got := []string{fmt.Sprintf("%x %.17g %.17g %.17g %.17g %.17g", uint32(flags), v.Rho, v.Sigma, v.Xi, v.Psi, v.Chi)}
		r := Rect{7, 9, 11, 13}
		flags = Absolute(text, &r)
		got = append(got, field(flags, r))
		r, flags, _ = Region(text, width, height)
		got = append(got, field(flags, r))
		r, flags, _ = Page(text, m)
		got = append(got, field(flags, r))
		r, flags, _ = Aligned(text, m, Gravity(gravity))
		got = append(got, field(flags, r))
		for i, name := range []string{"Parse", "Absolute", "Region", "Page", "Aligned"} {
			if got[i] != want[i+2] {
				t.Errorf("%s(%q) for %s: %s, the C program has %s", name, text, want[0], got[i], want[i+2])
			}
		}
	}
}

// TestInvalid examines texts that are not geometries.
func TestInvalid(t *testing.T) {
	m, _ := raster.New(5, 5, raster.GRAY)
	for _, text := range []string{"", "abc", strings.Repeat("1", maxLength)} {
		if IsValid(text) {
			t.Errorf("%.9q is valid", text)
		}
		_, _, err := Region(text, 5, 5)
		_, _, err2 := Page(text, m)
		_, _, err3 := Aligned(text, m, Center)
		if !errors.Is(err, ErrInvalid) || !errors.Is(err2, ErrInvalid) || !errors.Is(err3, ErrInvalid) {
			t.Errorf("%.9q: the errors are %v, %v and %v", text, err, err2, err3)
		}
	}
}

// TestGravity reads and writes the names.
func TestGravity(t *testing.T) {
	for g := GravityUnknown; g <= SouthEast; g++ {
		if parsed, ok := ParseGravity(strings.ToLower(g.String())); !ok || parsed != g {
			t.Errorf("%v becomes %v, %v", g, parsed, ok)
		}
	}
	if g, ok := ParseGravity("south-east"); !ok || g != SouthEast {
		t.Errorf("south-east becomes %v, %v", g, ok)
	}
	if _, ok := ParseGravity("up"); ok {
		t.Error("the name up is known")
	}
}

// FuzzParse makes sure that no text causes a panic or a negative size.
func FuzzParse(f *testing.F) {
	f.Add("50%x20+3-4!", 1, 5)
	f.Fuzz(func(t *testing.T, text string, width, gravity int) {
		m, err := raster.New(max(width%99, 1), 9, raster.GRAY)
		if err != nil {
			t.Skip()
		}
		Parse(text)
		a, _, _ := Region(text, m.Width(), m.Height())
		b, _, _ := Page(text, m)
		c, _, _ := Aligned(text, m, Gravity(uint(gravity)%10))
		for _, r := range []Rect{a, b, c} {
			if r.Width < 0 || r.Height < 0 {
				t.Errorf("%q gives the size %d×%d", text, r.Width, r.Height)
			}
		}
	})
}

// BenchmarkRegion measures a usual geometry.
func BenchmarkRegion(b *testing.B) {
	for b.Loop() {
		Region("50%x20+3-4", 640, 480)
	}
}

// TestPaper examines the names of the paper sizes.
func TestPaper(t *testing.T) {
	for text, want := range map[string]string{
		"a4": "595x842>", "A4+10+20": "595x842+10+20>", "letter>": "612x792>", "100x50": "100x50", "archa": "648x864>", "": "",
	} {
		if got := Paper(text); got != want {
			t.Errorf("%q gives %q, not %q", text, got, want)
		}
	}
}

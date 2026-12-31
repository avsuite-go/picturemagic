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

package pango_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/avsuite-go/picturemagic/fonts"
	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/pango" // The format to test.
	"github.com/avsuite-go/picturemagic/internal/testfonts"
	"github.com/avsuite-go/picturemagic/raster"
)

// draw makes an image from a text. All fonts are the same file.
//
// Parameters:
//   - text: the text with its markup.
//   - settings: the names and the values of the settings.
func draw(t testing.TB, text string, settings ...string) *raster.Image {
	t.Helper()
	catalog := &fonts.Catalog{}
	catalog.Add(&fonts.Font{Name: "Test", Family: "Test", Weight: 400, Style: "normal", Glyphs: testfonts.Path(t, testfonts.TrueType)})
	o := &format.DecodeOptions{Typesetter: &fonts.Typesetter{Catalog: catalog}}
	o.Defines.Set("font", "Test")
	for i := 0; i < len(settings); i += 2 {
		o.Defines.Set(settings[i], settings[i+1])
	}
	images, err := format.Find("PANGO").Make(text, o)
	if err != nil {
		t.Fatalf("%q: %v", text, err)
	}
	return images[0]
}

// ink returns the box around all pixels that a function selects.
//
// Parameters:
//   - m: the image.
//   - selected: tells if a color is in the box.
func ink(m *raster.Image, selected func(c raster.Color) bool) (left, top, right, bottom int) {
	left, top = m.Width(), m.Height()
	for y := range m.Height() {
		for x := range m.Width() {
			if selected(m.ColorAt(x, y)) {
				left, right, top, bottom = min(left, x), max(right, x+1), min(top, y), max(bottom, y+1)
			}
		}
	}
	return
}

// dark tells if a color is almost black.
func dark(c raster.Color) bool { return c.Red+c.Green+c.Blue < raster.Max }

// red tells if a color is red.
func red(c raster.Color) bool { return c.Red > 0.9*raster.Max && c.Green+c.Blue < 0.2*raster.Max }

// TestSizes compares the sizes of texts with different markup.
func TestSizes(t *testing.T) {
	usual := draw(t, "word")
	width, height := usual.Width(), usual.Height()
	for _, c := range []struct {
		text      string
		isWider   bool
		isTaller  bool
		sameWidth bool
	}{
		{"<big>word</big>", true, true, false},
		{`<span size="200%">word</span>`, true, true, false},
		{`<span size="x-large">word</span>`, true, true, false},
		{`<span font="Test 24">word</span>`, true, true, false},
		{`<span size="20pt">word</span>`, true, true, false},
		{`<span letter_spacing="2pt">word</span>`, true, false, false},
		{"word<sup>word</sup>", true, true, false},
		{"word<sub>word</sub>", true, true, false},
		{"word\nword", false, true, true},
		{"<u>word</u>", false, false, true},
		{"w&#111;rd", false, false, true},
		{"a\tb", true, false, false},
	} {
		m := draw(t, c.text)
		if m.Width() > width+1 != c.isWider || m.Height() > height != c.isTaller || c.sameWidth && m.Width() != width {
			t.Errorf("%q: %dx%d, and the usual text has %dx%d", c.text, m.Width(), m.Height(), width, height)
		}
	}
	if m := draw(t, "word", "page", "0x0+10+5"); m.Width() != width+20 || m.Height() != height+10 {
		t.Errorf("with margins: %dx%d", m.Width(), m.Height())
	}
	if m := draw(t, "word", "density", "192"); m.Width() < 2*width-4 || m.Width() > 2*width+4 {
		t.Errorf("with the density 192: %dx%d", m.Width(), m.Height())
	}
}

// TestColors examines the colors of the letters, the background and the lines.
func TestColors(t *testing.T) {
	for _, text := range []string{
		`<span color="red">HHH</span>`, `<span background="#f00">  a</span>`, `<span underline="double" underline_color="red">HH</span>`,
		`<span strikethrough="true" strikethrough_color="red">HH</span>`, `<span overline="single" overline_color="red">HH</span>`,
		`<span underline="low" underline_color="red">HH</span>`, `<span underline="error" underline_color="red">HH</span>`,
	} {
		m := draw(t, text, "pointsize", "40")
		if left, _, right, _ := ink(m, red); right-left < m.Width()/2 {
			t.Errorf("%s: the red part is from %d to %d", text, left, right)
		}
	}
	m := draw(t, `<span background="red" bgalpha="50%">   </span>`)
	if c := m.ColorAt(3, 3); c.Green < 0.4*raster.Max || c.Green > 0.6*raster.Max {
		t.Errorf("a half transparent background gives %v", c)
	}
}

// TestRows examines the ends of the rows and their positions.
func TestRows(t *testing.T) {
	const text = "one two three four five six seven eight nine ten"
	height := draw(t, "one").Height()
	for _, c := range []struct {
		rows     int
		settings []string
	}{
		{1, nil},
		{5, []string{"size", "100"}},
		{5, []string{"size", "100", "pango:wrap", "word-char"}},
		{1, []string{"size", "100", "pango:ellipsize", "end"}},
		{1, []string{"size", "100", "pango:ellipsize", "start"}},
		{1, []string{"size", "100", "pango:ellipsize", "middle"}},
	} {
		if m := draw(t, text, c.settings...); m.Height() < height*c.rows-3 || m.Height() > height*c.rows+3 {
			t.Errorf("%v: the height is %d, and that of a row is %d", c.settings, m.Height(), height)
		}
	}
	letters := draw(t, strings.Repeat("m", 40), "size", "100", "pango:wrap", "char")
	if letters.Height() < 3*height {
		t.Errorf("rows that end after a letter: the height is %d", letters.Height())
	}
	for _, c := range []struct {
		settings    []string
		left, right bool // The text is near this side.
	}{
		{[]string{"pango:align", "left"}, true, false}, {[]string{"pango:align", "right"}, false, true},
		{[]string{"gravity", "center"}, false, false}, {[]string{"direction", "right-to-left"}, false, true},
		{[]string{"pango:indent", "50"}, false, false},
	} {
		m := draw(t, "H", append(c.settings, "size", "200x30")...)
		left, _, right, _ := ink(m, dark)
		if left < 20 != c.left || right > 180 != c.right {
			t.Errorf("%v: the text is from %d to %d", c.settings, left, right)
		}
	}
	m := draw(t, "a H\nH", "size", "200", "pango:justify", "true")
	if _, _, right, _ := ink(m, dark); right > 60 {
		t.Errorf("the last row of a paragraph is wide: %d", right)
	}
	m = draw(t, "HH HH HH HH HH HH HH HH HH HH HH HH", "size", "110", "pango:justify", "true")
	if _, _, right, _ := ink(m, dark); right < 106 {
		t.Errorf("a justified text ends at %d", right)
	}
}

// TestPlain examines texts that are not markup.
func TestPlain(t *testing.T) {
	plain := draw(t, "&lt;b&gt;a&lt;/b&gt;")
	for _, c := range [][]string{{"<b>a</b>", "pango:markup", "false"}, {"&lt;b&gt;a&lt;/b&gt;"}} {
		if m := draw(t, c[0], c[1:]...); m.Width() != plain.Width() {
			t.Errorf("%q: the width is %d, not %d", c, m.Width(), plain.Width())
		}
	}
	for _, wrong := range []string{"<b>a", "a & b", "<x>a</x>", `<b size="1">a</b>`, `<span size="q">a</span>`, `<span color="nocolor">a</span>`,
		`<span rise="nan">a</span>`, `<span alpha="101%">a</span>`, `<span what="1">a</span>`} {
		if m := draw(t, wrong); m.Width() < 25 {
			t.Errorf("%q: the width is only %d", wrong, m.Width())
		}
	}
	if one, two := draw(t, "a\nb"), draw(t, "a\nb", "pango:single-paragraph", "true"); two.Height() >= one.Height() {
		t.Error("the setting pango:single-paragraph has no effect")
	}
	if m := draw(t, ""); m.Height() < 10 {
		t.Errorf("an empty text has the height %d", m.Height())
	}
}

// TestErrors examines margins that are too large and a call without fonts.
func TestErrors(t *testing.T) {
	o := &format.DecodeOptions{Typesetter: &fonts.Typesetter{Catalog: &fonts.Catalog{}}}
	o.Defines.Set("size", "10x10")
	o.Defines.Set("page", "0x0+10+10")
	if _, err := format.Find("PANGO").Make("a", o); err == nil {
		t.Error("margins that are too large give no error")
	}
	if _, err := format.Find("PANGO").Make("a", &format.DecodeOptions{}); err == nil {
		t.Error("no error without fonts")
	}
}

// Fuzz makes sure that no text causes a panic.
func Fuzz(f *testing.F) {
	f.Add(`<span font="Test 24" rise="5pt">a <b>b</b></span>`, 100, "end")
	f.Add("a\tb\ncde fgh", 20, "middle")
	f.Fuzz(func(t *testing.T, text string, width int, ellipsize string) {
		limits := format.Limits{Width: 2000, Height: 2000, Memory: 1 << 26}
		catalog := &fonts.Catalog{}
		catalog.Add(&fonts.Font{Name: "Test", Family: "Test", Weight: 400, Glyphs: testfonts.Path(t, testfonts.TrueType)})
		o := &format.DecodeOptions{Limits: &limits, Typesetter: &fonts.Typesetter{Catalog: catalog}}
		o.Defines.Set("size", fmt.Sprint(width%500))
		o.Defines.Set("pango:ellipsize", ellipsize)
		format.Find("PANGO").Make(text, o)
	})
}

// Benchmark draws a long text.
func Benchmark(b *testing.B) {
	text := strings.Repeat("The quick <b>brown</b> fox <u>jumps</u> over the lazy dog. ", 60)
	for b.Loop() {
		draw(b, text, "size", "500")
	}
}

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

package fonts

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/avsuite-go/picturemagic/draw"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/internal/testfonts"
	"github.com/avsuite-go/picturemagic/raster"
)

// catalog returns the fonts for the tests, and the directory with their files.
func catalog(t testing.TB) (*Catalog, string) {
	t.Helper()
	directory, c := testfonts.Directory(t), &Catalog{}
	if err := c.LoadFile(filepath.Join(directory, File)); err != nil {
		t.Fatal(err)
	}
	return c, directory
}

// TestCatalog examines the fonts of a file with the format of type.xml.
func TestCatalog(t *testing.T) {
	c, directory := catalog(t)
	var names []string
	for f := range c.All() {
		names = append(names, f.Name)
	}
	if want := []string{"Old", "Secret", "Slanted", "Upright"}; !slices.Equal(names, want) {
		t.Errorf("the fonts are %q, not %q", names, want)
	}
	want := Font{Name: "Old", Description: "Old Light", Family: "Helvetica", Weight: 300, Style: "oblique", Stretch: "expanded",
		Encoding: "AdobeStandard", Glyphs: filepath.Join(directory, "type1.pfb"), Metrics: filepath.Join(directory, "type1.afm"),
		Source: filepath.Join(directory, File)}
	if got := c.Find("OLD"); got == nil || *got != want {
		t.Errorf("the font is %+v, not %+v", got, want)
	}
	if f := c.Find("Secret"); f == nil || !f.Hidden || f.Weight != 700 {
		t.Errorf("the hidden font is %+v", f)
	}
	if c.Find("Lost") != nil {
		t.Error("a font without a file is in the catalog")
	}
}

// TestInclude makes sure that a file can include other files, but not itself for all time.
func TestInclude(t *testing.T) {
	_, directory := catalog(t)
	c := &Catalog{}
	text := `<typemap><include file="type.xml"/><include file="own.xml"/><type name="Mine" glyphs="truetype.ttf"/></typemap>`
	path := filepath.Join(directory, "own.xml")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = c.Load([]byte(text), path)
	if c.Find("Upright") == nil || c.Find("Mine") == nil {
		t.Error("the fonts are not in the catalog")
	}
}

// TestSystemFonts examines the names that the package reads from font files.
func TestSystemFonts(t *testing.T) {
	_, directory := catalog(t)
	if err := os.WriteFile(filepath.Join(directory, "damaged.ttf"), []byte("\x00\x01\x00\x00\xff\xff\xff\xff\xff\xff\xff\xff\xff"), 0o600); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range systemFonts([]string{"", directory, "/nothing"}) {
		got = append(got, fmt.Sprintf("%s %s %s %d", filepath.Base(f.Glyphs), f.Style, f.Stretch, f.Weight))
		if f.Name == "" || f.Family == "" || strings.Contains(f.Name, " ") {
			t.Errorf("the name %q or the family %q is not correct", f.Name, f.Family)
		}
	}
	want := []string{"opentype.otf italic normal 400", "truetype.ttf normal normal 400", "type1.pfb normal normal 400"}
	if !slices.Equal(got, want) {
		t.Errorf("the fonts are %q, not %q", got, want)
	}
}

// TestSelection compares the selected fonts with the C program.
func TestSelection(t *testing.T) {
	magick := reftest.Find(t)
	c, directory := catalog(t)
	magick = magick.With("MAGICK_CONFIGURE_PATH=" + directory)
	m := reftest.Noise(t, 60, 30, raster.SRGB)
	for _, name := range []string{"", "font Slanted", "font nothing", "font-family Tests", "font-family others", "font-family Wingdings",
		`font-family "'Not here', Tests"`, "font-family system"} {
		for _, style := range []string{"", "italic", "oblique", "any"} {
			for _, weight := range []string{"", "bold", "lighter", "500"} {
				for _, stretch := range []string{"", "condensed", "ultra-expanded", "any"} {
					commands := name
					for _, setting := range [][2]string{{"style", style}, {"weight", weight}, {"stretch", stretch}} {
						if setting[1] != "" {
							commands += " font-" + setting[0] + " " + setting[1]
						}
					}
					t.Run(commands, func(t *testing.T) {
						t.Parallel()
						s := draw.NewSettings()
						s.Typesetter = &Typesetter{Catalog: c}
						commands += " font-size 20 text 2,20 'Hamburg'"
						got, err := draw.Commands(m, commands, s)
						if err != nil {
							t.Fatal(err)
						}
						reftest.Same(t, []*raster.Image{got}, magick.Apply(t, m, "-draw", commands), 0)
					})
				}
			}
		}
	}
}

// sample is a text with its settings.
type sample struct {
	text, position string
	at             draw.Point
	args           []string // The same settings for the C program.
	draw.Settings
}

// randomSample returns a text with random settings.
//
// Parameters:
//   - r: the source of the numbers.
//   - directory: the directory with the fonts.
func randomSample(r *rand.Rand, directory string) sample {
	pick := func(words ...string) string { return words[r.IntN(len(words))] }
	s := sample{Settings: draw.NewSettings()}
	font := filepath.Join(directory, pick(testfonts.TrueType, testfonts.OpenType, testfonts.Type1))
	s.args = []string{"-font", font}
	set := &raster.Properties{}
	set.Set("font", font)
	option := func(chance float64, name string, values ...string) {
		if r.Float64() < chance {
			value := pick(values...)
			set.Set(name, value)
			s.args = append(s.args, "-"+name, value)
		}
	}
	option(0.8, "pointsize", "7", "12", "16.5", "31", "50")
	option(0.6, "gravity", "NorthWest", "North", "NorthEast", "West", "Center", "East", "SouthWest", "South", "SouthEast")
	option(0.4, "fill", "red", "none", "#12345680", "white")
	option(0.3, "stroke", "red", "none", "#12345680", "navy")
	option(0.2, "strokewidth", "0.5", "2", "3.3")
	option(0.3, "undercolor", "yellow", "#12345680")
	option(0.3, "kerning", "-1", "2", "3.7")
	option(0.3, "interword-spacing", "-3", "5", "12.4")
	option(0.3, "interline-spacing", "-4", "5", "9.6")
	option(0.3, "density", "100", "60x120", "72")
	option(0.1, "direction", "right-to-left")
	if r.IntN(8) == 0 {
		set.Set("antialias", "false")
		s.args = append(s.args, "+antialias")
	}
	for range 1 + r.IntN(8) {
		s.text += pick("Hamburg", "A", "to", "of", "AVATAR", "To,", "10%%", "é", "漢字", "e#", "fi") + pick(" ", " ", "  ", "\n", "\n\n")
	}
	s.text = strings.TrimSpace(s.text)
	var err error
	if s.Settings, err = draw.ReadSettings(set); err != nil {
		panic(err)
	}
	s.position = pick("0", "+10+30", "30x20+5+5", "90", "-45+20-3", "1.5x-20+9.123456789+7")
	v, flags := geometry.Parse(s.position)
	if !flags.Has(geometry.HasHeight) {
		v.Sigma = v.Rho
	}
	s.at = draw.Point{X: v.Xi, Y: v.Psi}
	x, y := draw.Rotation(v.Rho), draw.Rotation(v.Sigma)
	s.Affine = draw.Affine{SX: x.SX, RX: x.RX, RY: y.RY, SY: y.SY}
	return s
}

// TestRandomTexts compares random texts with the C program.
func TestRandomTexts(t *testing.T) {
	magick := reftest.Find(t)
	_, directory := catalog(t)
	r := rand.New(rand.NewPCG(1, 2))
	kinds := reftest.Kinds(t, 97, 76)
	names := make([]string, 0, len(kinds))
	for name := range kinds {
		names = append(names, name)
	}
	slices.Sort(names)
	for i := range 400 {
		s := randomSample(r, directory)
		m := kinds[names[i%len(names)]]
		t.Run("", func(t *testing.T) {
			t.Parallel()
			s.Typesetter = &Typesetter{}
			got, err := draw.Annotate(m, strings.ReplaceAll(s.text, "%%", "%"), s.at, s.Settings)
			if err != nil {
				t.Fatal(err)
			}
			reftest.SamePixels(t, got, magick.Apply(t, m, append(s.args, "-annotate", s.position, s.text)...)[0], 0)
			if t.Failed() {
				t.Logf("%q", s.args)
			}
		})
	}
}

// TestDecorations compares the lines at a text with the C program.
func TestDecorations(t *testing.T) {
	magick := reftest.Find(t)
	path := testfonts.Path(t, testfonts.OpenType)
	m := reftest.Noise(t, 97, 76, raster.SRGB, raster.Alpha)
	for _, decoration := range []string{"none", "underline", "overline", "line-through"} {
		for _, more := range []string{"", "text-align center", "text-align right", "stroke red", "rotate 20 scale 1.5,0.7", "fill 'gray(30%)'", "fill #123456",
			"stroke 'rgb(10.5,3,9)'", "text-undercolor pink letter-spacing 4 interword-spacing 3 interline-spacing 5"} {
			commands := "font-size 20 decorate " + decoration + " " + more + " text 30,30 'Ham burg\nof AV'"
			t.Run(commands, func(t *testing.T) {
				t.Parallel()
				s := draw.NewSettings()
				s.Typesetter, s.Text.Font = &Typesetter{}, path
				got, err := draw.Commands(m, commands, s)
				if err != nil {
					t.Fatal(err)
				}
				reftest.Same(t, []*raster.Image{got}, magick.Apply(t, m, "-font", path, "-draw", commands), 0)
			})
		}
	}
}

// TestErrors examines the errors and the messages of a typesetter.
func TestErrors(t *testing.T) {
	c, directory := catalog(t)
	damaged := filepath.Join(directory, "damaged.ttf")
	if err := os.WriteFile(damaged, []byte("no font"), 0o600); err != nil {
		t.Fatal(err)
	}
	denied := errors.New("not permitted")
	var messages []string
	list := []struct {
		name string
		Typesetter
		text draw.TextSettings
		want error
	}{
		{"a damaged file", Typesetter{Catalog: c}, draw.TextSettings{Font: damaged}, ErrRead},
		{"no fonts", Typesetter{Catalog: &Catalog{}}, draw.TextSettings{}, ErrRead},
		{"an encoding that is not known", Typesetter{Catalog: c}, draw.TextSettings{Font: filepath.Join(directory, testfonts.TrueType), Encoding: "Big5"}, ErrEncoding},
		{"no permission", Typesetter{Catalog: c, Read: func(string) ([]byte, error) { return nil, denied }}, draw.TextSettings{}, denied},
		{"a name that is not known", Typesetter{Catalog: c, Warn: func(err error) { messages = append(messages, err.Error()) }}, draw.TextSettings{Font: "x"}, nil},
	}
	for _, test := range list {
		s := draw.NewSettings()
		s.Text = test.text
		s.Text.Size = 12
		for range 2 {
			if _, err := test.Measure("a", &s); !errors.Is(err, test.want) {
				t.Errorf("%s: the error is %v, not %v", test.name, err, test.want)
			}
		}
	}
	if len(messages) != 1 || !strings.Contains(messages[0], "'x'") {
		t.Errorf("the messages are %q", messages)
	}
}

// TestFixed makes sure that the fixed font replaces the names, but not the files.
func TestFixed(t *testing.T) {
	c, directory := catalog(t)
	var read []string
	typesetter := &Typesetter{Catalog: c, Fixed: filepath.Join(directory, testfonts.Type1), Read: func(path string) ([]byte, error) {
		read = append(read, filepath.Base(path))
		return os.ReadFile(path)
	}}
	for _, font := range []string{"Slanted", filepath.Join(directory, testfonts.TrueType), "Slanted"} {
		s := draw.NewSettings()
		s.Text.Font = font
		if _, err := typesetter.Measure("a", &s); err != nil {
			t.Fatal(err)
		}
	}
	if want := []string{testfonts.Type1, testfonts.TrueType}; !slices.Equal(read, want) {
		t.Errorf("the typesetter reads %q, not %q", read, want)
	}
}

// FuzzDescribe makes sure that a damaged font file does not stop the program.
func FuzzDescribe(f *testing.F) {
	for _, name := range []string{testfonts.TrueType, testfonts.OpenType, testfonts.Type1} {
		data, err := os.ReadFile(testfonts.Path(f, name))
		if err != nil {
			f.Fatal(err)
		}
		f.Add(data)
	}
	path := filepath.Join(f.TempDir(), "font.ttf")
	f.Fuzz(func(t *testing.T, data []byte) {
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
		describe(path)
	})
}

// FuzzLoad makes sure that a damaged list of fonts does not stop the program.
func FuzzLoad(f *testing.F) {
	f.Add(`<typemap><type name="a" glyphs="/dev/null" weight="bold"/><include file="b"/></typemap>`)
	f.Fuzz(func(t *testing.T, text string) { _ = (&Catalog{}).Load([]byte(text), "/nothing/type.xml") })
}

// BenchmarkAnnotate measures the time for a text with 1000 letters on an image with 1000 columns and 1000 rows.
func BenchmarkAnnotate(b *testing.B) {
	path := testfonts.Path(b, testfonts.TrueType)
	m := reftest.Noise(b, 1000, 1000, raster.SRGB, raster.Alpha)
	text := strings.TrimSpace(strings.Repeat(strings.Repeat("Hamburg AV", 5)+"\n", 20))
	for name, change := range map[string]func(*draw.Settings){
		"filled": func(*draw.Settings) {}, "stroked": func(s *draw.Settings) { s.Stroke = raster.White },
		"turned": func(s *draw.Settings) { s.Affine = draw.Rotation(30) },
	} {
		b.Run(name, func(b *testing.B) {
			s := draw.NewSettings()
			s.Typesetter, s.Text.Font, s.Text.Size = &Typesetter{}, path, 24
			change(&s)
			for b.Loop() {
				if _, err := draw.Annotate(m, text, draw.Point{X: 20, Y: 40}, s); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// BenchmarkMeasure measures the time to calculate the size of a line with 50 letters.
func BenchmarkMeasure(b *testing.B) {
	s, typesetter := draw.NewSettings(), &Typesetter{}
	s.Text.Font = testfonts.Path(b, testfonts.TrueType)
	for b.Loop() {
		if _, err := typesetter.Measure(strings.Repeat("Hamburg AV", 5), &s); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkSystemFonts measures the time to find the fonts of the computer.
func BenchmarkSystemFonts(b *testing.B) {
	for b.Loop() {
		systemFonts(directories())
	}
}

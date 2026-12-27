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

package draw

import (
	"bytes"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"strings"
	"testing"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
)

// lines returns the lines of a test file.
func lines(t testing.TB) []string {
	t.Helper()
	text, err := os.ReadFile("testdata/commands.txt")
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(text)), "\n")
}

// compare does the commands with the port and with the C program.
//
// Parameters:
//   - m: the image.
//   - commands: the text in the language MVG.
//   - s: the settings.
//   - tolerance: refer to [reftest.Same].
//   - args: the same settings for the C program.
func compare(t *testing.T, magick reftest.Program, m *raster.Image, commands string, s Settings, tolerance float64, args ...string) {
	t.Helper()
	got, err := Commands(m, commands, s)
	if err != nil {
		t.Fatal(err)
	}
	reftest.Same(t, []*raster.Image{got}, magick.Apply(t, m, append(args, "-draw", commands)...), tolerance)
}

// TestCommands compares the commands in a file with the C program.
func TestCommands(t *testing.T) {
	magick := reftest.Find(t)
	for kind, m := range reftest.Kinds(t, 37, 26) {
		for _, line := range lines(t) {
			t.Run(kind+"/"+line, func(t *testing.T) {
				t.Parallel()
				compare(t, magick, m, line, NewSettings(), 0)
			})
		}
	}
	for _, space := range []raster.Colorspace{raster.CMYK, raster.RGB, raster.LinearGRAY} {
		m := reftest.Noise(t, 37, 26, space)
		for _, line := range lines(t) {
			t.Run(space.String()+"/"+line, func(t *testing.T) {
				t.Parallel()
				compare(t, magick, m, line, NewSettings(), 0)
			})
		}
	}
}

// randomCommands returns commands with random numbers.
//
// Parameters:
//   - r: the source of the numbers.
func randomCommands(r *rand.Rand) string {
	var b strings.Builder
	n := func(from, to float64) string { return fmt.Sprintf("%.4g", from+r.Float64()*(to-from)) }
	p := func() string { return n(-10, 50) + "," + n(-10, 40) }
	pick := func(words ...string) string { return words[r.IntN(len(words))] }
	color := func() string {
		return pick("none", "red", "white", "black", "gray40", fmt.Sprintf("#%08x", r.Uint32()), fmt.Sprintf("#%06x", r.Uint32()>>8))
	}
	settings := []func() string{
		func() string { return "fill " + color() },
		func() string { return "stroke " + color() },
		func() string { return "stroke-width " + n(0, 9) },
		func() string { return "stroke-linecap " + pick("butt", "round", "square") },
		func() string { return "stroke-linejoin " + pick("bevel", "round", "miter") },
		func() string { return "stroke-miterlimit " + pick("1", "2", "4", "20") },
		func() string {
			return "stroke-dasharray " + pick("none", n(0.5, 9), n(1, 9)+","+n(1, 9), n(1, 5)+" "+n(1, 5)+" "+n(1, 5))
		},
		func() string { return "stroke-dashoffset " + n(-3, 20) },
		func() string { return "stroke-antialias " + pick("0", "1", "1") },
		func() string { return "fill-rule " + pick("evenodd", "nonzero") },
		func() string { return pick("fill-", "stroke-", "") + "opacity " + n(0, 1) },
		func() string { return "rotate " + n(-180, 180) },
		func() string { return "translate " + n(-5, 5) + "," + n(-5, 5) },
		func() string { return "scale " + n(0.3, 2) + "," + n(-1, 2) },
		func() string { return pick("skewX ", "skewY ") + n(-40, 40) },
		func() string { return "push graphic-context" },
	}
	path := func() string {
		text := "M " + p()
		for range 1 + r.IntN(6) {
			text += pick(" L "+p(), " l "+p(), " H "+n(0, 40), " v "+n(-20, 20), " C "+p()+" "+p()+" "+p(), " s "+p()+" "+p(), " Q "+p()+" "+p(),
				" T "+p(), " A "+n(1, 20)+","+n(1, 20)+" "+n(0, 90)+" "+pick("0", "1")+","+pick("0", "1")+" "+p(), " z", " z m "+p(), " M "+p())
		}
		return "path '" + text + "'"
	}
	list := func(least int) string {
		text := ""
		for range least + r.IntN(4) {
			text += " " + p()
		}
		return text
	}
	drawings := []func() string{
		func() string { return "point " + p() },
		func() string { return "line " + p() + " " + p() },
		func() string { return "rectangle " + p() + " " + p() },
		func() string {
			return "roundRectangle " + n(-5, 15) + "," + n(-5, 10) + " " + n(16, 45) + "," + n(12, 30) + " " + n(0, 9) + "," + n(0, 9)
		},
		func() string { return "circle " + p() + " " + p() },
		func() string {
			return "ellipse " + p() + " " + n(0, 20) + "," + n(0, 20) + " " + n(-90, 400) + "," + n(-90, 400)
		},
		func() string { return "arc " + p() + " " + p() + " " + n(-90, 400) + "," + n(-90, 400) },
		func() string { return "polyline" + list(2) },
		func() string { return "polygon" + list(3) },
		func() string { return "bezier" + list(3) },
		path, path,
	}
	open := 0
	for range 1 + r.IntN(4) {
		for range r.IntN(5) {
			text := settings[r.IntN(len(settings))]()
			if strings.HasPrefix(text, "push") {
				open++
			}
			b.WriteString(text + " ")
		}
		b.WriteString(drawings[r.IntN(len(drawings))]() + " ")
		if open > 0 && r.IntN(2) == 0 {
			open--
			b.WriteString("pop graphic-context ")
		}
	}
	return b.String()
}

// TestRandomCommands compares random commands with the C program.
func TestRandomCommands(t *testing.T) {
	magick := reftest.Find(t)
	r := rand.New(rand.NewPCG(3, 4))
	m := reftest.Noise(t, 37, 26, raster.SRGB, raster.Alpha)
	for range 300 {
		commands := randomCommands(r)
		t.Run("", func(t *testing.T) {
			t.Parallel()
			compare(t, magick, m, commands, NewSettings(), 0)
			if t.Failed() {
				t.Log(commands)
			}
		})
	}
}

// TestSettings compares the settings at the start with the C program.
func TestSettings(t *testing.T) {
	magick := reftest.Find(t)
	pattern := reftest.Noise(t, 5, 4, raster.SRGB, raster.Alpha)
	name := reftest.File(t, pattern)
	red, blue := raster.Color{Red: raster.Max, Alpha: raster.Max}, raster.Color{Blue: raster.Max, Alpha: raster.Max}
	const commands = "rectangle 5,5 30,20 polyline 1,1 30,8 4,20"
	list := map[string]struct {
		change func(s *Settings)
		args   []string
		text   string
	}{
		"colors":     {func(s *Settings) { s.Fill, s.Stroke, s.StrokeWidth = red, blue, 3 }, []string{"-fill", "red", "-stroke", "blue", "-strokewidth", "3"}, commands},
		"tile":       {func(s *Settings) { s.FillPattern = pattern }, []string{"-tile", name}, commands},
		"tile color": {func(s *Settings) { s.FillPattern = pattern }, []string{"-tile", name}, "color 3,3 point color 9,9 floodfill alpha 20,1 replace point 5,7"},
		"tile reset": {func(s *Settings) { s.FillPattern = pattern }, []string{"-tile", name}, "color 9,9 reset"},
		"jagged":     {func(s *Settings) { s.Jagged = true }, []string{"+antialias"}, commands},
		"matrix":     {func(s *Settings) { s.Affine = Affine{0.8, 0.3, -0.2, 0.9, 3, 1} }, []string{"-affine", "0.8,0.3,-0.2,0.9,3,1"}, commands},
		"fuzz":       {func(s *Settings) { s.Fill, s.Fuzz = red, 0.4*raster.Max }, []string{"-fill", "red", "-fuzz", "40%"}, "color 5,5 floodfill color 9,9 replace alpha 20,20 floodfill"},
		"border":     {func(s *Settings) { s.BorderColor, s.Fuzz = blue, 0.3*raster.Max }, []string{"-bordercolor", "blue", "-fuzz", "30%"}, "color 5,5 filltoborder"},
	}
	for kind, m := range reftest.Kinds(t, 37, 26) {
		for name, test := range list {
			t.Run(kind+"/"+name, func(t *testing.T) {
				s := NewSettings()
				test.change(&s)
				compare(t, magick, m, test.text, s, 0, test.args...)
			})
		}
	}
}

// TestImages compares the command "image" with the C program.
func TestImages(t *testing.T) {
	magick := reftest.Find(t)
	list := []string{
		"image over 3,4 0,0 %q", "image srcOver 3,4 20,15 %q", "image multiply 5,2 0,0 %q", "image copy -3,-4 9,9 %q",
		"gravity center image over 0,0 0,0 %q", "gravity southeast image plus 2,3 10,6 %q", "rotate 30 image over 9,4 0,0 %q",
		"scale 2,1.5 image over 1,2 0,0 %q", "affine 0.8,0.3,-0.2,0.9,3,1 image over 7,7 20,10 %q",
		"push graphic-context rotate 180 image over 20,20 0,0 %q pop graphic-context rectangle 1,1 3,3",
	}
	for source, tile := range reftest.Kinds(t, 11, 9) {
		name := reftest.File(t, tile)
		for kind, m := range reftest.Kinds(t, 37, 26) {
			for _, text := range list {
				t.Run(source+"/"+kind+"/"+text, func(t *testing.T) {
					s := NewSettings()
					s.Read = func(string) (*raster.Image, error) { return tile, nil }
					compare(t, magick, m, fmt.Sprintf(text, name), s, 1e-7)
				})
			}
		}
	}
}

// TestFloodfill compares the function with the C program.
func TestFloodfill(t *testing.T) {
	magick := reftest.Find(t)
	pattern := reftest.Noise(t, 5, 4, raster.SRGB, raster.Alpha)
	name := reftest.File(t, pattern)
	target, err := colors.Parse("gray50")
	if err != nil {
		t.Fatal(err)
	}
	for kind, m := range reftest.Kinds(t, 37, 26) {
		for _, fuzz := range []float64{0, 30, 45, 60} {
			for _, border := range []bool{false, true} {
				for _, tile := range []*raster.Image{nil, pattern} {
					t.Run(fmt.Sprint(kind, " ", fuzz, " ", border, " ", tile != nil), func(t *testing.T) {
						option, args := "-floodfill", []string{"-fuzz", fmt.Sprint(fuzz, "%"), "-fill", "#ff800080"}
						if border {
							option = "+floodfill"
						}
						if tile != nil {
							args = append(args, "-tile", name)
						}
						got, err := Floodfill(m, 7, 9, target.Color, FloodOptions{
							Color: raster.Color{Red: 0xffff, Green: 0x8080, Alpha: 0x8080}, Pattern: tile, Border: border, Fuzz: fuzz / 100 * raster.Max,
						})
						if err != nil {
							t.Fatal(err)
						}
						reftest.Same(t, []*raster.Image{got}, magick.Apply(t, m, append(args, option, "+7+9", "gray50")...), 0)
					})
				}
			}
		}
	}
}

// TestErrors makes sure that commands that are not correct give an error and the result of the commands before them.
func TestErrors(t *testing.T) {
	m := reftest.Noise(t, 12, 12, raster.SRGB, raster.Alpha)
	good, err := Commands(m, "fill red rectangle 3,3 9,9", NewSettings())
	if err != nil {
		t.Fatal(err)
	}
	deep := strings.Repeat("push graphic-context ", 500)
	bomb := "point 1,1"
	for i := range 5 { // Each group uses the group in it many times.
		bomb = fmt.Sprintf(`push graphic-context "%d" %s pop graphic-context `, i, bomb) + strings.Repeat(fmt.Sprintf(`use "%d" `, i), 30)
	}
	list := map[string]error{
		"bogus": ErrSyntax, "polygon 1,1 2,2": ErrSyntax, "pop graphic-context": ErrSyntax, "line 1,1": ErrSyntax, "text-align foo": ErrSyntax,
		"stroke-dasharray 0,3": ErrSyntax, "roundRectangle 10,10 5,5 2,2": ErrSyntax, "stroke-width -1": ErrSyntax, "path 'M 1'": ErrSyntax,
		"path 'X 1,1'": ErrSyntax, "fill nothing": colors.ErrUnknown, `image over 0,0 0,0 "x.png"`: ErrDenied, `text 1,1 "x"`: ErrText,
		"push pattern a 0,0 5,5": ErrSyntax, deep: ErrNested, bomb: ErrLimit,
	}
	for text, want := range list {
		got, err := Commands(m, "fill red rectangle 3,3 9,9 "+text, NewSettings())
		if !errors.Is(err, want) {
			t.Errorf("%.40s: the error is %v", text, err)
		}
		if got == nil || text != bomb && !same(got, good) {
			t.Errorf("%.40s: the image is not correct", text)
		}
	}
	if got, err := Commands(m, "", NewSettings()); got != m || err != nil {
		t.Error("an empty text changes the image")
	}
}

// same tells if two images have the same samples.
func same(a, b *raster.Image) bool {
	return bytes.Equal(fmt.Append(nil, a.Pix), fmt.Append(nil, b.Pix))
}

// FuzzCommands makes sure that no text stops the program.
func FuzzCommands(f *testing.F) {
	for _, line := range lines(f) {
		f.Add(line)
	}
	m := reftest.Noise(f, 9, 7, raster.SRGB)
	f.Fuzz(func(t *testing.T, text string) {
		if got, _ := Commands(m, text, NewSettings()); got == nil || got.Width() != 9 || got.Height() != 7 {
			t.Fatal("the image is not correct")
		}
	})
}

// scenes has the commands for the benchmark.
func scenes() map[string]string {
	r := rand.New(rand.NewPCG(5, 6))
	n := func() float64 { return r.Float64() * 1000 }
	var small, curve strings.Builder
	for range 1000 {
		x, y := n(), n()
		fmt.Fprintf(&small, "fill #%06x circle %.1f,%.1f %.1f,%.1f ", r.Uint32()>>8, x, y, x+9, y)
	}
	for range 100 {
		fmt.Fprintf(&curve, " %.1f,%.1f", n(), n())
	}
	return map[string]string{
		"rectangle": "fill #ff000080 rectangle 10,10 990,990",
		"circle":    "fill red stroke blue stroke-width 20 circle 500,500 500,20",
		"polygon":   "fill red stroke blue stroke-width 3 polygon" + curve.String(),
		"dashes":    "fill none stroke blue stroke-width 3 stroke-dasharray 5,5 polyline" + curve.String(),
		"small":     small.String(),
	}
}

// BenchmarkCommands measures the time for an image with 1000 columns and 1000 rows.
func BenchmarkCommands(b *testing.B) {
	m := reftest.Noise(b, 1000, 1000, raster.SRGB, raster.Alpha)
	for name, text := range scenes() {
		b.Run(name, func(b *testing.B) {
			for b.Loop() {
				if _, err := Commands(m, text, NewSettings()); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// BenchmarkFloodfill measures the time for an area with one million pixels.
func BenchmarkFloodfill(b *testing.B) {
	m := reftest.Noise(b, 1000, 1000, raster.SRGB, raster.Alpha)
	for b.Loop() {
		if _, err := Floodfill(m, 5, 5, raster.Color{Alpha: raster.Max}, FloodOptions{Fuzz: 2 * raster.Max}); err != nil {
			b.Fatal(err)
		}
	}
}

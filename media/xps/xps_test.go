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

package xps_test

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"fmt"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/media/internal/xps"
	_ "github.com/avsuite-go/picturemagic/media/xps"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/go-opentype/fonts/arimo"
)

// inParts is a page whose text is in the other parts of the file.
const inParts = "-"

// file makes a document. Its pages have 100 x 100 units.
//
// Parameters:
//   - parts: the other parts, in pairs of a name and the contents.
//   - pages: the elements on each page.
func file(t testing.TB, parts []string, pages ...string) []byte {
	t.Helper()
	const name = ` xmlns="http://schemas.microsoft.com/xps/2005/06" xmlns:x="http://schemas.microsoft.com/xps/2005/06/resourcedictionary-key"`
	list := ""
	for i, p := range pages {
		list += fmt.Sprintf(`<PageContent Source="Pages/%d.fpage"/>`, i+1)
		if p == inParts {
			continue
		}
		parts = append(parts, fmt.Sprintf("Documents/1/Pages/%d.fpage", i+1), `<FixedPage Width="100" Height="100"`+name+`>`+p+`</FixedPage>`)
	}
	parts = append(parts,
		"_rels/.rels", `<Relationships><Relationship Type="http://schemas.microsoft.com/xps/2005/06/fixedrepresentation" Target="/S.fdseq"/></Relationships>`,
		"S.fdseq", `<FixedDocumentSequence`+name+`><DocumentReference Source="Documents/1/D.fdoc"/></FixedDocumentSequence>`,
		"Documents/1/D.fdoc", `<FixedDocument`+name+`>`+list+`</FixedDocument>`)
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for i := 0; i < len(parts); i += 2 {
		w, err := z.Create(parts[i])
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(parts[i+1]))
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// read reads a document with 96 pixels in an inch. Then a pixel has the size of a unit.
//
// Parameters:
//   - scenes: the images that the user selected.
func read(data []byte, scenes string) ([]*raster.Image, error) {
	o := &format.DecodeOptions{Scenes: scenes}
	o.Defines.Set("density", "96")
	return format.Decode(data, "XPS", o)
}

// These are the colors for the tests.
var (
	none  = [4]int{255, 255, 255, 0}
	black = [4]int{0, 0, 0, 255}
	red   = [4]int{255, 0, 0, 255}
	green = [4]int{0, 255, 0, 255}
	blue  = [4]int{0, 0, 255, 255}
)

// near returns true if two colors differ only a little.
func near(a, b [4]int) bool {
	for i := range a {
		if d := a[i] - b[i]; d < -4 || d > 4 {
			return a[3] == 0 && b[3] == 0
		}
	}
	return true
}

// want is the expected color of a pixel.
type want struct {
	x, y  int
	color [4]int
}

// stops makes the colors of a gradient.
func stops(brush, first, last string) string {
	return fmt.Sprintf(`<%s.GradientStops><GradientStop Color="%s" Offset="0"/><GradientStop Color="%s" Offset="1"/></%s.GradientStops>`, brush, first, last, brush)
}

// TestDraw draws small pages and examines some pixels.
func TestDraw(t *testing.T) {
	picture, err := raster.New(2, 1, raster.SRGB)
	if err != nil {
		t.Fatal(err)
	}
	copy(picture.Pix, []float32{raster.Max, 0, 0, 0, 0, raster.Max})
	var png bytes.Buffer
	if err := format.Encode(&png, []*raster.Image{picture}, "PNG", nil); err != nil {
		t.Fatal(err)
	}
	// The name of a hidden font has the number that changes its first 32 bytes.
	const hidden = "00010203-0405-0607-0809-0a0b0c0d0e0f"
	secret := bytes.Clone(arimo.TTF)
	for i := range 32 {
		secret[i] ^= byte(15 - i%16)
	}
	parts := []string{"i.png", png.String(), "Resources/" + hidden + ".odttf", string(secret), "font.ttf", string(arimo.TTF),
		"r.dict", `<ResourceDictionary><SolidColorBrush x:Key="b" Color="#0000FF"/></ResourceDictionary>`}
	const (
		linear = "LinearGradientBrush"
		radial = "RadialGradientBrush"
		square = `M 0,0 H 100 V 100 H 0 Z`
		half   = `<Path Data="M 0,0 H 50 V 100 H 0 Z" Fill="#FF0000"/>`
	)
	image := func(values string) string {
		return `<Path Data="` + square + `"><Path.Fill><ImageBrush ImageSource="/i.png" Viewbox="0,0,2,1" ` + values + `/></Path.Fill></Path>`
	}
	for _, c := range []struct {
		name, page string
		want       []want
	}{
		{"fill", `<Path Data="M 10,10 L 50,10 50,50 10,50 Z" Fill="#FF0000"/>`, []want{{30, 30, red}, {60, 30, none}, {30, 60, none}}},
		{"relative path", `<Path Data="m 10,10 h 40 v 40 h -40 z m 50,50 l 20,0 0,20 -20,0 z" Fill="#FF0000"/>`, []want{{30, 30, red}, {70, 70, red}, {55, 55, none}}},
		{"rules", `<Path Data="M 0,0 H 90 V 90 H 0 Z M 30,30 H 60 V 60 H 30 Z" Fill="#000000"/><Path Data="F 1 M 0,0 H 9 V 90 H 0 Z M 2,2 H 7 V 60 H 2 Z" Fill="#FF0000"/>`,
			[]want{{45, 45, none}, {20, 20, black}, {5, 30, red}}},
		{"arc", `<Path Data="M 10,50 A 40,40 0 0 1 90,50" Fill="#00FF00"/>`, []want{{50, 20, green}, {50, 60, none}, {15, 15, none}}},
		{"large arc", `<Path Data="M 50,50 L 50,20 A 30,30 0 1 0 80,50 Z" Fill="#00FF00"/>`, []want{{60, 40, none}, {40, 60, green}, {60, 60, green}}},
		{"curves", `<Path Data="M 0,50 Q 50,0 100,50 C 100,90 0,90 0,50 Z M 40,40 s 5,5 9,0 z" Fill="#00FF00"/>`, []want{{50, 60, green}, {50, 20, none}, {50, 85, none}}},
		{"stroke", `<Path Data="M 10,50 H 90" Stroke="#00FF00" StrokeThickness="20"/>`, []want{{50, 50, green}, {50, 65, none}, {5, 50, none}}},
		{"dash", `<Path Data="M 0,50 H 100" Stroke="#00FF00" StrokeThickness="10" StrokeDashArray="2 2"/>`, []want{{10, 50, green}, {30, 50, none}, {50, 50, green}}},
		{"caps", `<Path Data="M 20,50 H 80" Stroke="#00FF00" StrokeThickness="20" StrokeStartLineCap="Square"/>`, []want{{12, 42, green}, {88, 58, green}}},
		{"figure", `<Path Stroke="#FF0000" StrokeThickness="10" Fill="#0000FF"><Path.Data><PathGeometry FillRule="NonZero"><PathFigure StartPoint="20,20" IsClosed="true">` +
			`<PolyLineSegment Points="80,20 80,80" IsStroked="false"/><PolyLineSegment Points="20,80"/></PathFigure></PathGeometry></Path.Data></Path>`,
			[]want{{50, 18, none}, {50, 50, blue}, {50, 80, red}, {20, 50, red}}},
		{"matrix", `<Canvas RenderTransform="0,1,-1,0,100,0"><Path Data="M 10,10 H 90 V 20 H 10 Z" Fill="#FF0000"/></Canvas>`, []want{{85, 50, red}, {50, 15, none}}},
		{"clip", `<Path Data="` + square + `" Clip="M 0,0 H 50 V 100 H 0 Z" Fill="#FF0000"/>`, []want{{25, 50, red}, {75, 50, none}}},
		{"alpha", `<Path Data="` + square + `" Fill="#80FF0000"/>`, []want{{50, 50, [4]int{255, 0, 0, 128}}}},
		{"canvas opacity", `<Canvas Opacity="0.5">` + half + `<Path Data="` + square + `" Fill="#0000FF"/></Canvas>`, []want{{25, 50, [4]int{0, 0, 255, 128}}}},
		{"linear color", `<Path Data="` + square + `" Fill="sc#1,0,0.2140,1"/>`, []want{{50, 50, [4]int{0, 128, 255, 255}}}},
		{"ink", `<Path Data="` + square + `" Fill="ContextColor /p.icc 1,0,1,1,0"/>`, []want{{50, 50, red}}},
		{"resource", `<FixedPage.Resources><ResourceDictionary Source="/r.dict"/></FixedPage.Resources><Path Data="` + square + `" Fill="{StaticResource b}"/>`, []want{{50, 50, blue}}},
		{"alternative", `<mc:AlternateContent xmlns:mc="m"><mc:Choice Requires="new"/><mc:Fallback>` + half + `</mc:Fallback></mc:AlternateContent>`, []want{{25, 50, red}}},
		{"linear gradient", `<Path Data="` + square + `"><Path.Fill><` + linear + ` StartPoint="0,0" EndPoint="100,0">` + stops(linear, "#000000", "#FF0000") + `</` + linear + `></Path.Fill></Path>`,
			[]want{{50, 50, [4]int{128, 0, 0, 255}}, {99, 10, [4]int{254, 0, 0, 255}}}},
		{"reflected gradient", `<Path Data="` + square + `"><Path.Fill><` + linear + ` StartPoint="0,0" EndPoint="25,0" SpreadMethod="Reflect">` + stops(linear, "#000000", "#FF0000") + `</` + linear + `></Path.Fill></Path>`,
			[]want{{37, 50, [4]int{128, 0, 0, 255}}, {50, 50, [4]int{5, 0, 0, 255}}, {75, 50, [4]int{250, 0, 0, 255}}}},
		{"transparent gradient", `<Path Data="` + square + `"><Path.Fill><` + linear + ` StartPoint="0,0" EndPoint="0,100">` + stops(linear, "#FFFF0000", "#00FF0000") + `</` + linear + `></Path.Fill></Path>`,
			[]want{{50, 50, [4]int{255, 0, 0, 127}}}},
		{"radial gradient", `<Path Data="` + square + `"><Path.Fill><` + radial + ` Center="50,50" GradientOrigin="50,50" RadiusX="40" RadiusY="20">` + stops(radial, "#0000FF", "#FF0000") + `</` + radial + `></Path.Fill></Path>`,
			[]want{{50, 50, [4]int{5, 0, 250, 255}}, {50, 80, red}, {70, 50, [4]int{130, 0, 125, 255}}}},
		{"image", image(`Viewport="0,0,100,100"`), []want{{25, 50, red}, {75, 50, blue}}},
		{"flipped image", image(`Viewport="0,0,40,20" TileMode="FlipX"`), []want{{10, 5, red}, {30, 25, blue}, {50, 5, blue}, {70, 5, red}}},
		{"visual", `<Path Data="` + square + `"><Path.Fill><VisualBrush Viewbox="0,0,100,100" Viewport="0,0,50,50" TileMode="Tile"><VisualBrush.Visual><Canvas>` + half +
			`</Canvas></VisualBrush.Visual></VisualBrush></Path.Fill></Path>`, []want{{12, 50, red}, {37, 50, none}, {62, 50, red}, {87, 50, none}}},
		{"opacity mask", `<Path Data="` + square + `" Fill="#0000FF"><Path.OpacityMask><SolidColorBrush Color="#80FFFFFF"/></Path.OpacityMask></Path>`, []want{{50, 50, [4]int{0, 0, 255, 128}}}},
		{"text", `<Glyphs FontUri="/font.ttf" FontRenderingEmSize="200" OriginX="0" OriginY="100" UnicodeString="I" Fill="#FF0000"/>`, []want{{28, 50, red}, {80, 50, none}}},
		{"hidden font", `<Glyphs FontUri="/Resources/` + hidden + `.odttf" FontRenderingEmSize="100" OriginX="0" OriginY="85" UnicodeString="II" Indices=",50" Fill="#FF0000"/>`,
			[]want{{14, 50, red}, {64, 50, red}, {40, 50, none}}},
		{"text from right to left", `<Glyphs FontUri="/font.ttf" FontRenderingEmSize="100" OriginX="100" OriginY="85" UnicodeString="II" BidiLevel="1" Fill="#FF0000"/>`, []want{{86, 50, red}, {58, 50, red}}},
		{"sideways text", `<Glyphs FontUri="/font.ttf" FontRenderingEmSize="100" OriginX="0" OriginY="50" UnicodeString="I" IsSideways="true" Fill="#FF0000"/>`, []want{{50, 50, red}, {50, 20, none}}},
		{"group of letters", `<Glyphs FontUri="/font.ttf" FontRenderingEmSize="100" OriginX="0" OriginY="85" UnicodeString="fiI" Indices="(2:1)1,40" Fill="#FF0000"/>`, []want{{54, 50, red}}},
	} {
		images, err := read(file(t, parts, c.page), "")
		if err != nil || len(images) != 1 {
			t.Errorf("%s: %d images and the error %v", c.name, len(images), err)
			continue
		}
		for _, w := range c.want {
			q := images[0].ColorAt(w.x, w.y)
			if got := [4]int{int(raster.To8(q.Red)), int(raster.To8(q.Green)), int(raster.To8(q.Blue)), int(raster.To8(q.Alpha))}; !near(got, w.color) {
				t.Errorf("%s: the pixel %d,%d has the color %v, not %v", c.name, w.x, w.y, got, w.color)
			}
		}
	}
}

// TestPages examines the selection of pages, the parts in pieces and the text in UTF-16.
func TestPages(t *testing.T) {
	const page = `<Path Data="M 0,0 H 100 V 100 H 0 Z" Fill="#FF0000"/>`
	images, err := read(file(t, nil, page, page, page), "1")
	if err != nil || len(images) != 3 || images[0].Width() != 1 || images[1].Width() != 100 || images[1].Height() != 100 {
		t.Fatalf("there are %d images and the error is %v", len(images), err)
	}
	wide := []byte{0xff, 0xfe}
	for _, u := range utf16.Encode([]rune(`<?xml version="1.0" encoding="utf-16"?><FixedPage Width="10" Height="20">` + page + `</FixedPage>`)) {
		wide = binary.LittleEndian.AppendUint16(wide, u)
	}
	data := file(t, []string{"Documents/1/Pages/1.fpage/[0].piece", string(wide[:51]), "Documents/1/Pages/1.fpage/[1].last.piece", string(wide[51:])}, inParts)
	if images, err = read(data, ""); err != nil || images[0].Width() != 10 || images[0].Height() != 20 {
		t.Errorf("the page in pieces gives the error %v", err)
	}
}

// TestErrors makes sure that damaged files give errors.
func TestErrors(t *testing.T) {
	good := file(t, nil, "")
	for name, data := range map[string][]byte{
		"not a ZIP file": []byte("PK\x03\x04 nothing"),
		"cut":            good[:len(good)/2],
		"XML":            file(t, nil, "<Canvas>"),
		"no pages":       file(t, nil),
		"nested":         file(t, nil, strings.Repeat("<Canvas>", 300)+strings.Repeat("</Canvas>", 300)),
	} {
		if _, err := read(data, ""); err == nil {
			t.Errorf("%s: there is no error", name)
		}
	}
	// A brush that contains itself must end.
	loop := `<FixedPage.Resources><ResourceDictionary><VisualBrush x:Key="b" Viewbox="0,0,1,1" Viewport="0,0,1,1"><VisualBrush.Visual>` +
		`<Path Data="M 0,0 H 9 V 9 Z" Fill="{StaticResource b}"/></VisualBrush.Visual></VisualBrush></ResourceDictionary></FixedPage.Resources>` +
		`<Path Data="M 0,0 H 9 V 9 Z" Fill="{StaticResource b}"/>`
	if _, err := read(file(t, nil, loop), ""); err != nil {
		t.Error(err)
	}
}

// BenchmarkDecode reads a page with 2000 lines and 50 texts.
func BenchmarkDecode(b *testing.B) {
	var page strings.Builder
	for i := range 2000 {
		fmt.Fprintf(&page, `<Path Data="M %d,0 L 50,100" Stroke="#FF0000" StrokeThickness="0.1"/>`, i%100)
	}
	for i := range 50 {
		fmt.Fprintf(&page, `<Glyphs FontUri="/font.ttf" FontRenderingEmSize="5" OriginX="0" OriginY="%d" UnicodeString="The quick brown fox jumps" Fill="#000000"/>`, 2*i)
	}
	data := file(b, []string{"font.ttf", string(arimo.TTF)}, page.String())
	for b.Loop() {
		if _, err := read(data, ""); err != nil {
			b.Fatal(err)
		}
	}
}

// FuzzPage makes sure that no page stops the program.
func FuzzPage(f *testing.F) {
	f.Add(`<Path Data="M 0,0 A 9,9 30 1 0 5,5 Z" Fill="#123456" Stroke="#FF00FF00" StrokeDashArray="1 2"/>`)
	f.Add(`<Path Data="M 0,0 H 9 V 9 Z"><Path.Fill><RadialGradientBrush Center="5,5" GradientOrigin="4,5" RadiusX="2" RadiusY="3" SpreadMethod="Repeat">` +
		stops("RadialGradientBrush", "#000000", "#FFFFFFFF") + `</RadialGradientBrush></Path.Fill></Path>`)
	f.Add(`<Canvas RenderTransform="1,0,0,1,5,5" Clip="M 0,0 L 5,5 9,0 Z" Opacity="0.3"><Path Data="F1 M 0,0 Q 1,2 3,4 S 1,1 1,1"/></Canvas>`)
	f.Add(`<Path Data="M 0,0 H 9 V 9 Z"><Path.Fill><VisualBrush Viewbox="0,0,1,1" Viewport="0,0,1,1" TileMode="FlipXY"/></Path.Fill></Path>`)
	f.Fuzz(func(t *testing.T, page string) {
		xps.Document(file(t, nil, page), xps.Options{Pixel: 1, Selected: func(int) bool { return true }, Pictures: &format.DecodeOptions{}})
	})
}

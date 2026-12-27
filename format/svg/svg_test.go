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

package svg

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/avsuite-go/picturemagic/draw"
	"github.com/avsuite-go/picturemagic/fonts"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/mvg"
	_ "github.com/avsuite-go/picturemagic/format/png"
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/internal/testfonts"
	"github.com/avsuite-go/picturemagic/raster"
)

// samples returns the files for the tests. The key is the name without its extension.
func samples(t testing.TB) map[string][]byte {
	t.Helper()
	names, _ := filepath.Glob("testdata/*.svg")
	files := map[string][]byte{}
	for _, name := range names {
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		files[strings.TrimSuffix(name, ".svg")] = data
	}
	if len(files) == 0 {
		t.Fatal("there are no files")
	}
	return files
}

// convert returns the drawing for a file.
//
// Parameters:
//   - data: the file.
//   - o: the options.
func convert(data []byte, o *format.DecodeOptions) (string, error) {
	c := newConverter(o, mvg.Reader(o))
	err := parse(data, c)
	return c.String(), err
}

// read decodes a file with the usual options.
//
// Parameters:
//   - text: the file.
//   - name: the format.
func read(text, name string) (*raster.Image, error) {
	images, err := format.Find(name).Read([]byte(text), nil)
	if err != nil {
		return nil, err
	}
	return images[0], nil
}

// TestConvert compares the drawings with the results of the C program. The files with the extension .mvg have these results, because the
// usual C program for the tests cannot read XML.
func TestConvert(t *testing.T) {
	for name, data := range samples(t) {
		want, err := os.ReadFile(name + ".mvg")
		if err != nil {
			t.Fatal(err)
		}
		if got, err := convert(data, &format.DecodeOptions{}); err != nil || got != string(want) {
			t.Errorf("%s: %v\n%s\nThe C program has\n%s", name, err, got, want)
		}
	}
}

// TestPixels compares the images with the C program, which reads the drawings.
func TestPixels(t *testing.T) {
	directory, catalog := testfonts.Directory(t), &fonts.Catalog{}
	if err := catalog.LoadFile(filepath.Join(directory, fonts.File)); err != nil {
		t.Fatal(err)
	}
	magick := reftest.Find(t).With("MAGICK_CONFIGURE_PATH=" + directory)
	for name, data := range samples(t) {
		drawing, err := os.ReadFile(name + ".mvg")
		if err != nil {
			t.Fatal(err)
		}
		t.Run(name, func(t *testing.T) {
			images, err := format.Find("SVG").Read(data, &format.DecodeOptions{Typesetter: &fonts.Typesetter{Catalog: catalog}})
			if err != nil {
				t.Fatal(err)
			}
			reftest.Same(t, images, magick.Read(t, drawing, "MVG"), 1e-6)
		})
	}
}

// TestProperties examines the title, the remarks and the drawing of an image.
func TestProperties(t *testing.T) {
	m, err := read(`<svg width="9" height="8"><title>A &lt; B</title><!-- one --><rect width="4" height="4"/></svg>`, "SVG")
	if err != nil {
		t.Fatal(err)
	}
	title, _ := m.Properties.Get("svg:title")
	comment, _ := m.Properties.Get("svg:comment")
	if title != "A < B" || comment != " one " || !strings.Contains(m.Vectors, "rectangle 0,0 4,4") || m.Width() != 9 || m.Height() != 8 {
		t.Errorf("%q, %q, %q, %d x %d", title, comment, m.Vectors, m.Width(), m.Height())
	}
}

// TestRoundTrip makes sure that a drawing that the writer writes gives the same pixels again.
func TestRoundTrip(t *testing.T) {
	for name, data := range samples(t) {
		if name == "testdata/texts" || name == "testdata/latin" {
			continue
		}
		for _, kind := range []string{"SVG", "SVGZ"} {
			first, err := read(string(data), "SVG")
			if err != nil {
				t.Fatal(err)
			}
			var file bytes.Buffer
			if err := format.Encode(&file, []*raster.Image{first}, kind, &format.EncodeOptions{}); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if compressed := bytes.HasPrefix(file.Bytes(), []byte{0x1f, 0x8b}); compressed != (kind == "SVGZ") {
				t.Errorf("%s %s: compressed is %v", name, kind, compressed)
			}
			second, err := read(file.String(), kind)
			if err != nil {
				t.Fatalf("%s: %v\n%s", name, err, file.String())
			}
			if n := differences(first, second); n > 0 {
				t.Errorf("%s: %d samples are different\n%s", name, n, file.String())
			}
		}
	}
}

// differences counts the samples that are different in two images. The numbers in a file have only six digits, thus a small difference
// is permitted.
func differences(a, b *raster.Image) int {
	if len(a.Pix) != len(b.Pix) {
		return max(len(a.Pix), len(b.Pix))
	}
	count := 0
	for i := range a.Pix {
		if d := a.Pix[i] - b.Pix[i]; d > 64 || d < -64 {
			count++
		}
	}
	return count
}

// TestPixelFile makes sure that a file for an image without a drawing contains the pixels.
func TestPixelFile(t *testing.T) {
	m := reftest.Noise(t, 23, 17, raster.SRGB, raster.Alpha)
	var file bytes.Buffer
	if err := format.Encode(&file, []*raster.Image{m}, "SVG", &format.EncodeOptions{}); err != nil {
		t.Fatal(err)
	}
	const start = `xlink:href="`
	_, address, found := strings.Cut(file.String(), start)
	address, _, _ = strings.Cut(address, `"`)
	if !found || !strings.HasPrefix(address, "data:image/png;base64,") {
		t.Fatalf("%.500s", file.String())
	}
	embedded, err := mvg.Reader(&format.DecodeOptions{})(address)
	if err != nil {
		t.Fatal(err)
	}
	if n := differences(m, embedded); n > 0 {
		t.Errorf("%d samples are different", n)
	}
	if got, err := read(file.String(), "SVG"); err != nil || got.Width() != 23 || got.Height() != 17 {
		t.Errorf("the reader gives %v", err)
	}
}

// TestWriteErrors makes sure that the writer refuses commands that SVG does not have.
func TestWriteErrors(t *testing.T) {
	for _, text := range []string{
		"bogus", "color 1,1 floodfill", "ellipse 5,5 3,3 0,90", "push graphic-context", "pop graphic-context", "push gradient a conical 1 2",
		"polyline 1,1", "polygon 1,1 2,2", "arc 1,1 5,5 0,90", "push pattern",
	} {
		if err := writeDrawing(&bytes.Buffer{}, text, 9, 9); !errors.Is(err, ErrCommand) {
			t.Errorf("%s: the error is %v", text, err)
		}
	}
}

// TestErrors makes sure that files that are not correct, and files that use too many resources, give an error.
func TestErrors(t *testing.T) {
	bomb := `<!DOCTYPE svg [<!ENTITY a0 "` + strings.Repeat("x", 1000) + `">`
	for i := range 9 {
		bomb += fmt.Sprintf(`<!ENTITY a%d "%s">`, i+1, strings.Repeat(fmt.Sprintf("&a%d;", i), 10))
	}
	const start = `<svg width="9" height="9">`
	for text, want := range map[string]error{
		"":                           ErrXML,
		"<svg":                       ErrXML,
		start:                        ErrXML,
		start + "</g>":               ErrXML,
		start + "</svg><svg/>":       ErrXML,
		start + "</svg>x":            ErrXML,
		`<svg width="1" width="2"/>`: ErrXML,
		start + "&unknown;</svg>":    ErrXML,
		`<?xml version="1.0" encoding="x"?>` + start + "</svg>":          ErrXML,
		strings.Repeat("<g>", 700):                                       ErrNested,
		bomb + "]>" + start + "&a9;</svg>":                               format.ErrLimit,
		"<svg/>":                                                         mvg.ErrSize,
		`<svg width="1e6" height="1e6"/>`:                                format.ErrLimit,
		start + `<image width="5" height="5" href="/etc/passwd"/></svg>`: draw.ErrDenied,
		start + `<image width="5" height="5" href="https://example.com/a.png"/></svg>`:          draw.ErrDenied,
		start + `<image width="5" height="5" href="data:image/svg+xml;base64,PHN2Zy8+"/></svg>`: mvg.ErrSize,
		start + `<rect width="5" height="5" fill="nothing"/></svg>`:                             nil,
		"\x1f\x8b" + start: nil,
	} {
		_, err := read(text, "SVG")
		if err == nil || want != nil && !errors.Is(err, want) {
			t.Errorf("%.100s: the error is %v", text, err)
		}
	}
}

// TestEntities makes sure that the names for texts also have an effect in attributes. In the C program, they do not.
func TestEntities(t *testing.T) {
	got, err := convert([]byte(`<!DOCTYPE svg [<!ENTITY ink "#123456"><!ENTITY ink "red"><!ENTITY rule "fill:&ink;">]>`+
		`<svg width="9" height="9"><rect width="3" height="4" style="&rule;"/></svg>`), &format.DecodeOptions{})
	if err != nil || !strings.Contains(got, `fill "#123456"`) {
		t.Errorf("%v\n%s", err, got)
	}
}

// TestCharacters makes sure that the setting for the number of characters has an effect.
func TestCharacters(t *testing.T) {
	o := &format.DecodeOptions{}
	o.Defines.Set("svg:max-text-glyphs", "4")
	for text, want := range map[string]error{"abcd": nil, "abcde": ErrLimit} {
		if _, err := convert([]byte(`<svg width="9" height="9"><text>`+text+"</text></svg>"), o); !errors.Is(err, want) {
			t.Errorf("%s: the error is %v", text, err)
		}
	}
}

// FuzzRead makes sure that no file stops the program, and that the writer can write each drawing or gives an error.
func FuzzRead(f *testing.F) {
	for _, data := range samples(f) {
		f.Add(data)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		o := &format.DecodeOptions{Limits: &format.Limits{Width: 200, Height: 200}}
		if images, err := format.Decode(data, "SVG", o); err == nil {
			_ = writeDrawing(&bytes.Buffer{}, images[0].Vectors, 9, 9)
		}
	})
}

// BenchmarkConvert measures the time to change a file with 10,000 shapes to a drawing, and the time to write it again.
func BenchmarkConvert(b *testing.B) {
	var file strings.Builder
	file.WriteString(`<svg width="1000" height="1000"><style>.a{fill:red}</style>`)
	for i := range 10_000 {
		fmt.Fprintf(&file, `<g class="a" transform="translate(%d,%d)"><path d="M0 0 L 5 5 C 1 2 3 4 5 6z" style="stroke:blue"/></g>`, i%1000, i/10)
	}
	file.WriteString("</svg>")
	data := []byte(file.String())
	o := &format.DecodeOptions{}
	b.Run("read", func(b *testing.B) {
		b.SetBytes(int64(len(data)))
		for b.Loop() {
			if _, err := convert(data, o); err != nil {
				b.Fatal(err)
			}
		}
	})
	drawing, err := convert(data, o)
	if err != nil {
		b.Fatal(err)
	}
	b.Run("write", func(b *testing.B) {
		b.SetBytes(int64(len(drawing)))
		for b.Loop() {
			if err := writeDrawing(&bytes.Buffer{}, drawing, 1000, 1000); err != nil {
				b.Fatal(err)
			}
		}
	})
}

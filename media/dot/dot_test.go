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

package dot_test

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/avsuite-go/picturemagic/fonts"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/internal/testfonts"
	_ "github.com/avsuite-go/picturemagic/media/dot" // The format to test.
	"github.com/avsuite-go/picturemagic/raster"
)

// options returns the options for the reader.
func options(t testing.TB, settings ...string) *format.DecodeOptions {
	t.Helper()
	catalog := &fonts.Catalog{}
	catalog.Add(&fonts.Font{Name: "Test", Family: "Times", Weight: 400, Glyphs: testfonts.Path(t, testfonts.TrueType)})
	o := &format.DecodeOptions{Typesetter: &fonts.Typesetter{Catalog: catalog}}
	for i := 0; i < len(settings); i += 2 {
		o.Defines.Set(settings[i], settings[i+1])
	}
	return o
}

// read reads a diagram.
func read(t testing.TB, text string, o *format.DecodeOptions) *raster.Image {
	t.Helper()
	images, err := format.Find("DOT").Read([]byte(text), o)
	if err != nil {
		t.Fatal(err)
	}
	return images[0]
}

// diagram has two boxes with a color, one above the other.
const diagram = `digraph { node [shape=box style=filled label="" width=1 height=0.5 fixedsize=true]; a [fillcolor=red]; b [fillcolor=blue]; a -> b }`

// TestShapes examines the positions of the shapes. The size and the positions are those of the program dot from Graphviz 12.1.2.
func TestShapes(t *testing.T) {
	m := read(t, diagram, options(t))
	if m.Width() != 80 || m.Height() != 116 {
		t.Fatalf("the size is %dx%d", m.Width(), m.Height())
	}
	for _, c := range []struct {
		x, y             int
		red, green, blue float32
	}{{40, 22, 1, 0, 0}, {40, 94, 0, 0, 1}, {10, 58, 1, 1, 1}, {40, 65, 0, 0, 0}} {
		if got := m.ColorAt(c.x, c.y); got.Red != c.red*raster.Max || got.Green != c.green*raster.Max || got.Blue != c.blue*raster.Max {
			t.Errorf("%d,%d: the color is %v", c.x, c.y, got)
		}
	}
}

// TestEngines uses all methods for the layout.
func TestEngines(t *testing.T) {
	sizes := map[string]bool{}
	for _, engine := range []string{"dot", "neato", "fdp", "sfdp", "circo", "twopi", "osage", "patchwork"} {
		m := read(t, "digraph { a -> b -> c -> a; c -> d -> e }", options(t, "dot:layout-engine", engine))
		sizes[fmt.Sprint(m.Width(), "x", m.Height())] = true
	}
	if len(sizes) < 6 {
		t.Errorf("the layouts have only the sizes %v", sizes)
	}
}

// TestSettings makes sure that the settings of the SVG reader have an effect.
func TestSettings(t *testing.T) {
	if m := read(t, diagram, options(t, "density", "192")); m.Width() != 160 {
		t.Errorf("the width is %d", m.Width())
	}
}

// TestLarge reads a diagram that needs the compiled code.
func TestLarge(t *testing.T) {
	if m := read(t, large(300), options(t)); m.Width() < 1000 {
		t.Errorf("the width is %d", m.Width())
	}
}

// large returns a tree with some more lines.
func large(count int) string {
	r := rand.New(rand.NewPCG(1, 2))
	var b strings.Builder
	b.WriteString("digraph {")
	for i := 1; i < count; i++ {
		fmt.Fprintf(&b, "node%d -> node%d;", r.IntN(i), i)
	}
	return b.String() + "}"
}

// TestErrors reads diagrams that are not correct.
func TestErrors(t *testing.T) {
	for _, text := range []string{"", "digraph { a -> ", "no diagram", "\x00"} {
		if _, err := format.Find("GV").Read([]byte(text), options(t)); !errors.Is(err, format.ErrCorrupt) {
			t.Errorf("%q: the error is %v", text, err)
		}
	}
	if _, err := format.Find("GV").Read([]byte(diagram), options(t, "dot:layout-engine", "none")); err == nil {
		t.Error("a layout that is not known gives no error")
	}
}

// Benchmark measures a small and a large diagram.
func Benchmark(b *testing.B) {
	for name, text := range map[string]string{"small": diagram, "large": large(300)} {
		b.Run(name, func(b *testing.B) {
			o := options(b)
			for b.Loop() {
				read(b, text, o)
			}
		})
	}
}

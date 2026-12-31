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

package djvu_test

import (
	"bytes"
	"errors"
	"math"
	"math/rand/v2"
	"os"
	"testing"
	"time"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/media/djvu" // The format to test.
	"github.com/avsuite-go/picturemagic/raster"
)

// data reads a file of the directory testdata.
func data(t testing.TB, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name + ".djvu")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// read reads the pages of a document.
//
// Parameters:
//   - b: the document.
//   - o: the options.
func read(t testing.TB, b []byte, o *format.DecodeOptions) []*raster.Image {
	t.Helper()
	images, err := format.Find("DJVU").Read(b, o)
	if err != nil {
		t.Fatal(err)
	}
	return images
}

// TestPages compares some pixels, the sizes and the resolutions with those of ImageMagick 7.1.2-39 and DjVuLibre 3.5.28.
func TestPages(t *testing.T) {
	for _, c := range []struct {
		name             string
		density          string
		width, height    int
		resolution       float64
		space            raster.Colorspace
		x, y             int
		red, green, blue float32
	}{
		{"photo", "", 300, 200, 100, raster.RGB, 50, 50, 97, 93, 117},
		{"black", "", 400, 300, 200, raster.GRAY, 100, 100, 0, 0, 0},
		{"black", "72", 144, 108, 72, raster.GRAY, 10, 40, 255, 255, 255},
		{"black", "250", 500, 375, 250, raster.GRAY, 125, 125, 0, 0, 0},
		{"photo", "250", 750, 500, 250, raster.RGB, 0, 0, -1, -1, -1},
		{"photo", "40x80", 120, 160, 40, raster.RGB, 0, 0, -1, -1, -1},
		{"jpeg", "", 300, 200, 100, raster.RGB, 0, 0, -1, -1, -1},
		{"rot", "", 200, 300, 100, raster.RGB, 0, 0, -1, -1, -1},
	} {
		o := &format.DecodeOptions{}
		if c.density != "" {
			o.Defines.Set("density", c.density)
		}
		m := read(t, data(t, c.name), o)[0]
		if m.Width() != c.width || m.Height() != c.height || m.Resolution.X != c.resolution || m.Space != c.space || m.Depth != 8 {
			t.Errorf("%s, %q: %dx%d, %v, %v, %d bits", c.name, c.density, m.Width(), m.Height(), m.Resolution, m.Space, m.Depth)
			continue
		}
		const step = raster.Max / 255
		if got := m.ColorAt(c.x, c.y); c.red >= 0 && (got.Red != c.red*step || got.Green != c.green*step || got.Blue != c.blue*step) {
			t.Errorf("%s, %q: the color at %d,%d is %v", c.name, c.density, c.x, c.y, got)
		}
	}
}

// TestPalette reads a page whose black layer has colors, at its size and with a different scale in each direction.
func TestPalette(t *testing.T) {
	for density, width := range map[string]int{"100": 400, "144x72": 576} {
		o := &format.DecodeOptions{}
		o.Defines.Set("density", density)
		m := read(t, data(t, "palette"), o)[0]
		if m.Width() != width {
			t.Fatalf("the width is %d", m.Width())
		}
		for x := m.Width() * 5 / 8; x < m.Width()*3/4; x++ { // This is in the blue rectangle.
			if got := m.ColorAt(x, m.Height()/2); got.Blue < 0.98*raster.Max || got.Red > 0.02*raster.Max {
				t.Fatalf("%s: the color at %d is %v", density, x, got)
			}
		}
	}
}

// TestDocument reads all pages of a document, and then only one page.
func TestDocument(t *testing.T) {
	images := read(t, data(t, "multi"), &format.DecodeOptions{})
	if len(images) != 3 || images[1].Width() != 400 || !images[1].Has(raster.Index) || images[2].Width() != 300 {
		t.Fatalf("%d pages", len(images))
	}
	images = read(t, data(t, "multi"), &format.DecodeOptions{Scenes: "1"})
	if len(images) != 3 || images[0].Width() != 1 || images[1].Width() != 400 {
		t.Errorf("a selection gives %d images", len(images))
	}
}

// TestErrors reads damaged files, a file with a layer that is not supported, and a file that is too large.
func TestErrors(t *testing.T) {
	black := data(t, "black")
	for i, c := range []struct {
		data  []byte
		width int
		want  error
	}{
		{black[:20], 0, format.ErrCorrupt},
		{[]byte("AT&TFORM\x00\x00\x00\x04DJVU"), 0, format.ErrCorrupt},
		{bytes.Replace(black, []byte("Sjbz"), []byte("Smmr"), 1), 0, format.ErrUnsupported},
		{black, 100, format.ErrLimit},
	} {
		o := &format.DecodeOptions{}
		if c.width != 0 {
			limits := format.DefaultLimits
			limits.Width = c.width
			o.Limits = &limits
		}
		if _, err := format.Find("DJVU").Read(c.data, o); !errors.Is(err, c.want) {
			t.Errorf("%d: the error is %v", i, err)
		}
	}
}

// TestJPEG makes sure that a page with a JPEG layer is similar to the page from which it is.
func TestJPEG(t *testing.T) {
	a, b := read(t, data(t, "photo"), &format.DecodeOptions{})[0], read(t, data(t, "jpeg"), &format.DecodeOptions{})[0]
	sum := 0.0
	for i, v := range a.Pix {
		sum += math.Abs(float64(v-b.Pix[i])) / raster.Max
	}
	if mean := sum / float64(len(a.Pix)); mean > 0.03 {
		t.Errorf("the mean difference is %v", mean)
	}
}

// TestWork reads a damaged file that asks for very large symbols. It must not need much time.
func TestWork(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	for range 200 {
		b := data(t, "black")
		for range 3 {
			b[60+r.IntN(len(b)-60)] = byte(r.IntN(256))
		}
		start := time.Now()
		format.Find("DJVU").Read(b, &format.DecodeOptions{})
		if d := time.Since(start); d > 10*time.Second {
			t.Fatalf("the time is %v", d)
		}
	}
}

// Fuzz makes sure that damaged files cause no panic.
func Fuzz(f *testing.F) {
	for _, name := range []string{"photo", "gray", "black", "palette", "multi", "jpeg"} {
		f.Add(data(f, name))
	}
	limits := format.Limits{Width: 1000, Height: 1000, Memory: 1 << 26}
	f.Fuzz(func(_ *testing.T, b []byte) { format.Find("DJVU").Read(b, &format.DecodeOptions{Limits: &limits}) })
}

// Benchmark reads a page with colors.
func Benchmark(b *testing.B) {
	page := data(b, "photo")
	for b.Loop() {
		read(b, page, &format.DecodeOptions{})
	}
}

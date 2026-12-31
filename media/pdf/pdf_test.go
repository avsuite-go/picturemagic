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

package pdf_test

import (
	"bytes"
	"fmt"
	"image"
	"math"
	"testing"

	"github.com/avsuite-go/imagelibs/openjpeg"
	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/jp2"  // For the compression JPEG 2000.
	_ "github.com/avsuite-go/picturemagic/format/jpeg" // For the compression JPEG.
	"github.com/avsuite-go/picturemagic/internal/reftest"
	_ "github.com/avsuite-go/picturemagic/media/pdf"
	"github.com/avsuite-go/picturemagic/raster"
)

// file makes a document. It has no table of positions, and the reader must find the objects.
//
// Parameters:
//   - pages: for each page, the entries of its dictionary and the commands that draw it.
func file(pages ...[2]string) []byte {
	var b bytes.Buffer
	b.WriteString("%PDF-1.5\n1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n2 0 obj\n<< /Type /Pages /Kids [")
	for i := range pages {
		fmt.Fprintf(&b, " %d 0 R", 3+2*i)
	}
	fmt.Fprintf(&b, " ] /Count %d >>\nendobj\n", len(pages))
	for i, p := range pages {
		fmt.Fprintf(&b, "%d 0 obj\n<< /Type /Page /Parent 2 0 R /Contents %d 0 R %s >>\nendobj\n", 3+2*i, 4+2*i, p[0])
		fmt.Fprintf(&b, "%d 0 obj\n<< /Length %d >>\nstream\n%s\nendstream\nendobj\n", 4+2*i, len(p[1]), p[1])
	}
	b.WriteString("trailer\n<< /Root 1 0 R >>\n%%EOF\n")
	return b.Bytes()
}

// read reads a document.
//
// Parameters:
//   - scenes: the images that the user selected.
//   - settings: pairs of a name and a value.
func read(t testing.TB, data []byte, scenes string, settings ...string) []*raster.Image {
	t.Helper()
	o := &format.DecodeOptions{Scenes: scenes}
	for i := 0; i < len(settings); i += 2 {
		o.Defines.Set(settings[i], settings[i+1])
	}
	images, err := format.Decode(data, "", o)
	if err != nil {
		t.Fatal(err)
	}
	return images
}

// red is a page with a red square between the positions 10 and 30. Its two boxes are different.
var red = [2]string{"/MediaBox [0 0 60 40] /CropBox [5 5 35 35]", "1 0 0 rg 10 10 20 20 re f"}

// TestGeometry examines the size and the position of the square for different settings.
func TestGeometry(t *testing.T) {
	turned := [2]string{red[0] + " /Rotate 90", red[1]}
	for name, c := range map[string]struct {
		page          [2]string
		settings      []string
		width, height int
		x, y          int // The first pixel of the square.
	}{
		"usual":           {red, nil, 60, 40, 10, 10},
		"crop box":        {red, []string{"pdf:use-cropbox", "true"}, 30, 30, 5, 5},
		"missing box":     {red, []string{"pdf:use-trimbox", "true"}, 60, 40, 10, 10},
		"density":         {red, []string{"density", "144"}, 120, 80, 20, 20},
		"two densities":   {red, []string{"density", "72x144"}, 60, 80, 10, 20},
		"rotation":        {turned, nil, 40, 60, 10, 10},
		"part of a pixel": {[2]string{"/MediaBox [0 0 60.4 40.4]", red[1]}, nil, 60, 40, 10, 10},
	} {
		t.Run(name, func(t *testing.T) {
			m := read(t, file(c.page), "", c.settings...)[0]
			if m.Width() != c.width || m.Height() != c.height {
				t.Fatalf("the size is %d×%d", m.Width(), m.Height())
			}
			inside, outside := m.ColorAt(c.x+1, c.y+1), m.ColorAt(c.x-2, c.y-2)
			if inside.Red != raster.Max || inside.Green != 0 || inside.Alpha != raster.Max || outside.Alpha != 0 {
				t.Errorf("the colors are %v and %v", inside, outside)
			}
		})
	}
}

// withPictures makes a page with 20 x 20 points that shows the first picture in its left half.
//
// Parameters:
//   - pictures: for each picture, the entries of its dictionary and its data. The first one has the object number 8, the next one 9.
func withPictures(pictures ...[2]string) []byte {
	var b bytes.Buffer
	for i, p := range pictures {
		fmt.Fprintf(&b, "%d 0 obj\n<< /Subtype /Image /BitsPerComponent 8 %s /Length %d >>\nstream\n%s\nendstream\nendobj\n", 8+i, p[0], len(p[1]), p[1])
	}
	page := file([2]string{"/MediaBox [0 0 20 20] /Resources << /XObject << /A 8 0 R >> >>", "q 10 0 0 20 0 0 cm /A Do Q"})
	return bytes.Replace(page, []byte("trailer"), append(b.Bytes(), "trailer"...), 1)
}

// TestPictures examines pictures with masks and with special color spaces.
func TestPictures(t *testing.T) {
	numbers := []int32{0, 1, 1, 0} // The numbers of the colors.
	jp2, err := openjpeg.Encode(&openjpeg.Image{Bounds: image.Rect(0, 0, 2, 2), ColorSpace: openjpeg.ColorGray,
		Components: []openjpeg.Component{{Width: 2, Height: 2, Precision: 8, Samples: numbers, Stride: 2}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	const large = "/Width 2 /Height 2 /ColorSpace /DeviceGray"
	type color = [4]uint8
	for name, c := range map[string]struct {
		pictures [][2]string
		want     [4]color // The colors of the left upper, right upper, left lower and right lower part.
	}{
		"soft mask": {[][2]string{{"/Width 1 /Height 1 /ColorSpace /DeviceRGB /SMask 9 0 R", "\xff\x00\x00"},
			{"/Width 1 /Height 1 /ColorSpace /DeviceGray", "\x80"}}, [4]color{{255, 0, 0, 128}, {255, 0, 0, 128}, {255, 0, 0, 128}, {255, 0, 0, 128}}},
		"larger mask": {[][2]string{{"/Width 1 /Height 1 /ColorSpace /DeviceRGB /SMask 9 0 R", "\x00\x00\xff"}, {large, "\xff\x00\x00\xff"}},
			[4]color{{0, 0, 255, 255}, {}, {}, {0, 0, 255, 255}}},
		"larger mask with bits": {[][2]string{{"/Width 2 /Height 1 /BitsPerComponent 1 /ColorSpace /DeviceGray /SMask 9 0 R", "\x40"},
			{large, "\xff\xff\xff\x00"}}, [4]color{{0, 0, 0, 255}, {255, 255, 255, 255}, {0, 0, 0, 255}, {}}},
		"JPEG 2000 with a palette": {[][2]string{{"/Width 2 /Height 2 /ColorSpace [/Indexed /DeviceRGB 1 <ff000000ff00>] /Filter /JPXDecode", string(jp2)}},
			[4]color{{255, 0, 0, 255}, {0, 255, 0, 255}, {0, 255, 0, 255}, {255, 0, 0, 255}}},
	} {
		m := read(t, withPictures(c.pictures...), "")[0]
		for i, want := range c.want {
			q := m.ColorAt(2+5*(i%2), 5+10*(i/2))
			got := color{raster.To8(q.Red), raster.To8(q.Green), raster.To8(q.Blue), raster.To8(q.Alpha)}
			if got != want && (got[3] != 0 || want[3] != 0) {
				t.Errorf("%s: the part %d has the color %d, not %d", name, i, got, want)
			}
		}
		if alpha := m.ColorAt(15, 5).Alpha; alpha != 0 {
			t.Errorf("%s: the empty part has the alpha value %g", name, alpha)
		}
	}
}

// TestScenes makes sure that the reader draws only the selected pages.
func TestScenes(t *testing.T) {
	data := file(red, red, red)
	for scenes, want := range map[string][3]int{"": {60, 60, 60}, "1": {1, 60, 1}, "0,2": {60, 1, 60}, "2-1": {1, 60, 60}, "-1": {60, 60, 60}} {
		images := read(t, data, scenes)
		if got := [3]int{images[0].Width(), images[1].Width(), images[2].Width()}; got != want {
			t.Errorf("%q: the widths are %v, not %v", scenes, got, want)
		}
	}
}

// TestWriter reads the documents of the writer. A document with the usual resolution has the same pixels as its image.
func TestWriter(t *testing.T) {
	for _, name := range []string{"PDF", "PDFA", "AI", "EPDF"} {
		for _, c := range []raster.Compression{raster.CompressionNone, raster.CompressionRLE, raster.CompressionLZW, raster.CompressionZip} {
			want := reftest.Noise(t, 23, 17, raster.SRGB)
			var b bytes.Buffer
			if err := format.Encode(&b, []*raster.Image{want}, name, &format.EncodeOptions{Compression: c}); err != nil {
				t.Fatal(err)
			}
			got := read(t, b.Bytes(), "")[0]
			for y := range 17 {
				for x := range 23 {
					p, q := got.ColorAt(x, y), want.ColorAt(x, y)
					if raster.To8(p.Red) != raster.To8(q.Red) || raster.To8(p.Green) != raster.To8(q.Green) || raster.To8(p.Blue) != raster.To8(q.Blue) {
						t.Fatalf("%s, %v: the pixel %d,%d is %v, not %v", name, c, x, y, p, q)
					}
				}
			}
		}
	}
}

// TestLossy reads documents with methods that change the pixels. JPEG 2000 uses vector code of a library, thus this test is also for the
// setting GOEXPERIMENT=simd.
func TestLossy(t *testing.T) {
	want := reftest.Noise(t, 64, 48, raster.SRGB)
	for y := range want.Height() {
		for i, row := 0, want.Row(y); i < len(row); i++ {
			row[i] = float32((i/3*(i%3+1) + 2*y) * 200)
		}
	}
	for _, c := range []raster.Compression{raster.CompressionJPEG, raster.CompressionJPEG2000} {
		var b bytes.Buffer
		if err := format.Encode(&b, []*raster.Image{want}, "PDF", &format.EncodeOptions{Compression: c, Quality: 95}); err != nil {
			t.Fatal(err)
		}
		got := read(t, b.Bytes(), "")[0]
		for y := range want.Height() {
			for x := range want.Width() {
				p, q := got.ColorAt(x, y), want.ColorAt(x, y)
				if largest := max(math.Abs(float64(p.Red-q.Red)), math.Abs(float64(p.Green-q.Green)), math.Abs(float64(p.Blue-q.Blue))); largest > 2600 {
					t.Fatalf("%v: the pixel %d,%d is %v, not %v", c, x, y, p, q)
				}
			}
		}
	}
}

// TestLimits makes sure that a large page is an error.
func TestLimits(t *testing.T) {
	for _, box := range []string{"0 0 1e9 1e9", "0 0 1e300 10"} {
		if _, err := format.Decode(file([2]string{"/MediaBox [" + box + "]", ""}), "", nil); err == nil {
			t.Errorf("a page with the size %s is not an error", box)
		}
	}
}

// BenchmarkDecode measures a page with 100 squares.
func BenchmarkDecode(b *testing.B) {
	page := [2]string{"/MediaBox [0 0 595 842]", ""}
	for i := range 100 {
		page[1] += fmt.Sprintf("0 0 1 rg %d %d 200 200 re f\n", 3*i, 5*i)
	}
	data := file(page)
	for b.Loop() {
		read(b, data, "")
	}
}

// FuzzDecode makes sure that no file stops the program.
func FuzzDecode(f *testing.F) {
	f.Add(file(red))
	f.Fuzz(func(t *testing.T, data []byte) {
		o := &format.DecodeOptions{Limits: &format.Limits{Width: 500, Height: 500, Memory: 1 << 24}}
		format.Find("PDF").Read(data, o)
	})
}

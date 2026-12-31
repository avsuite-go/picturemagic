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

package fpx

import (
	"bytes"
	"errors"
	"math"
	"os"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/builtin" // For the image that is in the files of ImageMagick.
	"github.com/avsuite-go/picturemagic/format/internal/compound"
	"github.com/avsuite-go/picturemagic/raster"
)

// file returns a file that the FlashPix library made. The files are from the tests of ImageMagick, and show the image "rose:".
//
// Parameters:
//   - name: the name of the file without its extension.
func file(t testing.TB, name string) []byte {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name + ".fpx")
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// rose returns the image "rose:" with 70 x 46 pixels.
func rose(t testing.TB) *raster.Image {
	t.Helper()
	images, err := format.Find("ROSE").Make("", &format.DecodeOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return images[0]
}

// canvas returns a new image.
//
// Parameters:
//   - width, height: the size.
//   - more: the channels that are not colors.
func canvas(t testing.TB, width, height int, more ...raster.Channel) *raster.Image {
	t.Helper()
	m, err := raster.New(width, height, raster.SRGB, more...)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// read reads an image.
//
// Parameters:
//   - data: the file.
//   - scene: the number of the size, or an empty text.
//   - size: the largest size, or an empty text.
func read(t testing.TB, data []byte, scene, size string) *raster.Image {
	t.Helper()
	o := &format.DecodeOptions{Scenes: scene}
	if size != "" {
		o.Defines.Set("size", size)
	}
	images, err := format.Decode(data, "FPX", o)
	if err != nil {
		t.Fatal(err)
	}
	return images[0]
}

// write writes an image.
func write(t testing.TB, m *raster.Image, o *format.EncodeOptions) []byte {
	t.Helper()
	var file bytes.Buffer
	if err := format.Encode(&file, []*raster.Image{m}, "FPX", o); err != nil {
		t.Fatal(err)
	}
	return file.Bytes()
}

// distance returns the root of the mean square of the differences, as a part of the largest sample. The images must have the same size and
// the same channels.
func distance(t testing.TB, a, b *raster.Image) float64 {
	t.Helper()
	if a.Width() != b.Width() || a.Height() != b.Height() || len(a.Pix) != len(b.Pix) {
		t.Fatalf("the sizes are %dx%d and %dx%d, with %d and %d samples", a.Width(), a.Height(), b.Width(), b.Height(), len(a.Pix), len(b.Pix))
	}
	sum := 0.0
	for i, v := range a.Pix {
		d := float64(v-b.Pix[i]) / raster.Max
		sum += float64(d * d)
	}
	return math.Sqrt(sum / float64(len(a.Pix)))
}

// TestLibrary reads files of the FlashPix library.
func TestLibrary(t *testing.T) {
	for name, limit := range map[string]float64{"truecolor": 0, "jpeg": 0.08} {
		if d := distance(t, read(t, file(t, name), "", ""), rose(t)); d > limit {
			t.Errorf("%s: the difference is %g", name, d)
		}
	}
	m := read(t, file(t, "grayscale"), "", "")
	for i := 0; i < len(m.Pix); i += 3 {
		if m.Pix[i] != m.Pix[i+1] || m.Pix[i] != m.Pix[i+2] {
			t.Fatal("the image is not gray")
		}
	}
}

// TestSizes selects different sizes of an image.
func TestSizes(t *testing.T) {
	large := canvas(t, 301, 200)
	for i := range large.Pix {
		large.Pix[i] = raster.From8(100)
	}
	data := write(t, large, nil)
	for _, c := range []struct {
		scene, size   string
		width, height int
	}{{"", "", 301, 200}, {"0", "", 75, 50}, {"1", "", 150, 100}, {"2", "", 301, 200}, {"9", "", 301, 200}, {"", "200x200", 150, 100},
		{"", "10x10", 9, 6}} {
		m := read(t, data, c.scene, c.size)
		if m.Width() != c.width || m.Height() != c.height {
			t.Errorf("%q, %q: the size is %dx%d", c.scene, c.size, m.Width(), m.Height())
		}
		if v := raster.To8(m.Pix[len(m.Pix)-1]); v != 100 {
			t.Errorf("%q, %q: the last sample is %d", c.scene, c.size, v)
		}
	}
}

// TestRoundTrip writes images with different channels, and reads them again.
func TestRoundTrip(t *testing.T) {
	color := rose(t)
	color.Properties.Set("label", "a rose")
	color.Properties.Set("comment", "héllo")
	alpha := canvas(t, 70, 46, raster.Alpha)
	gray := canvas(t, 70, 46)
	for i := range 70 * 46 {
		copy(alpha.Pix[4*i:4*i+3], color.Pix[3*i:])
		alpha.Pix[4*i+3] = raster.From8(uint8(i % 70 * 3))
		for j := range 3 {
			gray.Pix[3*i+j] = color.Pix[3*i]
		}
	}
	for name, m := range map[string]*raster.Image{"color": color, "alpha": alpha, "gray": gray} {
		if d := distance(t, read(t, write(t, m, nil), "", ""), m); d != 0 {
			t.Errorf("%s: the difference is %g", name, d)
		}
		data := write(t, m, &format.EncodeOptions{Compression: raster.CompressionJPEG, Quality: 95})
		if d := distance(t, read(t, data, "", ""), m); d > 0.04 {
			t.Errorf("%s with JPEG: the difference is %g", name, d)
		}
	}
	m := read(t, write(t, color, nil), "", "")
	for name, want := range map[string]string{"label": "a rose", "comment": "héllo"} {
		if text, _ := m.Properties.Get(name); text != want {
			t.Errorf("the %s is %q", name, text)
		}
	}
}

// change returns a file after a change of its entries.
//
// Parameters:
//   - data: the file.
//   - work: changes the directory with the image.
func change(t testing.TB, data []byte, work func(store *compound.Entry)) []byte {
	t.Helper()
	root, err := compound.Read(data)
	if err != nil {
		t.Fatal(err)
	}
	work(root.Find("Data Object Store 000001"))
	var result bytes.Buffer
	if err := compound.Write(&result, root); err != nil {
		t.Fatal(err)
	}
	return result.Bytes()
}

// TestColor reads a tile that has only one color.
func TestColor(t *testing.T) {
	data := change(t, file(t, "truecolor"), func(store *compound.Entry) {
		copy(store.Find("Resolution 0001", tilesName).Data[streamHeaderSize+36:], []byte{0, 0, 0, 0, 0, 0, 0, 0, methodColor, 0, 0, 0, 10, 20, 30, 0})
	})
	m := read(t, data, "", "")
	if r, g, b := raster.To8(m.Pix[0]), raster.To8(m.Pix[1]), raster.To8(m.Pix[2]); r != 10 || g != 20 || b != 30 {
		t.Errorf("the color is %d, %d, %d", r, g, b)
	}
}

// TestPhoto examines the conversion from the color space of the Photo CD. The numbers are for white, black and gray.
func TestPhoto(t *testing.T) {
	pixels := []byte{188, 156, 137, 0, 156, 137, 94, 156, 137}
	fromPhoto(pixels, 3)
	if want := []byte{255, 255, 255, 0, 0, 0, 128, 128, 128}; !bytes.Equal(pixels, want) {
		t.Errorf("the pixels are %v", pixels)
	}
}

// TestDamaged reads files that are not correct.
func TestDamaged(t *testing.T) {
	good := file(t, "jpeg")
	tiles := func(at int, value byte) func(store *compound.Entry) {
		return func(store *compound.Entry) {
			store.Find("Resolution 0001", tilesName).Data[streamHeaderSize+at] = value
		}
	}
	cases := map[string][]byte{
		"empty": nil, "short": good[:5000],
		"no image":    change(t, good, func(store *compound.Entry) { store.Name = "x" }),
		"no list":     change(t, good, func(store *compound.Entry) { store.Find(contentsName).Data = nil }),
		"no tiles":    change(t, good, func(store *compound.Entry) { store.Find("Resolution 0001").Name = "x" }),
		"tile size":   change(t, good, tiles(16, 1)),
		"width":       change(t, good, tiles(5, 200)),
		"position":    change(t, good, tiles(38, 200)),
		"end of JPEG": change(t, change(t, good, tiles(41, 0)), tiles(40, 9)),
	}
	for name, data := range cases {
		if _, err := format.Decode(data, "FPX", nil); !errors.Is(err, format.ErrCorrupt) {
			t.Errorf("%s: the error is %v", name, err)
		}
	}
	if _, err := format.Decode(change(t, good, tiles(44, 9)), "FPX", nil); !errors.Is(err, format.ErrUnsupported) {
		t.Errorf("the compression 9: the error is %v", err)
	}
}

// FuzzRead makes sure that a damaged file cannot stop the program.
func FuzzRead(f *testing.F) {
	f.Add(file(f, "jpeg"))
	f.Add(write(f, rose(f), nil))
	f.Fuzz(func(t *testing.T, data []byte) {
		format.Decode(data, "FPX", &format.DecodeOptions{Limits: &format.Limits{Width: 1000, Height: 1000, Memory: 1 << 24}})
	})
}

// BenchmarkJPEG measures the writer and the reader for an image with 6 million pixels.
func BenchmarkJPEG(b *testing.B) {
	m := canvas(b, 3000, 2000)
	for i := range m.Pix {
		m.Pix[i] = raster.From8(uint8(i/3%3000/12 + i%3*20))
	}
	o := &format.EncodeOptions{Compression: raster.CompressionJPEG}
	data := write(b, m, o)
	b.Run("write", func(b *testing.B) {
		for b.Loop() {
			write(b, m, o)
		}
	})
	b.Run("read", func(b *testing.B) {
		for b.Loop() {
			read(b, data, "", "")
		}
	})
}

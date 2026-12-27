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

package png

import (
	"bytes"
	"errors"
	"image/color"
	"image/png"
	"io"
	"math"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
)

// TestDecodeReference compares the pixels and the metadata of the reader with the C program.
func TestDecodeReference(t *testing.T) {
	magick := reftest.Find(t)
	for _, f := range append(typeFiles(), metadataFiles()...) {
		t.Run(f.name, func(t *testing.T) {
			t.Parallel()
			got, err := format.Decode(f.data, "", nil)
			if err != nil {
				t.Fatal(err)
			}
			reftest.Same(t, got, magick.Read(t, f.data, "PNG"), 0)
			magick.SameMetadata(t, got[0], f.data, "PNG")
		})
	}
}

// TestDecodeDamaged makes sure that the reader gives an error, and that the C program does the same.
func TestDecodeDamaged(t *testing.T) {
	for _, f := range damagedFiles() {
		if _, err := format.Decode(f.data, "PNG", nil); !errors.Is(err, format.ErrCorrupt) {
			t.Errorf("%s: the error is %v", f.name, err)
		}
	}
	magick := reftest.Find(t)
	for _, f := range damagedFiles() {
		if output, err := magick.Try(f.data, "PNG:-", "PAM:-"); err == nil {
			t.Errorf("%s: the C program gives no error and %.60q", f.name, output)
		}
	}
}

// TestLimits makes sure that the reader obeys the limits, and that it does not use memory for a small file with a very large size.
func TestLimits(t *testing.T) {
	small := simple(header{4, 2, 8, typeRGB, false, false})
	for name, test := range map[string]struct {
		data   []byte
		limits format.Limits
		want   error
	}{
		"width":      {small, format.Limits{Width: 3}, format.ErrLimit},
		"memory":     {small, format.Limits{Memory: 4*4*2*3 - 1}, format.ErrLimit},
		"sufficient": {small, format.Limits{Memory: 4 * 4 * 2 * 3}, nil},
		"too large": {assemble(piece("IHDR", headerData(header{1 << 20, 1 << 20, 16, typeRGBA, false, false})...),
			piece("IDAT", deflate(make([]byte, 100))...), piece("IEND")), format.Limits{Memory: 1 << 62}, format.ErrCorrupt},
	} {
		if _, err := format.Decode(test.data, "", &format.DecodeOptions{Limits: &test.limits}); !errors.Is(err, test.want) {
			t.Errorf("%s: the error is %v", name, err)
		}
	}
}

// scene returns an image that is similar to a photograph.
//
// Parameters:
//   - width, height: the size in pixels.
//   - noise: the amount of random differences between the pixels, in units of 8 bits.
//   - more: the channels after red, green and blue.
func scene(t testing.TB, width, height int, noise float64, more ...raster.Channel) *raster.Image {
	t.Helper()
	m, err := raster.New(width, height, raster.SRGB, more...)
	if err != nil {
		t.Fatal(err)
	}
	r, n := rand.New(rand.NewPCG(3, 4)), len(m.Channels())
	for i := range m.Pix {
		x, y := i/n%width, i/n/width
		wave := 128 + 60*math.Sin(float64(x)/90+float64(i%n)) + 60*math.Cos(float64(y)/70)
		m.Pix[i] = raster.From8(uint8(wave + noise*r.Float64()))
	}
	m.Depth = 8
	return m
}

// TestRoundTrip makes sure that the port and the standard library read the pixels that the port wrote. The image has several
// segments, which the writer compresses at the same time.
func TestRoundTrip(t *testing.T) {
	m := scene(t, 700, 900, 4, raster.Alpha)
	for _, c := range []writerCase{
		{format: "PNG"}, {format: "PNG32"}, {format: "PNG64"},
		{format: "PNG", options: format.EncodeOptions{Interlace: raster.InterlacePNG}},
		{format: "PNG", options: format.EncodeOptions{Quality: 5}}, {format: "PNG", options: format.EncodeOptions{Quality: 11}},
	} {
		var b bytes.Buffer
		if err := format.Encode(&b, []*raster.Image{m}, c.format, &c.options); err != nil {
			t.Fatal(err)
		}
		again, err := format.Decode(b.Bytes(), "", nil)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(again[0].Pix, m.Pix) {
			t.Errorf("%s %+v: the pixels are different", c.format, c.options)
		}
		standard, err := png.Decode(&b)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range [][2]int{{0, 0}, {699, 899}, {350, 401}} {
			want := m.Row(p[1])[4*p[0]:]
			// The conversion of the standard library is not exact, because it multiplies the colors by alpha.
			if got := color.NRGBA64Model.Convert(standard.At(p[0], p[1])).(color.NRGBA64); math.Abs(float64(got.G)-float64(want[1])) > 2 || float32(got.A) != want[3] {
				t.Errorf("%s: pixel %d is %v and not %v", c.format, p, got, want[:4])
			}
		}
	}
}

// samePixels reports the first pixel that is different in two images. The images can have different channels.
func samePixels(t *testing.T, got, want *raster.Image) {
	t.Helper()
	p, q := newPixelReader(got, false), newPixelReader(want, false)
	a, b := pixel{alpha: raster.Max}, pixel{alpha: raster.Max}
	for i := range want.Width() * want.Height() {
		p.read(&a, got.Pix[i*p.size:])
		q.read(&b, want.Pix[i*q.size:])
		if a != b {
			t.Fatalf("pixel %d of %d×%d is %v and not %v", i, want.Width(), want.Height(), a, b)
		}
	}
}

// TestPasses makes sure that the compression of a pass can use the data of all passes before it. The passes of a small image are
// shorter than the memory of the compression.
func TestPasses(t *testing.T) {
	for _, size := range []int{1, 5, 60, 200} {
		m := scene(t, size, size, 3, raster.Alpha)
		var b bytes.Buffer
		if err := format.Encode(&b, []*raster.Image{m}, "PNG", &format.EncodeOptions{Interlace: raster.InterlacePNG}); err != nil {
			t.Fatal(err)
		}
		again, err := format.Decode(b.Bytes(), "", nil)
		if err != nil {
			t.Fatal(err)
		}
		samePixels(t, again[0], m)
	}
}

// TestEncodeErrors makes sure that the writer refuses the settings that are not possible.
func TestEncodeErrors(t *testing.T) {
	m := scene(t, 50, 50, 9)
	for _, c := range []writerCase{defines("PNG", "color-type=3"), defines("PNG", "color-type=2", "bit-depth=4"), defines("PNG", "preserve-colormap=1")} {
		if err := format.Encode(io.Discard, []*raster.Image{m}, c.format, &c.options); err == nil {
			t.Errorf("%s: there is no error", c.name)
		}
	}
	if err := format.Encode(io.Discard, []*raster.Image{m, m}, "PNG", nil); !errors.Is(err, format.ErrUnsupported) {
		t.Errorf("two images: the error is %v", err)
	}
}

// FuzzDecode makes sure that the reader accepts all files without a panic, and that the pixels do not change if the port writes and
// reads them again.
func FuzzDecode(f *testing.F) {
	for _, list := range [][]testFile{typeFiles(), metadataFiles(), damagedFiles()} {
		for _, file := range list {
			f.Add(file.data)
		}
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		// The checksums stop nearly all changes, thus the reader ignores them.
		o := &format.DecodeOptions{Limits: &format.Limits{Memory: 1 << 20}}
		o.Defines.Set("png:ignore-crc", "true")
		images, err := format.Decode(data, "PNG", o)
		if err != nil {
			return
		}
		var b bytes.Buffer
		if err := format.Encode(&b, images, "PNG", nil); err != nil {
			t.Fatal(err)
		}
		again, err := format.Decode(b.Bytes(), "", nil)
		if err != nil {
			t.Fatal(err)
		}
		samePixels(t, again[0], images[0])
	})
}

// benchmarkImages returns the images for the benchmarks: a photograph with and without alpha, and a drawing with few colors.
func benchmarkImages(b *testing.B) map[string]*raster.Image {
	drawing := scene(b, 1920, 1080, 0)
	for i, v := range drawing.Pix {
		drawing.Pix[i] = raster.From8(raster.To8(v) &^ 63)
	}
	return map[string]*raster.Image{
		"color": scene(b, 1920, 1080, 6), "alpha": scene(b, 1920, 1080, 6, raster.Alpha), "palette": drawing,
	}
}

func BenchmarkDecode(b *testing.B) {
	for name, m := range benchmarkImages(b) {
		var file bytes.Buffer
		if err := format.Encode(&file, []*raster.Image{m}, "PNG", nil); err != nil {
			b.Fatal(err)
		}
		b.Run(name, func(b *testing.B) {
			b.SetBytes(int64(m.Width() * m.Height()))
			for b.Loop() {
				if _, err := format.Decode(file.Bytes(), "", nil); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkEncode(b *testing.B) {
	for name, m := range benchmarkImages(b) {
		b.Run(name, func(b *testing.B) {
			b.SetBytes(int64(m.Width() * m.Height()))
			for b.Loop() {
				if err := format.Encode(io.Discard, []*raster.Image{m}, "PNG", nil); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

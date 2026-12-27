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
	"fmt"
	"io"
	"math"
	"slices"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
)

// animate returns an MNG file with a page of 12×10 pixels and 50 ticks in a second.
//
// Parameters:
//   - simplicity: the value that tells which chunks the file has.
//   - chunks: the chunks after the header.
func animate(simplicity uint32, chunks ...[]byte) []byte {
	return slices.Concat([]byte(animationSignature), piece("MHDR", big(12, 10, 50, 0, 0, 0, simplicity)...), bytes.Join(chunks, nil), piece("MEND"))
}

// inner returns the chunks of an image without the signature.
//
// Parameters:
//   - width, height: the size in pixels.
//   - colorType: the type of the colors. The samples have 8 bits.
//   - chunks: the chunks before the pixels.
func inner(width, height int, colorType uint8, chunks ...[]byte) []byte {
	return simple(header{width, height, 8, colorType, false, false}, chunks...)[len(signature):]
}

// animationFiles returns files with all chunks of an animation that the port has.
func animationFiles() (list []testFile) {
	add := func(name string, simplicity uint32, chunks ...[]byte) {
		list = append(list, testFile{name, animate(simplicity, chunks...)})
	}
	define := func(object uint16, invisible byte, x, y int32, clip ...uint32) []byte {
		data := append([]byte{byte(object >> 8), byte(object), invisible, 0}, big(uint32(x), uint32(y))...)
		return piece("DEFI", append(data, big(clip...)...)...)
	}
	frame := func(mode byte, rest ...byte) []byte { return piece("FRAM", append([]byte{mode}, rest...)...) }
	full, part, alpha := inner(12, 10, typeRGB), inner(5, 4, typeRGB), inner(5, 6, typeRGBA)
	gray := inner(12, 10, typeGray)
	back := piece("BACK", 100, 1, 50, 2, 200, 3, 1)

	add("simple", 1, full, gray, full)
	add("small images", 1, part, alpha)
	add("one image", 0, part)
	add("full", 0, full, part, alpha)
	add("no image", 0, back)
	add("background", 0, back, part, alpha)
	add("optional background", 3, piece("BACK", 100, 1, 50, 2, 200, 3, 0), part, alpha)
	add("positions", 11, full, define(0, 0, 3, 4), alpha, define(0, 0, -2, 8), alpha, part)
	add("clip", 11, full, define(0, 0, 3, 4, 4, 7, 5, 9), alpha, define(0, 0, 20, 20), part, full)
	add("fully clipped", 0, full, define(0, 0, 0, 0), part)
	add("invisible", 0, full, define(0, 1, 0, 0), part, define(0, 0, 1, 1), alpha)
	add("objects", 0, full, define(3, 0, 1, 2), part, piece("SAVE"), define(4, 0, 2, 2), piece("DISC", 0, 4), part,
		piece("SEEK"), define(5, 0, 3, 3), part)
	add("move", 0, full, define(2, 0, 1, 2), part, piece("MOVE", append([]byte{0, 1, 0, 9, 1}, big(2, 3)...)...), part,
		piece("MOVE", append([]byte{0, 0, 0, 2, 0}, big(4, 1)...)...), part)
	add("change of the clip", 0, full, define(2, 0, 1, 2), piece("CLIP", append([]byte{0, 0, 0, 2, 0}, big(2, 5, 3, 5)...)...), part,
		piece("CLIP", append([]byte{0, 2, 0, 2, 1}, big(1, 2, 0, 1)...)...), part)
	for mode := byte(1); mode <= 4; mode++ {
		name := fmt.Sprintf("framing %d", mode)
		add(name, 0, full, frame(mode), alpha, frame(0), alpha, part, frame(mode), alpha)
		add(name+" delays", 0, full, frame(mode, append([]byte{'a', 0, 1, 0, 0, 0}, big(7)...)...), alpha, frame(0), alpha,
			frame(0, append([]byte{0, 2, 1, 0, 0}, big(3, 9)...)...), part, alpha)
		add(name+" clip", 0, back, full, frame(mode, append(append([]byte{0, 2, 0, 1, 0}, big(4)...), append([]byte{0}, big(2, 7, 1, 8)...)...)...), alpha,
			frame(0, append([]byte{0, 0, 0, 2, 0, 1}, big(1, 2, 1, 0)...)...), alpha, frame(0), alpha, full)
		add(name+" without transparency", 3, full, frame(mode), alpha, part)
	}
	add("end", 11, piece("TERM", append([]byte{3, 0}, big(5, 7)...)...), full, define(0, 0, 1, 1), part)
	add("without an end", 1, piece("TERM", append([]byte{3, 0}, big(0, math.MaxInt32)...)...), full, gray)
	add("last image", 1, piece("TERM", 0), full, gray)
	add("loop", 0, full, piece("LOOP", append([]byte{0}, big(3)...)...), part, define(0, 0, 1, 1), piece("ENDL", 0), alpha)
	add("two loops", 1, piece("LOOP", append([]byte{0}, big(2)...)...), full, piece("LOOP", append([]byte{1}, big(2)...)...), gray, piece("ENDL", 1), piece("ENDL", 0))
	add("empty loop", 1, full, piece("LOOP", append([]byte{0}, big(0)...)...), gray, piece("ENDL", 0), full)
	add("no time", 1, full, gray)
	list[len(list)-1].data = bytes.Replace(list[len(list)-1].data, big(12, 10, 50), big(12, 10, 0), 1)

	for method := byte(0); method <= 5; method++ {
		for _, m := range [][]byte{alpha, part, inner(2, 1, typeGrayAlpha), inner(1, 3, typePalette, colorsFor(8))} {
			add(fmt.Sprintf("magnification %d %x", method, m[8:18]), 1, piece("MAGN", 0, 0, 0, 0, method, 0, 3), m,
				piece("MAGN", 0, 0, 0, 0, method, 0, 2, 0, 3, 0, 1, 0, 4, 0, 5, 0, 1, max(1, 5-method)), m)
		}
	}
	add("no magnification", 1, piece("MAGN", 0, 0, 0, 0, 1, 0, 1), full, piece("MAGN"), part)

	empty := piece("PLTE")
	add("palette", 1, colorsFor(8), inner(12, 10, typePalette, empty), inner(12, 10, typePalette, empty))
	add("colors", 1, piece("sRGB", 1), piece("gAMA", big(50000)...), piece("pHYs", append(big(3000, 2000), 1)...), piece("bKGD", 1, 2, 3, 4, 5, 6), gray, full,
		inner(12, 10, typeRGB, piece("gAMA", big(60000)...), piece("pHYs", append(big(30, 20), 0)...)), piece("sRGB"), piece("gAMA"), piece("pHYs"), piece("bKGD"), full, gray)
	var data []byte
	for _, v := range standardPoints {
		data = append(data, big(uint32(v+900))...)
	}
	add("chromaticities", 1, piece("cHRM", data...), full, piece("cHRM"), full)
	for _, depth := range []int{8, 16} {
		for _, colorType := range []uint8{typeRGB, typeRGBA} {
			add(fmt.Sprintf("differences %d %d", depth, colorType), 1, simple(header{12, 10, depth, colorType, depth == 8, true})[len(signature):])
		}
	}
	add("other chunks", 1, piece("nEED", 255), piece("tEXt", []byte("a\x00b")...), full, piece("abCd"))
	return list
}

// TestDecodeAnimation compares the reader with the C program.
func TestDecodeAnimation(t *testing.T) {
	magick := reftest.Find(t)
	for _, f := range animationFiles() {
		t.Run(f.name, func(t *testing.T) {
			t.Parallel()
			got, err := format.Decode(f.data, "", nil)
			if err != nil {
				t.Fatal(err)
			}
			reftest.Same(t, got, magick.Read(t, f.data, "MNG"), 1e-6)
			magick.SameMetadata(t, got[0], f.data, "MNG")
		})
	}
}

// part describes one image for the tests of the writer.
type part struct {
	width, height int
	alpha, gray   bool
	page          raster.Page
	animation     raster.Animation
	resolution    raster.Resolution
	background    raster.Color
}

// image makes the image. The samples have few different values, some of them transparent.
func (p part) image(t testing.TB) *raster.Image {
	space, more := raster.SRGB, []raster.Channel(nil)
	if p.gray {
		space = raster.GRAY
	}
	if p.alpha {
		more = append(more, raster.Alpha)
	}
	m := reftest.Noise(t, p.width, p.height, space, more...)
	for i, v := range m.Pix {
		m.Pix[i] = raster.From8(85 * (raster.To8(v) / 64))
	}
	m.Depth, m.Page, m.Animation, m.Resolution = 8, p.page, p.animation, p.resolution
	m.Animation.Ticks = 100
	if m.Background = p.background; p.background == (raster.Color{}) {
		m.Background = raster.White
	}
	return m
}

// writtenAnimations are the lists of images for the tests of the writer.
var writtenAnimations = map[string][]part{
	"one":                {{width: 5, height: 4}},
	"one with a page":    {{width: 5, height: 4, alpha: true, page: raster.Page{Width: 9, Height: 8, X: 1, Y: 2}, resolution: raster.Resolution{X: 30, Y: 40, Unit: raster.PixelsPerInch}}},
	"same delays":        {{width: 5, height: 4, animation: raster.Animation{Delay: 4, Iterations: 1}}, {width: 5, height: 4, gray: true, animation: raster.Animation{Delay: 4, Iterations: 1}}},
	"no delays":          {{width: 5, height: 4}, {width: 5, height: 4, alpha: true}},
	"no delays repeated": {{width: 5, height: 4, animation: raster.Animation{Iterations: 7}}, {width: 3, height: 9}},
	"different delays": {{width: 5, height: 4, animation: raster.Animation{Delay: 4}}, {width: 5, height: 4, animation: raster.Animation{Delay: 9}},
		{width: 5, height: 4, animation: raster.Animation{Delay: 9}}, {width: 5, height: 4}},
	"slow":    {{width: 5, height: 4, animation: raster.Animation{Delay: 60}}, {width: 5, height: 4, animation: raster.Animation{Delay: 60}}},
	"slower":  {{width: 5, height: 4, animation: raster.Animation{Delay: 80}}, {width: 5, height: 4, animation: raster.Animation{Delay: 80}}},
	"slowest": {{width: 5, height: 4, animation: raster.Animation{Delay: 300}}, {width: 5, height: 4, animation: raster.Animation{Delay: 300}}},
	"positions": {{width: 15, height: 14, animation: raster.Animation{Delay: 5}}, {width: 5, height: 4, page: raster.Page{Width: 15, Height: 14, X: 1, Y: 2}, animation: raster.Animation{Delay: 5}},
		{width: 5, height: 4, page: raster.Page{Width: 15, Height: 14, X: 1, Y: 2}, animation: raster.Animation{Delay: 5}}, {width: 9, height: 4, page: raster.Page{X: -1}, animation: raster.Animation{Delay: 5}}},
	"positions with an inexact delay": {{width: 5, height: 4, page: raster.Page{Width: 15, Height: 14, X: 1, Y: 2}, animation: raster.Animation{Delay: 7}}, {width: 5, height: 4, animation: raster.Animation{Delay: 7}}},
	"dispose": {{width: 15, height: 14, alpha: true, animation: raster.Animation{Delay: 5, Dispose: raster.DisposeBackground}},
		{width: 5, height: 4, alpha: true, animation: raster.Animation{Delay: 5, Dispose: raster.DisposeBackground}},
		{width: 5, height: 5, alpha: true, animation: raster.Animation{Delay: 5, Dispose: raster.DisposeNone}},
		{width: 5, height: 5, alpha: true, animation: raster.Animation{Delay: 6, Dispose: raster.DisposePrevious}}, {width: 5, height: 5, animation: raster.Animation{Delay: 6}}},
	"dispose with positions": {{width: 15, height: 14, alpha: true, animation: raster.Animation{Delay: 5, Dispose: raster.DisposeBackground}},
		{width: 5, height: 4, page: raster.Page{Width: 15, Height: 14, X: 3, Y: 2}, animation: raster.Animation{Delay: 5, Dispose: raster.DisposeBackground}},
		{width: 5, height: 4, animation: raster.Animation{Delay: 5}}},
	"dispose without alpha": {{width: 5, height: 4, animation: raster.Animation{Dispose: raster.DisposeBackground}}, {width: 5, height: 4, animation: raster.Animation{Dispose: raster.DisposeBackground}}},
	"resolution":            {{width: 5, height: 4, resolution: raster.Resolution{X: 30, Y: 40, Unit: raster.PixelsPerCentimeter}}, {width: 5, height: 4, resolution: raster.Resolution{X: 30, Y: 40, Unit: raster.PixelsPerCentimeter}}},
	"different resolutions": {{width: 5, height: 4, resolution: raster.Resolution{X: 30, Y: 40, Unit: raster.PixelsPerCentimeter}}, {width: 5, height: 4, resolution: raster.Resolution{X: 50, Y: 40}}},
	"background":            {{width: 5, height: 4, alpha: true, background: raster.Color{Red: 257, Blue: raster.Max, Alpha: raster.Max}}, {width: 5, height: 4, background: raster.Color{Red: 257, Blue: raster.Max, Alpha: raster.Max}}},
	"different backgrounds": {{width: 5, height: 4, alpha: true, background: raster.Color{Red: 257, Blue: raster.Max, Alpha: raster.Max}}, {width: 5, height: 4}},
	"gray":                  {{width: 5, height: 4, gray: true}, {width: 5, height: 4, gray: true, alpha: true}},
}

// decodeAll reads a file.
func decodeAll(t testing.TB, file []byte) []*raster.Image {
	t.Helper()
	images, err := format.Decode(file, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	return images
}

// TestEncodeAnimation compares the chunks that the port and the C program write.
func TestEncodeAnimation(t *testing.T) {
	magick := reftest.Find(t)
	for name, parts := range writtenAnimations {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			images := make([]*raster.Image, len(parts))
			for i, p := range parts {
				images[i] = p.image(t)
			}
			for _, c := range []writerCase{{}, {options: format.EncodeOptions{Interlace: raster.InterlacePNG, Quality: 98}}} {
				want, err := magick.TryEncodeList(images, "MNG", append(c.args(), "-define", "mng:need-cacheoff=1")...)
				if err != nil {
					t.Fatal(err)
				}
				var b bytes.Buffer
				c.options.Defines.Set("mng:need-cacheoff", "1")
				if err := format.Encode(&b, images, "MNG", &c.options); err != nil {
					t.Fatal(err)
				}
				// After an image with transparent pixels, the C program writes all other images with an alpha channel.
				var ignored []string
				if slices.ContainsFunc(images, func(m *raster.Image) bool { return m.Has(raster.Alpha) }) {
					ignored = []string{"IHDR", "PLTE", "IDAT"}
				}
				sameContents(t, b.Bytes(), want, ignored...)
				got, all := decodeAll(t, b.Bytes()), magick.Read(t, want, "MNG")
				if len(got) != len(all) {
					t.Fatalf("%d images, the C program has %d", len(got), len(all))
				}
				for i, m := range got {
					reftest.SamePixels(t, m, all[i], 0)
				}
			}
		})
	}
}

// TestDamagedAnimation makes sure that the reader gives the correct error for files that are damaged or not supported.
func TestDamagedAnimation(t *testing.T) {
	image, end := inner(12, 10, typeRGB), piece("MEND")
	file := animate(0, image)
	for name, test := range map[string]struct {
		data []byte
		want error
	}{
		"only a signature":           {[]byte(animationSignature), format.ErrCorrupt},
		"no header":                  {slices.Concat([]byte(animationSignature), image, end), format.ErrCorrupt},
		"short header":               {slices.Concat([]byte(animationSignature), piece("MHDR", 1), image, end), format.ErrCorrupt},
		"no size":                    {bytes.Replace(file, big(12, 10, 50), big(0, 10, 50), 1), format.ErrCorrupt},
		"large size":                 {bytes.Replace(file, big(12, 10, 50), big(65536, 10, 50), 1), format.ErrLimit},
		"no end":                     {file[:len(file)-len(end)], format.ErrCorrupt},
		"no visible image":           {animate(1, piece("DISC")), format.ErrCorrupt},
		"no palette":                 {animate(1, inner(12, 10, typePalette, piece("PLTE"))), format.ErrCorrupt},
		"short image header":         {animate(1, piece("IHDR", 1, 2)), format.ErrCorrupt},
		"object 256":                 {animate(0, piece("DEFI", 1, 0)), format.ErrUnsupported},
		"JNG":                        {animate(0, piece("JHDR")), format.ErrUnsupported},
		"magnification of an object": {animate(0, piece("MAGN", 0, 1)), format.ErrUnsupported},
		"magnification method":       {animate(0, piece("MAGN", 0, 0, 0, 0, 6)), format.ErrUnsupported},
		"large magnification": {animate(1, piece("MAGN", 0, 0, 0, 0, 1, 255, 255), inner(12, 10, typeRGB), piece("LOOP", 0, 0, 0, 9, 9),
			inner(12, 10, typeRGB), piece("ENDL", 0)), format.ErrLimit},
		"long loop":    {animate(1, piece("LOOP", 0, 127, 0, 0, 0), piece("ENDL", 0)), format.ErrLimit},
		"large layers": {bytes.Replace(animate(0, inner(1, 1, typeRGB), inner(1, 1, typeRGB)), big(12, 10, 50), big(65535, 65535, 50), 1), format.ErrLimit},
	} {
		if _, err := format.Decode(test.data, "", nil); !errors.Is(err, test.want) {
			t.Errorf("%s: the error is %v", name, err)
		}
	}
	m := part{width: 2, height: 2, animation: raster.Animation{Dispose: raster.DisposePrevious}}.image(t)
	for name, o := range map[string]*format.EncodeOptions{"previous": {}, "JPEG": {Compression: raster.CompressionJPEG}} {
		if err := format.Encode(io.Discard, []*raster.Image{m}, "MNG", o); !errors.Is(err, format.ErrUnsupported) {
			t.Errorf("%s: the error is %v", name, err)
		}
	}
}

// TestSharedTransparency makes sure that an image with an empty palette also gets the alpha values of the animation. ImageMagick
// ignores them.
func TestSharedTransparency(t *testing.T) {
	images := decodeAll(t, animate(1, colorsFor(8), piece("tRNS", 9, 200), inner(12, 10, typePalette, piece("PLTE"))))
	want := raster.Color{Red: raster.From8(111), Green: raster.From8(148), Blue: raster.From8(185), Alpha: raster.From8(200)}
	if p := images[0].Palette; len(p) != 200 || p[1] != want {
		t.Errorf("the palette has %d colors, and the second one is not %v", len(p), want)
	}
}

// FuzzAnimation makes sure that the reader accepts all files without a panic, and that the port can write the images that it reads.
func FuzzAnimation(f *testing.F) {
	for _, file := range animationFiles() {
		f.Add(file.data)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		o := &format.DecodeOptions{Limits: &format.Limits{Memory: 1 << 20}}
		o.Defines.Set("png:ignore-crc", "true")
		images, err := format.Decode(data, "MNG", o)
		if err != nil {
			return
		}
		var b bytes.Buffer
		if err := format.Encode(&b, images, "MNG", nil); err != nil {
			t.Fatal(err)
		}
		if _, err := format.Decode(b.Bytes(), "MNG", nil); err != nil {
			t.Fatal(err)
		}
	})
}

// BenchmarkAnimation measures eight images of 960×540 pixels.
func BenchmarkAnimation(b *testing.B) {
	var images []*raster.Image
	for i := range 8 {
		m := scene(b, 960, 540, 2)
		m.Animation.Delay = 4 + i%2
		images = append(images, m)
	}
	var file bytes.Buffer
	if err := format.Encode(&file, images, "MNG", nil); err != nil {
		b.Fatal(err)
	}
	b.Run("read", func(b *testing.B) {
		for b.Loop() {
			decodeAll(b, file.Bytes())
		}
	})
	b.Run("write", func(b *testing.B) {
		for b.Loop() {
			if err := format.Encode(io.Discard, images, "MNG", nil); err != nil {
				b.Fatal(err)
			}
		}
	})
}

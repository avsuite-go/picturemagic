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

package bmp_test

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/bmp"
	_ "github.com/avsuite-go/picturemagic/format/jpeg"
	_ "github.com/avsuite-go/picturemagic/format/png"
	_ "github.com/avsuite-go/picturemagic/format/pnm"
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/internal/reftest/filetest"
	"github.com/avsuite-go/picturemagic/raster"
)

// file is a test file.
type file struct {
	name string
	data []byte
}

// parts describes a test file.
type parts struct {
	size          int // The size of the header.
	width, height int
	bits          int
	compression   int
	colors        int      // The number of colors in the header. The value 0 selects the largest number.
	masks         []uint32 // The masks after a header with 40 bytes.
	more          []byte   // The bytes of the header after the first 40 bytes.
	pixels        []byte   // The value nil selects random pixels.
	after         []byte   // The bytes after the pixels.
}

// random returns bytes that look random but are always the same.
func random(n int) []byte {
	r := rand.New(rand.NewPCG(uint64(n), 7))
	data := make([]byte, n)
	for i := range data {
		data[i] = byte(r.Uint32())
	}
	return data
}

// dib returns the bytes of the parts without the header of the file, and the position of the pixels.
func (p parts) dib() ([]byte, int) {
	le := binary.LittleEndian
	b := le.AppendUint32(nil, uint32(p.size))
	entry := 4
	if p.size == 12 {
		entry = 3
		for _, v := range []int{p.width, p.height, 1, p.bits} {
			b = le.AppendUint16(b, uint16(v))
		}
	} else {
		b = le.AppendUint32(b, uint32(p.width))
		b = le.AppendUint32(b, uint32(p.height))
		b = le.AppendUint16(b, 1)
		b = le.AppendUint16(b, uint16(p.bits))
		for _, v := range []int{p.compression, 0, 2835, 11811, p.colors, 0} {
			b = le.AppendUint32(b, uint32(v))
		}
	}
	if b = append(b, p.more...); len(b) < p.size {
		b = append(b, make([]byte, p.size-len(b))...)
	}
	for _, mask := range p.masks {
		b = le.AppendUint32(b, mask)
	}
	if p.size == 64 {
		entry = 3
	}
	if p.bits < 16 {
		count := p.colors
		if count == 0 {
			count = 1 << p.bits
		}
		b = append(b, random(entry*count)...)
	}
	position := len(b)
	pixels := p.pixels
	if pixels == nil {
		pixels = random((p.width*p.bits + 31) / 32 * 4 * max(p.height, -p.height))
		if p.colors > 0 && p.bits == 8 {
			for i := range pixels {
				pixels[i] %= byte(p.colors)
			}
		}
	}
	return append(append(b, pixels...), p.after...), position
}

// bmp returns the bytes of the parts as a BMP file.
func (p parts) bmp() []byte {
	body, position := p.dib()
	le := binary.LittleEndian
	b := le.AppendUint32([]byte("BM"), uint32(14+len(body)))
	b = le.AppendUint32(b, 0)
	b = le.AppendUint32(b, uint32(14+position))
	return append(b, body...)
}

// words returns the bytes of 32-bit numbers.
func words(values ...uint32) []byte {
	var b []byte
	for _, v := range values {
		b = binary.LittleEndian.AppendUint32(b, v)
	}
	return b
}

// version5 returns the header fields after the first 40 bytes.
//
// Parameters:
//   - space: the field for the color space.
//   - intent: the field for the method for colors.
//   - position, size: the place of the color profile.
func version5(space, intent, position, size uint32) []byte {
	return words(0xff0000, 0xff00, 0xff, 0xff000000, space, 0x28f5c280, 0x15c28f40, 0x01eb8500, 0x13333340, 0x26666640, 0x06666680,
		0x09999980, 0x03d70a00, 0x328f5c00, 0x23333, 0x23333, 0x20000, intent, position, size, 0)
}

// The compressed test images have 5×3 pixels.
var (
	rle8 = []byte{5, 1, 0, 0, 2, 2, 0, 3, 7, 8, 9, 0, 0, 0, 1, 4, 1, 3, 3, 5, 0, 0, 0, 1}
	rle4 = []byte{5, 0x12, 0, 0, 2, 0x34, 0, 3, 0x56, 0x70, 0, 0, 5, 0x89, 0, 0, 0, 1}
	move = []byte{2, 1, 0, 2, 1, 1, 1, 4, 0, 0, 5, 3, 0, 1}
)

// common returns files that are possible as BMP and as DIB.
func common() map[string]parts {
	list := map[string]parts{
		"RLE8":      {size: 40, width: 5, height: 3, bits: 8, compression: 1, pixels: rle8},
		"RLE4":      {size: 40, width: 5, height: 3, bits: 4, compression: 2, pixels: rle4},
		"RLE8 move": {size: 40, width: 5, height: 3, bits: 8, compression: 1, pixels: move},
		"565":       {size: 40, width: 7, height: 5, bits: 16, compression: 3, masks: []uint32{0xf800, 0x7e0, 0x1f}},
		"444":       {size: 40, width: 7, height: 5, bits: 16, compression: 3, masks: []uint32{0xf00, 0xf0, 0xf}},
		"no masks":  {size: 40, width: 7, height: 5, bits: 16, compression: 3, masks: []uint32{0, 0, 0}},
		"5 colors":  {size: 40, width: 7, height: 5, bits: 8, colors: 5},
	}
	for _, bits := range []int{1, 4, 8, 16, 24, 32} {
		for _, width := range []int{1, 7, 8, 33} {
			list[fmt.Sprintf("%d bits, width %d", bits, width)] = parts{size: 40, width: width, height: 3, bits: bits}
		}
		list[fmt.Sprintf("%d bits, downward", bits)] = parts{size: 40, width: 9, height: -4, bits: bits}
	}
	return list
}

// files returns correct BMP files.
func files() []file {
	var list []file
	for name, p := range common() {
		list = append(list, file{name, p.bmp()})
	}
	for name, p := range map[string]parts{
		"version 2, 4 bits":  {size: 12, width: 7, height: 5, bits: 4},
		"version 2, 24 bits": {size: 12, width: 7, height: 5, bits: 24},
		"OS/2, 8 bits":       {size: 64, width: 7, height: 5, bits: 8},
		"no alpha":           {size: 40, width: 2, height: 1, bits: 32, pixels: []byte{1, 2, 3, 0, 4, 5, 6, 0}},
		"some alpha":         {size: 40, width: 2, height: 1, bits: 32, pixels: []byte{1, 2, 3, 0, 4, 5, 6, 1}},
		"64 bits":            {size: 40, width: 5, height: 3, bits: 64},
		"32 bits, 10 each":   {size: 40, width: 5, height: 3, bits: 32, compression: 3, masks: []uint32{0x3ff00000, 0xffc00, 0x3ff}},
		"32 bits, no masks":  {size: 40, width: 5, height: 3, bits: 32, compression: 3, masks: []uint32{0, 0, 0}},
		"4 masks":            {size: 40, width: 5, height: 3, bits: 16, compression: 6, masks: []uint32{0x7c00, 0x3e0, 0x1f, 0x8000}},
		"52":                 {size: 52, width: 5, height: 3, bits: 32, compression: 3, more: words(0xff, 0xff00, 0xff0000)},
		"56":                 {size: 56, width: 5, height: 3, bits: 16, compression: 3, more: words(0xf00, 0xf0, 0xf, 0xf000)},
		"56, no bitfields":   {size: 56, width: 5, height: 3, bits: 32, more: words(0xff, 0xff00, 0xff0000, 0xff000000)},
		"mask with holes":    {size: 56, width: 5, height: 3, bits: 32, compression: 3, more: words(0xf0f000, 0x4000, 0xffffffff, 0x3000000)},
		"64 bits, alpha":     {size: 56, width: 5, height: 3, bits: 64, compression: 3, more: words(1, 1, 1, 1)},
		"24 bits, alpha":     {size: 56, width: 5, height: 3, bits: 24, compression: 3, more: words(1, 1, 1, 1)},
		"calibrated":         {size: 108, width: 5, height: 3, bits: 24, more: version5(0, 0, 0, 0)[:68]},
		"version 5":          {size: 124, width: 5, height: 3, bits: 32, compression: 3, more: version5(0x73524742, 1, 0, 0)},
		"profile": {size: 124, width: 2, height: 1, bits: 24, more: version5(0x4D424544, 8, 132, 16),
			after: []byte("\x00\x00\x00\x0dabcdefghi\x00\x00\x00")},
		"RLE8 without end": {size: 40, width: 5, height: 3, bits: 8, compression: 1, pixels: []byte{15, 7, 0, 0}},
	} {
		list = append(list, file{name, p.bmp()})
	}
	return list
}

// damaged returns files that the reader must refuse.
func damaged() []file {
	small := parts{size: 40, width: 2, height: 2, bits: 8, colors: 2}.bmp()
	// change returns a file with one different byte.
	change := func(position int, value byte) []byte {
		b := bytes.Clone(small)
		b[position] = value
		return b
	}
	return []file{
		{"empty", []byte("BM")},
		{"short", small[:len(small)-1]},
		{"other start", append([]byte("IC"), small[2:]...)},
		{"header size", change(14, 41)},
		{"width", change(18, 0)},
		{"height", change(22, 0)},
		{"planes", change(26, 2)},
		{"bits", change(28, 5)},
		{"compression", change(30, 9)},
		{"RLE4 with 8 bits", change(30, 2)},
		{"large width", change(20, 1)},
		{"color number", change(len(small)-4, 2)},
		{"two images", append(bytes.Clone(small), small...)},
		{"short RLE", parts{size: 40, width: 5, height: 3, bits: 8, compression: 1, pixels: rle8[:15]}.bmp()},
		{"RLE end too soon", parts{size: 40, width: 5, height: 3, bits: 8, compression: 1, pixels: []byte{5, 1, 0, 0, 0, 1}}.bmp()},
		{"RLE without end", parts{size: 40, width: 5, height: 3, bits: 8, compression: 1, pixels: []byte{15, 7}}.bmp()},
		{"RLE downward", parts{size: 40, width: 5, height: -3, bits: 8, compression: 1, pixels: rle8}.bmp()},
	}
}

// TestDecodeReference compares the reader of BMP with the C program.
func TestDecodeReference(t *testing.T) {
	magick := reftest.Find(t)
	for _, f := range files() {
		t.Run(f.name, func(t *testing.T) {
			t.Parallel()
			got, err := format.Decode(f.data, "", nil)
			if err != nil {
				t.Fatal(err)
			}
			reftest.Same(t, got, magick.Read(t, f.data, "BMP"), 0)
		})
	}
}

// TestEmbeddedReference compares BMP files that contain a JPEG or a PNG file.
func TestEmbeddedReference(t *testing.T) {
	magick := reftest.Find(t)
	images, err := format.Decode(append([]byte("P6 7 5 255\n"), random(105)...), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	for name, method := range map[string]int{"JPEG": 4, "PNG": 5} {
		var pixels bytes.Buffer
		if err := format.Encode(&pixels, images, name, nil); err != nil {
			t.Fatal(err)
		}
		data := parts{size: 40, width: 7, height: 5, bits: 24, compression: method, pixels: pixels.Bytes()}.bmp()
		got, err := format.Decode(data, "", nil)
		if err != nil {
			t.Fatal(err)
		}
		reftest.Same(t, got, magick.Read(t, data, "BMP"), 0)
	}
}

// TestDIBReference compares the readers of DIB and ICODIB with the C program.
func TestDIBReference(t *testing.T) {
	magick := reftest.Find(t)
	for name, p := range common() {
		for _, as := range []string{"DIB", "ICODIB"} {
			t.Run(name+" "+as, func(t *testing.T) {
				t.Parallel()
				if as == "ICODIB" {
					p.after = random((p.width + 31) / 32 * 4 * max(p.height, -p.height))
				}
				data, _ := p.dib()
				got, err := format.Find(as).Read(data, nil)
				if err != nil {
					t.Fatal(err)
				}
				reftest.Same(t, got, magick.Read(t, data, as), 0)
			})
		}
	}
}

// TestDetect makes sure that the start of a file selects the format.
func TestDetect(t *testing.T) {
	for start, want := range map[string]string{"BM": "BMP", "PT": "BMP", "(\x00": "DIB", "bm": "", "B": "", "(": ""} {
		got := ""
		if f, err := format.Detect([]byte(start), ""); err == nil {
			got = f.Name
		}
		if got != want {
			t.Errorf("%q is %q, not %q", start, got, want)
		}
	}
}

// TestSize compares a DIB that the setting "size" makes smaller.
func TestSize(t *testing.T) {
	data, _ := parts{size: 40, width: 9, height: 5, bits: 24}.dib()
	var o format.DecodeOptions
	o.Defines.Set("size", "4x3")
	images, err := format.Decode(data, "DIB", &o)
	if err != nil {
		t.Fatal(err)
	}
	var got bytes.Buffer
	if err := format.Encode(&got, images, "PPM", nil); err != nil {
		t.Fatal(err)
	}
	if want := reftest.Find(t).Run(t, data, "-size", "4x3", "DIB:-", "PPM:-"); !bytes.Equal(got.Bytes(), want) {
		t.Errorf("%q, the C program has %q", got.Bytes(), want)
	}
}

// settings returns encoder options. The parameters are the names and values of the settings.
func settings(compression raster.Compression, pairs ...string) format.EncodeOptions {
	o := format.EncodeOptions{Compression: compression}
	for i := 0; i < len(pairs); i += 2 {
		o.Defines.Set(pairs[i], pairs[i+1])
	}
	return o
}

// TestEncodeReference compares the bytes of the writers with the C program, for all layouts of the pixels.
func TestEncodeReference(t *testing.T) {
	magick := reftest.Find(t)
	sources := []struct {
		file
		format string
	}{
		{file{"gray", append([]byte("P5 7 5 255\n"), random(35)...)}, "PNM"},
		{file{"color", append([]byte("P6 7 5 65535\n"), random(210)...)}, "PNM"},
		{file{"alpha", append([]byte("P7\nWIDTH 7\nHEIGHT 5\nDEPTH 4\nMAXVAL 255\nTUPLTYPE RGB_ALPHA\nENDHDR\n"), random(140)...)}, "PNM"},
		{file{"CMYK", append([]byte("P7\nWIDTH 7\nHEIGHT 5\nDEPTH 4\nMAXVAL 255\nTUPLTYPE CMYK\nENDHDR\n"), random(140)...)}, "PNM"},
	}
	for _, f := range files() {
		sources = append(sources, struct {
			file
			format string
		}{f, "BMP"})
	}
	none := raster.CompressionUnknown
	options := []format.EncodeOptions{{}, settings(raster.CompressionNone), settings(raster.CompressionRLE), settings(none, "depth", "16"),
		settings(none, "bmp3:alpha", "true"), settings(none, "bmp:format", "bmp3"), settings(none, "bmp:subtype", "RGB565"),
		settings(none, "bmp:subtype", "RGB555"), settings(none, "bmp:subtype", "ARGB4444"), settings(none, "bmp:subtype", "ARGB1555")}
	for _, f := range sources {
		t.Run(f.name, func(t *testing.T) {
			t.Parallel()
			for _, o := range options {
				for _, to := range []string{"BMP", "BMP2", "BMP3", "DIB"} {
					filetest.SameWriter(t, magick, f.data, f.format, to, o)
				}
			}
		})
	}
}

// TestDecodeDamaged makes sure that the reader gives an error, and that the C program does the same.
func TestDecodeDamaged(t *testing.T) {
	for _, f := range damaged() {
		if _, err := format.Decode(f.data, "BMP", nil); !errors.Is(err, format.ErrCorrupt) {
			t.Errorf("%s: the error is %v", f.name, err)
		}
	}
	magick := reftest.Find(t)
	for _, f := range damaged() {
		if output, err := magick.Try(f.data, "BMP:-", "PAM:-"); err == nil {
			t.Errorf("%s: the C program gives no error and %.60q", f.name, output)
		}
	}
}

// FuzzDecode makes sure that no file stops the program, and that the reader accepts all files of the writer.
func FuzzDecode(f *testing.F) {
	for _, file := range append(files(), damaged()...) {
		f.Add(file.data)
		f.Add(file.data[min(14, len(file.data)):])
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		for _, name := range []string{"BMP", "DIB", "ICODIB"} {
			images, err := format.Find(name).Read(data, &format.DecodeOptions{Limits: &format.Limits{Memory: 1 << 20}})
			if err != nil {
				continue
			}
			for _, to := range []string{"BMP", "BMP3", "DIB"} {
				var b bytes.Buffer
				if err := format.Encode(&b, images[:1], to, nil); err != nil {
					t.Fatal(err)
				}
				if again, err := format.Find(to).Read(b.Bytes(), nil); err != nil || len(again) != 1 {
					t.Fatalf("%s: %d images and the error %v", to, len(again), err)
				}
			}
		}
	})
}

// benchmarks has the layouts for the measurements. Each image has two million pixels.
var benchmarks = []parts{
	{size: 40, width: 1920, height: 1080, bits: 8},
	{size: 40, width: 1920, height: 1080, bits: 24},
	{size: 56, width: 1920, height: 1080, bits: 32, compression: 3, more: words(0xff0000, 0xff00, 0xff, 0xff000000)},
	{size: 40, width: 1920, height: 1080, bits: 16},
}

// BenchmarkDecode measures the reader.
func BenchmarkDecode(b *testing.B) {
	for _, p := range benchmarks {
		data := p.bmp()
		b.Run(fmt.Sprint(p.bits), func(b *testing.B) {
			b.SetBytes(int64(len(data)))
			for b.Loop() {
				if _, err := format.Decode(data, "", nil); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// BenchmarkEncode measures the writer.
func BenchmarkEncode(b *testing.B) {
	for _, p := range benchmarks[:3] {
		images, err := format.Decode(p.bmp(), "", nil)
		if err != nil {
			b.Fatal(err)
		}
		b.Run(fmt.Sprint(p.bits), func(b *testing.B) {
			for b.Loop() {
				if err := format.Encode(io.Discard, images, "BMP", nil); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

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

package ico_test

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/ico"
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

// random returns bytes that look random but are always the same.
func random(n int) []byte {
	r := rand.New(rand.NewPCG(uint64(n), 7))
	data := make([]byte, n)
	for i := range data {
		data[i] = byte(r.Uint32())
	}
	return data
}

// bitmap returns an image of an icon with random pixels, colors and mask.
//
// Parameters:
//   - width, height: the size for the header.
//   - realWidth, realHeight: the number of pixels in the file.
//   - bits: the number of bits of a pixel.
//   - colors: the number of colors in the header. The value 0 selects the largest number.
func bitmap(width, height, realWidth, realHeight, bits, colors int) []byte {
	le := binary.LittleEndian
	b := le.AppendUint32(nil, 40)
	b = le.AppendUint32(b, uint32(width))
	b = le.AppendUint32(b, uint32(2*height))
	b = le.AppendUint16(b, 1)
	b = le.AppendUint16(b, uint16(bits))
	for _, v := range []int{0, 0, 2835, 2835, colors, 0} {
		b = le.AppendUint32(b, uint32(v))
	}
	if colors == 0 && bits <= 16 {
		colors = 1 << bits
	}
	b = append(b, random(4*colors)...)
	pixels := (realWidth*bits + 31) / 32 * 4 * realHeight
	if bits != 32 {
		pixels += (realWidth + 31) / 32 * 4 * realHeight
	}
	return append(b, random(pixels)...)
}

// icon returns a file with images.
//
// Parameters:
//   - kind: 1 for an icon and 2 for a cursor.
//   - width, height: the size for the list of the images.
//   - images: the bytes of the images.
func icon(kind, width, height int, images ...[]byte) []byte {
	le := binary.LittleEndian
	head := le.AppendUint16([]byte{0, 0, byte(kind), 0}, uint16(len(images)))
	var body []byte
	for _, b := range images {
		head = append(head, byte(width), byte(height), 0, 0, 1, 0, 8, 0)
		head = le.AppendUint32(head, uint32(len(b)))
		head = le.AppendUint32(head, uint32(6+16*len(images)+len(body)))
		body = append(body, b...)
	}
	return append(head, body...)
}

// simple returns a file with one correct image.
func simple(width, height, bits, colors int) []byte {
	return icon(1, width, height, bitmap(width, height, width, height, bits, colors))
}

// source returns a file in the PAM format with random samples.
//
// Parameters:
//   - width, height, depth: the size and the number of samples of a pixel.
//   - kind: the name for the samples, such as "RGB".
func source(width, height, depth int, kind string) []byte {
	head := fmt.Sprintf("P7\nWIDTH %d\nHEIGHT %d\nDEPTH %d\nMAXVAL 255\nTUPLTYPE %s\nENDHDR\n", width, height, depth, kind)
	return append([]byte(head), random(width*height*depth)...)
}

// old returns an icon of Windows 1.
func old(start, width, height int) []byte {
	b := binary.LittleEndian.AppendUint16(nil, uint16(start))
	b = append(b, 1, 2, 3, 4, byte(width), 0, byte(height), 0, 4, 0, 0, 0)
	return append(b, random(width/8*height*2)...)
}

// files returns correct files.
func files() []file {
	list := []file{
		{"cursor", icon(2, 7, 5, bitmap(7, 5, 7, 5, 4, 0))},
		{"three images", icon(1, 7, 5, bitmap(7, 5, 7, 5, 4, 0), bitmap(16, 16, 16, 16, 32, 0), bitmap(3, 2, 3, 2, 24, 0))},
		{"size in the list", icon(1, 7, 5, bitmap(0, 0, 7, 5, 8, 0))},
		{"size 256", icon(1, 0, 0, bitmap(0, 0, 256, 256, 1, 0))},
		{"5 colors", simple(7, 5, 8, 5)},
		{"16 bits, 256 colors", simple(7, 5, 16, 256)},
		{"24 bits with colors", simple(7, 5, 24, 3)},
		{"after the image", append(simple(7, 5, 24, 0), 1, 2, 3)},
		{"Windows 1", old(1, 32, 32)},
		{"Windows 1, 64×32", old(0x101, 64, 32)},
		{"Windows 1, 32×64", old(0x201, 32, 64)},
	}
	for _, bits := range []int{1, 4, 8, 24, 32} {
		for _, width := range []int{1, 8, 33} {
			list = append(list, file{fmt.Sprintf("%d bits, width %d", bits, width), simple(width, 3, bits, 0)})
		}
	}
	return list
}

// damaged returns files that the reader must refuse.
func damaged() []file {
	small := simple(4, 3, 8, 2)
	// change returns a file with one different byte.
	change := func(position int, value byte) []byte {
		b := bytes.Clone(small)
		b[position] = value
		return b
	}
	return []file{
		{"empty", []byte{0, 0}},
		{"kind", change(2, 3)},
		{"no images", change(4, 0)},
		{"too many images", change(5, 5)},
		{"list", small[:20]},
		{"image size", change(16, 1)},
		{"offset", change(20, 1)},
		{"bits", change(6+16+14, 33)},
		{"2 bits", change(6+16+14, 2)},
		{"short", small[:len(small)-1]},
		{"Windows 1 size", old(1, 48, 32)},
	}
}

// TestDecodeReference compares the reader with the C program.
func TestDecodeReference(t *testing.T) {
	magick := reftest.Find(t)
	for _, f := range files() {
		t.Run(f.name, func(t *testing.T) {
			t.Parallel()
			got, err := format.Decode(f.data, "ICO", nil)
			if err != nil {
				t.Fatal(err)
			}
			reftest.Same(t, got, magick.Read(t, f.data, "ICO"), 0)
		})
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

// TestEncodeReference compares the bytes of the writer with the C program.
func TestEncodeReference(t *testing.T) {
	magick := reftest.Find(t)
	for _, f := range append(files(), file{"gray", source(7, 5, 1, "GRAYSCALE")}, file{"color", source(33, 9, 3, "RGB")},
		file{"alpha", source(7, 5, 4, "RGB_ALPHA")}, file{"CMYK", source(7, 5, 4, "CMYK")}, file{"300", source(300, 257, 3, "RGB")}) {
		t.Run(f.name, func(t *testing.T) {
			t.Parallel()
			from := "ICO"
			if f.data[0] == 'P' {
				from = "PNM"
			}
			// The compression prevents PNG images.
			for _, to := range []string{"ICO", "CUR", "ICON", "ICN"} {
				if f.name != "three images" || to == "ICO" {
					filetest.SameWriter(t, magick, f.data, from, to, settings(raster.CompressionNone))
				}
			}
			filetest.SameWriter(t, magick, f.data, from, "ICO", settings(raster.CompressionNone, "icon:auto-resize", "48, 16"))
		})
	}
}

// TestPNGReference compares icons that contain PNG images. The bytes are different, because the two programs compress in different
// ways, thus the test compares the images. Each program reads the files of both programs.
func TestPNGReference(t *testing.T) {
	magick := reftest.Find(t)
	for _, size := range []int{32, 300} {
		for kind, depth := range map[string]int{"RGB": 3, "RGB_ALPHA": 4} {
			t.Run(fmt.Sprint(kind, size), func(t *testing.T) {
				t.Parallel()
				data := source(size, size, depth, kind)
				images, err := format.Decode(data, "", nil)
				if err != nil {
					t.Fatal(err)
				}
				var got bytes.Buffer
				o := settings(raster.CompressionUnknown, "icon:png-compression-size", "32")
				if err := format.Encode(&got, images, "ICO", &o); err != nil {
					t.Fatal(err)
				}
				want := magick.Run(t, data, "PNM:-", "-define", "icon:png-compression-size=32", "ICO:-")
				// The sizes of the PNG files are at the end of the start.
				if start := 6 + 8; !bytes.Equal(got.Bytes()[:start], want[:start]) || !bytes.Contains(got.Bytes()[:30], []byte("PNG")) {
					t.Errorf("the icon starts with %q, not %q", got.Bytes()[:30], want[:30])
				}
				for _, file := range [][]byte{got.Bytes(), want} {
					again, err := format.Decode(file, "ICO", nil)
					if err != nil {
						t.Fatal(err)
					}
					reftest.Same(t, again, magick.Read(t, got.Bytes(), "ICO"), 0)
					reftest.Same(t, again, magick.Read(t, want, "ICO"), 0)
				}
			})
		}
	}
}

// TestLimits makes sure that the writer refuses large images and incorrect sizes.
func TestLimits(t *testing.T) {
	images, err := format.Decode(append([]byte("P5 513 1 255\n"), make([]byte, 513)...), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := format.Encode(io.Discard, images, "ICO", nil); !errors.Is(err, format.ErrLimit) {
		t.Errorf("the error is %v", err)
	}
	for _, list := range []string{"15", "513", "a", "16;32"} {
		o := settings(raster.CompressionNone, "icon:auto-resize", list)
		if err := format.Encode(io.Discard, images, "ICO", &o); err == nil {
			t.Errorf("the sizes %q give no error", list)
		}
	}
}

// TestDecodeDamaged makes sure that the reader gives an error, and that the C program does the same.
func TestDecodeDamaged(t *testing.T) {
	for _, f := range damaged() {
		if _, err := format.Decode(f.data, "ICO", nil); !errors.Is(err, format.ErrCorrupt) {
			t.Errorf("%s: the error is %v", f.name, err)
		}
	}
	// The C program gives an image with incorrect pixels for this file.
	if _, err := format.Decode(old(1, 32, 32)[:200], "ICO", nil); !errors.Is(err, format.ErrCorrupt) {
		t.Errorf("a short icon of Windows 1: the error is %v", err)
	}
	magick := reftest.Find(t)
	for _, f := range damaged() {
		if output, err := magick.Try(f.data, "ICO:-", "PAM:-"); err == nil {
			t.Errorf("%s: the C program gives no error and %.60q", f.name, output)
		}
	}
}

// FuzzDecode makes sure that no file stops the program, and that the reader accepts all files of the writer.
func FuzzDecode(f *testing.F) {
	for _, file := range append(files(), damaged()...) {
		f.Add(file.data)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		images, err := format.Find("ICO").Read(data, &format.DecodeOptions{Limits: &format.Limits{Memory: 1 << 20}})
		if err != nil {
			return
		}
		var b bytes.Buffer
		o := settings(raster.CompressionNone)
		if err := format.Encode(&b, images, "ICO", &o); errors.Is(err, format.ErrLimit) {
			return
		} else if err != nil {
			t.Fatal(err)
		}
		if again, err := format.Find("ICO").Read(b.Bytes(), nil); err != nil || len(again) != len(images) {
			t.Fatalf("%d images and the error %v", len(again), err)
		}
	})
}

// BenchmarkDecode measures the reader.
func BenchmarkDecode(b *testing.B) {
	for _, bits := range []int{8, 32} {
		data := icon(1, 0, 0, bitmap(256, 256, 256, 256, bits, 0))
		b.Run(fmt.Sprint(bits), func(b *testing.B) {
			b.SetBytes(int64(len(data)))
			for b.Loop() {
				if _, err := format.Decode(data, "ICO", nil); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// BenchmarkEncode measures the writer.
func BenchmarkEncode(b *testing.B) {
	images, err := format.Decode(icon(1, 0, 0, bitmap(256, 256, 256, 256, 32, 0)), "ICO", nil)
	if err != nil {
		b.Fatal(err)
	}
	for b.Loop() {
		if err := format.Encode(io.Discard, images, "ICO", nil); err != nil {
			b.Fatal(err)
		}
	}
}

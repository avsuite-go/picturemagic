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

package gif_test

import (
	"bytes"
	"compress/lzw"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/gif"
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

// colorBytes returns a palette with 3 bytes for each color.
func colorBytes(count int) []byte {
	r := rand.New(rand.NewPCG(uint64(count), 3))
	data := make([]byte, 3*count)
	for i := range data {
		data[i] = byte(r.Uint32())
	}
	return data
}

// start returns the header of a file with a page of 12×10 pixels.
//
// Parameters:
//   - bits: the number of bits of a color in the common palette, or 0 for no palette.
//   - background: the number of the background color.
func start(bits, background int) []byte {
	b := append([]byte("GIF89a"), 12, 0, 10, 0)
	if bits == 0 {
		return append(b, 0, byte(background), 0)
	}
	return append(append(b, 0x80|byte(bits-1), byte(background), 0), colorBytes(1<<bits)...)
}

// blocks divides data into the blocks of a file.
func blocks(data []byte, size int) []byte {
	var b []byte
	for part := range slices.Chunk(data, size) {
		b = append(append(b, byte(len(part))), part...)
	}
	return append(b, 0)
}

// picture returns the bytes of an image with random colors.
//
// Parameters:
//   - x, y, width, height: the position and the size.
//   - bits: the number of bits of a color.
//   - local: tells if the image has its own palette.
//   - interlace: tells if the rows have the order of an interlaced file. The test does not change the order of the colors.
func picture(x, y, width, height, bits int, local, interlace bool) []byte {
	b := []byte{','}
	for _, v := range []int{x, y, width, height} {
		b = binary.LittleEndian.AppendUint16(b, uint16(v))
	}
	flags := byte(0)
	if interlace {
		flags |= 0x40
	}
	if local {
		b = append(append(b, flags|0x80|byte(bits-1)), colorBytes(1<<bits)...)
	} else {
		b = append(b, flags)
	}
	r := rand.New(rand.NewPCG(uint64(width), uint64(height)))
	numbers := make([]byte, width*height)
	for i := range numbers {
		// Many equal colors give long sequences.
		if i > 0 && r.Uint32()%4 != 0 {
			numbers[i] = numbers[i-1]
		} else {
			numbers[i] = byte(r.Uint32N(1 << bits))
		}
	}
	size := max(bits, 2)
	var data bytes.Buffer
	w := lzw.NewWriter(&data, lzw.LSB, size)
	w.Write(numbers)
	w.Close()
	return append(append(b, byte(size)), blocks(data.Bytes(), 255)...)
}

// control returns the block with the transparent color and the time.
func control(dispose, delay, transparent int) []byte {
	flags := byte(dispose << 2)
	if transparent >= 0 {
		flags |= 1
	}
	return []byte{'!', 0xf9, 4, flags, byte(delay), byte(delay >> 8), byte(transparent), 0}
}

// application returns an application block.
func application(name, data string) []byte {
	return append(append([]byte{'!', 0xff, 11}, name...), blocks([]byte(data), 200)...)
}

// comment returns a comment block.
func comment(text string, size int) []byte {
	return append([]byte{'!', 0xfe}, blocks([]byte(text), size)...)
}

// files returns correct files.
func files() []file {
	end := []byte{';'}
	join := func(parts ...[]byte) []byte { return slices.Concat(append(parts, end)...) }
	list := []file{
		{"animation", join(start(4, 3), application("NETSCAPE2.0", "\x01\x05\x00"), control(1, 10, -1), picture(0, 0, 12, 10, 4, false, false),
			control(2, 20, 5), picture(2, 3, 5, 4, 4, false, false), control(3, 700, 1), picture(1, 0, 6, 8, 3, true, true),
			picture(0, 0, 12, 10, 4, false, false))},
		{"endless animation", join(start(2, 0), application("NETSCAPE2.0", "\x01\x00\x00"), picture(0, 0, 3, 3, 2, false, false),
			picture(0, 0, 3, 3, 2, false, false))},
		{"animation without loop", join(start(2, 0), picture(0, 0, 3, 3, 2, false, false), picture(1, 1, 2, 2, 2, false, false))},
		{"comments", join(start(2, 0), comment(strings.Repeat("words ", 100), 255), picture(0, 0, 3, 3, 2, false, false),
			comment("second\nimage", 3), picture(0, 0, 3, 3, 2, false, false), comment("no image", 255))},
		{"empty comment", join(start(2, 0), comment("", 255), picture(0, 0, 3, 3, 2, false, false))},
		{"comment with zero", join(start(2, 0), comment("one\x00two", 255), picture(0, 0, 3, 3, 2, false, false))},
		{"no palette", join(start(0, 7), picture(0, 0, 3, 3, 1, false, false))},
		{"background", join(start(2, 9), control(0, 0, 3), picture(0, 0, 3, 3, 2, false, false))},
		{"transparent color after the palette", join(start(2, 1), control(0, 0, 4), picture(0, 0, 4, 4, 2, false, false))},
		{"transparent color too high", join(start(2, 1), control(0, 0, 9), picture(0, 0, 4, 4, 2, false, false))},
		{"gamma", join(start(3, 1), application("ImageMagick", "gamma=0.75"), picture(0, 0, 4, 4, 3, false, false))},
		{"linear gamma", join(start(3, 1), application("ImageMagick", "gamma=1.0"), picture(0, 0, 4, 4, 3, false, false))},
		{"linear gray", join(start(0, 1), application("ImageMagick", "gamma=1.0"), picture(0, 0, 4, 4, 1, false, false))},
		{"profiles", join(start(3, 1), application("ICCRGBG1012", strings.Repeat("profile", 90)), application("Some thing1", "abc"),
			application("Another\x00\x00\x00\x00", "xyz"), application("MGKIPTC0000", "\x1c\x02\x05\x00\x01a"),
			picture(0, 0, 4, 4, 3, false, false))},
		{"unknown extension", join(start(3, 1), []byte{'!', 0x01, 2, 5, 6, 0, 0}, picture(0, 0, 4, 4, 3, false, false))},
		{"no end", slices.Concat(start(3, 1), picture(0, 0, 4, 4, 3, false, false))},
		{"large", join(start(8, 1), picture(0, 0, 300, 200, 8, false, true))},
	}
	for bits := 1; bits <= 8; bits++ {
		list = append(list, file{fmt.Sprintf("%d bits", bits), join(start(bits, 1), picture(0, 0, 33, 17, bits, false, bits%2 == 0))})
	}
	for height := 1; height <= 9; height++ {
		list = append(list, file{fmt.Sprintf("interlaced, %d rows", height), join(start(3, 1), picture(0, 0, 4, height, 3, false, true))})
	}
	return list
}

// damaged returns files that the reader must refuse.
func damaged() []file {
	image := picture(0, 0, 30, 30, 2, false, false)
	empty := bytes.Clone(image)
	empty[5] = 0 // The width.
	large := bytes.Clone(image)
	large[6], large[8] = 255, 255
	size := bytes.Clone(image)
	size[10] = 13
	return []file{
		{"no image", append(start(2, 0), ';')},
		{"short header", []byte("GIF89a\x01\x00")},
		{"short palette", start(4, 0)[:30]},
		{"no width", append(start(2, 0), empty...)},
		{"large size", append(start(2, 0), large...)},
		{"size of a color", append(start(2, 0), size...)},
		{"short image", append(start(2, 0), image[:len(image)-20]...)},
		{"color number", append(start(2, 0), picture(0, 0, 30, 30, 3, false, false)...)},
		{"short extension", append(start(2, 0), '!')},
		{"second image", slices.Concat(start(2, 0), image, image[:9])},
	}
}

// TestDecodeReference compares the reader with the C program.
func TestDecodeReference(t *testing.T) {
	magick := reftest.Find(t)
	for _, f := range files() {
		t.Run(f.name, func(t *testing.T) {
			t.Parallel()
			got, err := format.Decode(f.data, "", nil)
			if err != nil {
				t.Fatal(err)
			}
			reftest.Same(t, got, magick.Read(t, f.data, "GIF"), 0)
		})
	}
}

// pam returns a file with random colors.
//
// Parameters:
//   - width, height: the size.
//   - tuple, depth: the type of the colors and the number of samples of a pixel.
//   - smooth: selects slow changes of the colors.
func pam(width, height int, tuple string, depth int, smooth bool) []byte {
	b := fmt.Appendf(nil, "P7\nWIDTH %d\nHEIGHT %d\nDEPTH %d\nMAXVAL 255\nTUPLTYPE %s\nENDHDR\n", width, height, depth, tuple)
	r := rand.New(rand.NewPCG(9, uint64(width)))
	for i := range width * height * depth {
		v := byte(r.Uint32())
		if smooth {
			x, y, c := i/depth%width, i/depth/width, i%depth
			v = byte(200*x/width+50*c*y/height) + v%4
		}
		b = append(b, v)
	}
	return b
}

// TestEncodeReference compares the bytes of the writer with the C program. This includes the compressed colors.
func TestEncodeReference(t *testing.T) {
	magick := reftest.Find(t)
	var interlace format.EncodeOptions
	interlace.Defines.Set("interlace", "GIF")
	check := func(name string, data []byte, from string, height int) {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			for _, to := range []string{"GIF", "GIF87"} {
				filetest.SameWriter(t, magick, data, from, to, format.EncodeOptions{})
				// ImageMagick writes wrong rows into interlaced files with 3 or 4 rows. The port does not.
				if height > 4 {
					filetest.SameWriter(t, magick, data, from, to, interlace)
				}
			}
		})
	}
	for _, f := range files() {
		images, err := format.Decode(f.data, "", nil)
		if err != nil {
			t.Fatal(err)
		}
		height := images[0].Height()
		for _, m := range images {
			height = min(height, m.Height())
		}
		check(f.name, f.data, "GIF", height)
	}
	for _, s := range []struct {
		tuple string
		depth int
	}{{"GRAYSCALE", 1}, {"GRAYSCALE_ALPHA", 2}, {"RGB", 3}, {"RGB_ALPHA", 4}, {"CMYK", 4}, {"BLACKANDWHITE", 1}} {
		check(s.tuple+" noise", pam(40, 30, s.tuple, s.depth, false), "PAM", 30)
		check(s.tuple+" smooth", pam(200, 90, s.tuple, s.depth, true), "PAM", 90)
	}
	check("full table", pam(400, 300, "GRAYSCALE", 1, false), "PAM", 300)
	check("two images", append(pam(40, 30, "RGB", 3, true), pam(30, 20, "RGB_ALPHA", 4, true)...), "PAM", 20)
}

// TestInterlace makes sure that all rows of an interlaced file are correct, also for images with few rows.
func TestInterlace(t *testing.T) {
	var o format.EncodeOptions
	o.Defines.Set("interlace", "GIF")
	for height := 1; height < 20; height++ {
		images, err := format.Decode(slices.Concat(start(4, 0), picture(0, 0, 5, height, 4, false, false)), "", nil)
		if err != nil {
			t.Fatal(err)
		}
		var b bytes.Buffer
		if err := format.Encode(&b, images, "GIF", &o); err != nil {
			t.Fatal(err)
		}
		again, err := format.Decode(b.Bytes(), "", nil)
		if err != nil {
			t.Fatal(err)
		}
		if again[0].Interlace != raster.InterlaceGIF || !slices.Equal(again[0].Pix, images[0].Pix) {
			t.Errorf("%d rows: the pixels are different", height)
		}
	}
}

// TestDecodeDamaged makes sure that the reader gives an error, and that the C program does the same.
func TestDecodeDamaged(t *testing.T) {
	for _, f := range damaged() {
		if _, err := format.Decode(f.data, "GIF", nil); !errors.Is(err, format.ErrCorrupt) {
			t.Errorf("%s: the error is %v", f.name, err)
		}
	}
	magick := reftest.Find(t)
	for _, f := range damaged() {
		if output, err := magick.Try(f.data, "GIF:-", "PAM:-"); err == nil {
			t.Errorf("%s: the C program gives no error and %.60q", f.name, output)
		}
	}
}

// FuzzDecode makes sure that no file stops the program, and that the reader accepts all files of the writer.
func FuzzDecode(f *testing.F) {
	for _, file := range append(files(), damaged()...) {
		if len(file.data) < 5000 {
			f.Add(file.data)
		}
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		images, err := format.Decode(data, "GIF", &format.DecodeOptions{Limits: &format.Limits{Memory: 1 << 20}})
		if err != nil {
			return
		}
		var b bytes.Buffer
		if err := format.Encode(&b, images, "GIF", nil); err != nil {
			t.Fatal(err)
		}
		again, err := format.Decode(b.Bytes(), "GIF", nil)
		if err != nil || len(again) != len(images) {
			t.Fatalf("%d images, then %d and the error %v", len(images), len(again), err)
		}
		for i, m := range images {
			if len(m.Palette) <= 256 && !m.Has(raster.Alpha) && !slices.Equal(m.Palette, again[i].Palette[:len(m.Palette)]) {
				t.Fatalf("image %d has a different palette", i)
			}
		}
	})
}

// benchmarks has images with two million pixels.
var benchmarks = map[string][]byte{
	"noise":  slices.Concat(start(8, 0), picture(0, 0, 1920, 1080, 8, false, false)),
	"smooth": pam(1920, 1080, "GRAYSCALE", 1, true),
}

// BenchmarkDecode measures the reader.
func BenchmarkDecode(b *testing.B) {
	for name, data := range benchmarks {
		images, err := format.Decode(data, "", nil)
		if err != nil {
			b.Fatal(err)
		}
		var file bytes.Buffer
		if err := format.Encode(&file, images, "GIF", nil); err != nil {
			b.Fatal(err)
		}
		b.Run(name, func(b *testing.B) {
			for b.Loop() {
				if _, err := format.Decode(file.Bytes(), "", nil); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// BenchmarkEncode measures the writer without the reduction of the colors.
func BenchmarkEncode(b *testing.B) {
	for name, data := range benchmarks {
		images, err := format.Decode(data, "", nil)
		if err != nil {
			b.Fatal(err)
		}
		var file bytes.Buffer
		if err := format.Encode(&file, images, "GIF", nil); err != nil {
			b.Fatal(err)
		}
		if images, err = format.Decode(file.Bytes(), "", nil); err != nil {
			b.Fatal(err)
		}
		b.Run(name, func(b *testing.B) {
			for b.Loop() {
				if err := format.Encode(io.Discard, images, "GIF", nil); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

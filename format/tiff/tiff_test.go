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

// Package tiff_test makes sure that the port reads and writes the same files as the C program.
package tiff_test

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/avsuite-go/imagelibs/jpeg"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/tiff"
	"github.com/avsuite-go/picturemagic/format/tiff/internal/codec"
	"github.com/avsuite-go/picturemagic/format/tiff/internal/ifd"
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
)

// different has the files for which the C program gives a different result. The file DETAILS.md of the package has the reasons.
var different = map[string]bool{
	"logl.tif": true, "pixarf.tif": true, "rlew.tif": true,
	"JPEG separate gray alpha": true, "JPEG separate white is zero": true, "JPEG separate RGB unknown": true,
	"YCbCr 1 4": true, "YCbCr 1 4 tiles": true, "YCbCr 2 4": true, "YCbCr 2 4 tiles": true, "YCbCr 4 4 tiles": true,
}

// TestDecodeReference compares the pixels and the metadata of the reader with the C program.
func TestDecodeReference(t *testing.T) {
	magick := reftest.Find(t)
	for _, f := range files(t) {
		t.Run(f.name, func(t *testing.T) {
			t.Parallel()
			got, err := format.Decode(f.data, "TIFF", nil)
			if err != nil {
				t.Fatal(err)
			}
			if different[f.name] {
				return
			}
			reftest.Same(t, got, magick.Read(t, f.data, "TIFF"), 0)
			magick.SameMetadata(t, got[0], f.data, "TIFF")
		})
	}
}

// TestDecodeOptions compares the reader with the C program for the special settings.
func TestDecodeOptions(t *testing.T) {
	magick := reftest.Find(t)
	tagged := newFile("", source{photometric: 2, samples: 3, bits: 8, bigEndian: true, more: setTags}).data
	unknown := newFile("", source{photometric: 2, samples: 4, bits: 8, extras: []uint64{0}}).data
	for _, c := range []struct {
		name  string
		data  []byte
		value string
	}{
		{"tiff:exif-properties", tagged, "false"},
		{"tiff:gps-properties", tagged, "false"},
		{"tiff:assume-alpha", unknown, "true"},
	} {
		t.Run(c.name, func(t *testing.T) {
			var o format.DecodeOptions
			o.Defines.Set(c.name, c.value)
			got, err := format.Decode(c.data, "TIFF", &o)
			if err != nil {
				t.Fatal(err)
			}
			// The file in the format of ImageMagick keeps the pixels and the metadata.
			miff := magick.Run(t, c.data, "-define", c.name+"="+c.value, "TIFF:-", "MIFF:-")
			reftest.Same(t, got, magick.Read(t, miff, "MIFF"), 0)
			magick.SameMetadata(t, got[0], miff, "MIFF")
		})
	}
}

// TestIgnoreTags makes sure that the reader ignores the tags of a list.
func TestIgnoreTags(t *testing.T) {
	var o format.DecodeOptions
	o.Defines.Set("tiff:ignore-tags", "270, 700")
	got, err := format.Decode(newFile("", source{photometric: 2, samples: 3, bits: 8, bigEndian: true, more: setTags}).data, "", &o)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := got[0].Properties.Get("comment"); ok {
		t.Error("the image has a comment")
	}
	if _, ok := got[0].Profiles.Get("xmp"); ok {
		t.Error("the image has an XMP profile")
	}
}

// TestGroup4 compares the reader of GROUP4 with the C program.
func TestGroup4(t *testing.T) {
	magick := reftest.Find(t)
	page := newFile("", source{photometric: 0, samples: 1, bits: 1, width: 61, height: 23}).data
	data := magick.Run(t, page, "TIFF:-", "GROUP4:-")
	var o format.DecodeOptions
	o.Defines.Set("size", "61x23")
	got, err := format.Decode(data, "GROUP4", &o)
	if err != nil {
		t.Fatal(err)
	}
	reftest.Same(t, got, magick.Read(t, page, "TIFF"), 0)
}

// writerCase has the settings for one test of the writer.
type writerCase struct {
	format  string
	options format.EncodeOptions
	args    []string // The same settings for the C program.
}

// newCase returns the settings that a text gives.
//
// Parameters:
//   - text: the name of the format, and settings with the form name=value. Names without a colon are "compress", "quality" and "interlace".
func newCase(text string) writerCase {
	words := strings.Fields(text)
	c := writerCase{format: words[0]}
	for _, word := range words[1:] {
		name, value, _ := strings.Cut(word, "=")
		switch name {
		case "compress":
			c.options.Compression, _ = raster.ParseCompression(value)
			c.args = append(c.args, "-compress", value)
		case "quality":
			c.options.Quality, _ = strconv.Atoi(value)
			c.args = append(c.args, "-quality", value)
		case "interlace":
			c.options.Interlace = raster.InterlacePlane
			c.args = append(c.args, "-interlace", value)
		default:
			c.options.Defines.Set(name, value)
			c.args = append(c.args, "-define", word)
		}
	}
	return c
}

// writerFiles returns the images for the tests of the writer.
func writerFiles() []file {
	one := func(name string, s source) file { return newFile(name, s) }
	return []file{
		one("bits", source{photometric: 1, samples: 1, bits: 1}),
		one("gray", source{photometric: 1, samples: 1, bits: 8}),
		one("gray alpha", source{photometric: 1, samples: 2, bits: 16, extras: []uint64{2}}),
		one("palette", source{photometric: 3, samples: 1, bits: 4}),
		one("RGB", source{photometric: 2, samples: 3, bits: 8, width: 150, height: 97}),
		one("RGB alpha", source{photometric: 2, samples: 4, bits: 8, extras: []uint64{2}}),
		one("RGB 16", source{photometric: 2, samples: 3, bits: 16}),
		one("RGB float", source{photometric: 2, samples: 3, bits: 32, float: true}),
		one("CMYK", source{photometric: 5, samples: 4, bits: 8}),
		one("CMYK alpha", source{photometric: 5, samples: 5, bits: 8, extras: []uint64{2}}),
		one("metadata", source{photometric: 2, samples: 3, bits: 8, bigEndian: true, more: setTags}),
		newFile("several", source{photometric: 2, samples: 3, bits: 8}, source{photometric: 1, samples: 1, bits: 8, width: 9, height: 5}),
	}
}

// writerSettings has the settings for the tests of the writer.
var writerSettings = []string{
	"TIFF", "TIF", "TIFF64", "PTIF", "GROUP4",
	"TIFF compress=none", "TIFF compress=rle", "TIFF compress=lzw", "TIFF compress=zip", "TIFF compress=lzma", "TIFF compress=zstd",
	"TIFF compress=jpeg", "TIFF compress=jpeg quality=30", "TIFF compress=jpeg tiff:jpeg-tables-mode=0",
	"TIFF compress=jpeg tiff:jpeg-tables-mode=1 interlace=plane", "TIFF compress=jpeg tiff:tile-geometry=32x48",
	"TIFF compress=lerc", "TIFF compress=lerc interlace=plane", "TIFF compress=lerc quantum:format=signed",
	"TIFF compress=lerc tiff:endian=msb tiff:alpha=associated",
	"TIFF compress=webp", "TIFF compress=webp quality=100",
	"TIFF compress=fax", "TIFF compress=group4",
	"TIFF interlace=plane", "TIFF compress=lzw interlace=plane",
	"TIFF tiff:endian=msb", "TIFF tiff:endian=msb compress=lzw", "TIFF tiff:fill-order=lsb", "TIFF tiff:predictor=1 compress=zip",
	"TIFF tiff:rows-per-strip=7", "TIFF tiff:rows-per-strip=0", "TIFF tiff:rows-per-strip=1000",
	"TIFF tiff:photometric=min-is-white", "TIFF tiff:photometric=min-is-black", "TIFF tiff:photometric=rgb",
	"TIFF tiff:alpha=associated", "TIFF tiff:alpha=unassociated", "TIFF tiff:alpha=unspecified",
	"TIFF quantum:format=floating-point", "TIFF quantum:format=signed", "TIFF tiff:write-layers=false",
	"PTIF tiff:tile-geometry=32x32",
}

// differentWriter has the settings for which the C program gives a different result. The file DETAILS.md has the reasons.
var differentWriter = map[string]bool{
	"gray alpha TIFF compress=jpeg tiff:tile-geometry=32x48":             true,
	"RGB alpha TIFF compress=jpeg tiff:tile-geometry=32x48":              true,
	"CMYK TIFF compress=jpeg tiff:tile-geometry=32x48":                   true,
	"metadata TIFF compress=jpeg tiff:tile-geometry=32x48":               true,
	"metadata TIFF compress=fax":                                         true,
	"palette PTIF tiff:tile-geometry=32x32":                              true,
	"palette TIFF quantum:format=floating-point":                         true,
	"RGB float TIFF tiff:endian=msb compress=lzw":                        true,
	"RGB float TIFF compress=lerc tiff:endian=msb tiff:alpha=associated": true,
}

// tags returns a text for each tag of a file. It leaves out the positions and the sizes of the strips, because these depend on the
// program.
func tags(t *testing.T, data []byte) []string {
	t.Helper()
	f, err := ifd.Open(data)
	if err != nil {
		t.Fatal(err)
	}
	var list []string
	for offset, i := f.First, 0; offset != 0; i++ {
		d, err := f.Directory(offset)
		if err != nil {
			t.Fatal(err)
		}
		for _, tag := range d.Tags {
			if slices.Contains([]uint16{273, 279, 324, 325}, tag.ID) {
				continue
			}
			text := fmt.Sprintf("%d: tag %d, type %d, count %d:", i, tag.ID, tag.Type, tag.Count)
			if tag.Type != ifd.Rational { // Different fractions can have the same value.
				list = append(list, fmt.Sprintf("%s %.80x", text, tag.Data))
				continue
			}
			for i := range tag.Count {
				v, _ := tag.Real(i)
				text += fmt.Sprintf(" %.5g", v)
			}
			list = append(list, text)
		}
		offset = d.Next
	}
	return list
}

// TestEncodeReference compares the tags and the pixels of the writer with the C program.
func TestEncodeReference(t *testing.T) {
	magick := reftest.Find(t)
	for _, f := range writerFiles() {
		for _, setting := range writerSettings {
			name := f.name + " " + setting
			if differentWriter[name] || f.name == "several" && setting == "GROUP4" {
				continue
			}
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				c := newCase(setting)
				images, err := format.Decode(f.data, "TIFF", nil)
				if err != nil {
					t.Fatal(err)
				}
				var b bytes.Buffer
				encodeErr := format.Encode(&b, images, c.format, &c.options)
				want, err := magick.Try(f.data, append(append([]string{"TIFF:-"}, c.args...), c.format+":-")...)
				if err != nil && errors.Is(encodeErr, format.ErrUnsupported) {
					return // The two programs refuse the image.
				}
				if err != nil || encodeErr != nil {
					t.Fatalf("the error is %v, the C program has %v", encodeErr, err)
				}
				if c.format == "GROUP4" {
					if !bytes.Equal(b.Bytes(), want) {
						t.Errorf("%d bytes are different from the %d bytes of the C program", b.Len(), len(want))
					}
					return
				}
				if got, want := tags(t, b.Bytes()), tags(t, want); !slices.Equal(got, want) {
					t.Errorf("the tags are\n%s\nthe C program has\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
				}
				again, err := format.Decode(b.Bytes(), "TIFF", nil)
				if err != nil {
					t.Fatal(err)
				}
				reftest.Same(t, again, magick.Read(t, want, "TIFF"), 0)
				reftest.Same(t, again, magick.Read(t, b.Bytes(), "TIFF"), 0)
			})
		}
	}
}

// scene returns an image that is similar to a photograph.
//
// Parameters:
//   - width, height: the size in pixels.
//   - noise: the amount of random differences between the pixels, in units of 8 bits.
//   - space: the color space.
//   - more: the channels after the colors.
func scene(t testing.TB, width, height int, noise float64, space raster.Colorspace, more ...raster.Channel) *raster.Image {
	t.Helper()
	m, err := raster.New(width, height, space, more...)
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

// samePixels compares two images.
//
// Parameters:
//   - got, want: the images.
//   - tolerance: the largest permitted difference.
func samePixels(t *testing.T, got, want *raster.Image, tolerance float32) {
	t.Helper()
	if got.Width() != want.Width() || got.Height() != want.Height() || len(got.Pix) != len(want.Pix) {
		t.Fatalf("the image is %dx%d with %d samples, not %dx%d with %d", got.Width(), got.Height(), len(got.Pix),
			want.Width(), want.Height(), len(want.Pix))
	}
	for i, v := range got.Pix {
		if d := v - want.Pix[i]; d > tolerance || d < -tolerance {
			t.Fatalf("sample %d is %v, not %v", i, v, want.Pix[i])
		}
	}
}

// TestRoundTrip makes sure that the reader gets the pixels that the writer got, for all depths and compressions.
func TestRoundTrip(t *testing.T) {
	images := map[string]*raster.Image{
		"color": scene(t, 300, 170, 9, raster.SRGB), "color alpha": scene(t, 300, 170, 9, raster.SRGB, raster.Alpha),
		"gray": scene(t, 300, 170, 9, raster.GRAY), "Lab": scene(t, 300, 170, 9, raster.Lab), "CMYK": scene(t, 300, 170, 9, raster.CMYK),
	}
	for i, v := range images["Lab"].Pix { // The lowest and the highest values are the same number in a file.
		images["Lab"].Pix[i] = min(max(v, 1000), 60000)
	}
	for name, m := range images {
		for _, setting := range []string{"none", "rle", "lzw", "zip", "lzma", "zstd"} {
			for _, more := range []string{"", " tiff:endian=msb", " quantum:format=floating-point", " quantum:format=floating-point tiff:endian=msb",
				" quantum:format=signed", " tiff:tile-geometry=48x32", " interlace=plane"} {
				t.Run(name+" "+setting+more, func(t *testing.T) {
					t.Parallel()
					c := newCase("TIFF compress=" + setting + more)
					for _, depth := range []int{8, 12, 16, 24, 32} {
						if depth == 12 && strings.Contains(more, "format") {
							continue
						}
						m := *m
						m.Depth = depth
						var b bytes.Buffer
						if err := format.Encode(&b, []*raster.Image{&m}, "TIFF", &c.options); err != nil {
							t.Fatal(depth, err)
						}
						again, err := format.Decode(b.Bytes(), "", nil)
						if err != nil {
							t.Fatal(depth, err)
						}
						tolerance := float32(0.02)
						if depth == 12 {
							tolerance = 8.01
						} else if strings.Contains(more, "floating") && depth <= 16 {
							tolerance = 32 // A number with 16 bits has 11 significant bits.
						} else if strings.Contains(more, "signed") && depth == 8 {
							tolerance = 257
						} else if depth == 24 {
							tolerance = 0.51
						}
						if name == "Lab" {
							tolerance += 130 // The sign moves the values by a half of a step.
						}
						samePixels(t, again[0], &m, tolerance)
					}
				})
			}
		}
	}
}

// TestSpecialFiles makes sure that the reader is correct for files for which the C program is not.
func TestSpecialFiles(t *testing.T) {
	list := map[string][]byte{}
	for _, f := range files(t) {
		list[f.name] = f.data
	}
	first := func(name string) *raster.Image {
		images, err := format.Decode(list[name], "", nil)
		if err != nil {
			t.Fatal(name, err)
		}
		return images[0]
	}
	// The adjacent pixels of this file have almost the same intensity.
	m := first("pixarf.tif")
	for i := 1; i < m.Width(); i++ {
		if d := m.Pix[i] - m.Pix[i-1]; d > 8000 || d < -8000 {
			t.Errorf("PixarLog: pixel %d is %v after %v", i, m.Pix[i], m.Pix[i-1])
		}
	}
	// The two files have the same pixels.
	samePixels(t, first("rlew.tif"), first("rle.tif"), 0)
	// These two files also have the same pixels. The first one moves the adaptive pixel, and the other one has the smaller context.
	samePixels(t, first("jbigmove.tif"), first("jbigrows.tif"), 0)
	if m := first("logl.tif"); m.Space != raster.GRAY {
		t.Errorf("LogL: the color space is %v", m.Space)
	}
}

// TestJPEG12 makes sure that the port reads JPEG data with 12 bits. Many versions of the C library cannot read them.
func TestJPEG12(t *testing.T) {
	const width, height = 33, 17
	pixels := make([]uint16, width*height)
	for i := range pixels {
		pixels[i] = uint16(2048 + 1500*math.Sin(float64(i%width)/9)*math.Cos(float64(i/width)/7))
	}
	var b bytes.Buffer
	e, err := jpeg.NewEncoder(&b, jpeg.EncodeOptions{
		Width: width, Height: height, Components: 1, Precision: 12, InputColor: jpeg.ColorGray, Quality: 100,
	})
	if err == nil {
		err = errors.Join(e.WriteRows16(pixels, width, height), e.Close())
	}
	if err != nil {
		t.Fatal(err)
	}
	f := newFile("", source{photometric: 1, samples: 1, bits: 12, width: width, height: height, method: codec.JPEG, pixels: b.Bytes()})
	got, err := format.Decode(f.data, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	for i, v := range got[0].Pix {
		if d := v - raster.FromRange(uint64(pixels[i]), 4095); d > 50 || d < -50 {
			t.Fatalf("pixel %d has a difference of %v", i, d)
		}
	}
}

// damaged returns files that are not correct.
func damaged() map[string][]byte {
	good := newFile("", source{photometric: 2, samples: 3, bits: 8, method: codec.LZW, rows: 5}).data
	change := func(f func(w *ifd.Writer, d *ifd.Directory)) []byte {
		return newFile("", source{photometric: 2, samples: 3, bits: 8, more: f}).data
	}
	set := func(id uint16, values ...uint64) []byte {
		return change(func(w *ifd.Writer, d *ifd.Directory) { w.SetIntegers(d, id, ifd.Long, values...) })
	}
	loop := newFile("", source{photometric: 1, samples: 1, bits: 8}).data
	copy(loop[len(loop)-4:], loop[4:8]) // The next directory is the first one.
	return map[string][]byte{
		"short header":    good[:6],
		"no directory":    good[:len(good)/2],
		"short directory": good[:len(good)-30],
		"no strips":       set(273),
		"strip position":  set(273, 1<<31),
		"strip size": newFile("", source{photometric: 2, samples: 3, bits: 8, method: codec.LZW, more: func(w *ifd.Writer, d *ifd.Directory) {
			w.SetIntegers(d, 279, ifd.Long, 10)
		}}).data,
		"no width": set(256, 0),
		"large size": change(func(w *ifd.Writer, d *ifd.Directory) {
			w.SetIntegers(d, 256, ifd.Long, 1<<27)
			w.SetIntegers(d, 257, ifd.Long, 1<<27)
		}),
		"samples":     set(277, 60000),
		"bits":        set(258, 77),
		"bits differ": set(258, 8, 8, 4),
		"method":      set(259, 7),
		"predictor":   newFile("", source{photometric: 2, samples: 3, bits: 8, method: codec.LZW, more: func(w *ifd.Writer, d *ifd.Directory) { w.SetIntegers(d, 317, ifd.Short, 9) }}).data,
		"loop":        loop,
	}
}

// TestDecodeDamaged makes sure that the reader gives an error for damaged files.
func TestDecodeDamaged(t *testing.T) {
	for name, data := range damaged() {
		if _, err := format.Decode(data, "TIFF", nil); !errors.Is(err, format.ErrCorrupt) && !errors.Is(err, format.ErrUnsupported) &&
			!errors.Is(err, format.ErrLimit) {
			t.Errorf("%s: the error is %v", name, err)
		}
	}
}

// TestLimits makes sure that the reader obeys the limits before it uses memory.
func TestLimits(t *testing.T) {
	small := newFile("", source{photometric: 2, samples: 3, bits: 8}).data
	for name, test := range map[string]struct {
		limits format.Limits
		want   error
	}{
		"width":      {format.Limits{Width: 36}, format.ErrLimit},
		"memory":     {format.Limits{Memory: 37*23*3*4 - 1}, format.ErrLimit},
		"sufficient": {format.Limits{Memory: 37 * 23 * 3 * 4}, nil},
	} {
		if _, err := format.Decode(small, "", &format.DecodeOptions{Limits: &test.limits}); !errors.Is(err, test.want) {
			t.Errorf("%s: the error is %v", name, err)
		}
	}
}

// TestEncodeErrors makes sure that the writer refuses the settings that are not possible.
func TestEncodeErrors(t *testing.T) {
	m := scene(t, 20, 20, 0, raster.SRGB)
	for _, setting := range []string{"TIFF compress=lerc quantum:format=floating-point", "TIFF compress=webp quantum:format=floating-point"} {
		c := newCase(setting)
		if err := format.Encode(io.Discard, []*raster.Image{m}, c.format, &c.options); err == nil {
			t.Errorf("%s: there is no error", setting)
		}
	}
}

// FuzzDecode makes sure that no file stops the program, and that the reader accepts all files of the writer.
func FuzzDecode(f *testing.F) {
	for _, file := range files(f) {
		if len(file.data) < 3000 {
			f.Add(file.data)
		}
	}
	for _, data := range damaged() {
		f.Add(data)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		images, err := format.Decode(data, "TIFF", &format.DecodeOptions{Limits: &format.Limits{Memory: 1 << 20}})
		if err != nil {
			return
		}
		var b bytes.Buffer
		if err := format.Encode(&b, images, "TIFF", nil); err != nil {
			t.Fatal(err)
		}
		again, err := format.Decode(b.Bytes(), "TIFF", nil)
		if err != nil || len(again) != len(images) {
			t.Fatalf("%d images, then %d and the error %v", len(images), len(again), err)
		}
	})
}

// benchmarkCases has the settings for the benchmarks.
var benchmarkCases = []string{"none", "rle", "lzw", "zip", "zstd", "jpeg", "webp", "lerc", "group4"}

// benchmark calls a function for an image with two million pixels and each compression.
//
// Parameters:
//   - f: the function. Its parameters are the image and the settings.
func benchmark(b *testing.B, f func(b *testing.B, m *raster.Image, o *format.EncodeOptions)) {
	color, bits := scene(b, 1920, 1080, 6, raster.SRGB), scene(b, 1920, 1080, 6, raster.GRAY)
	for i, v := range bits.Pix {
		bits.Pix[i] = raster.Max * float32(math.Round(float64(v/raster.Max)))
	}
	bits.Depth = 1
	for _, name := range benchmarkCases {
		m := color
		if name == "group4" {
			m = bits
		}
		c := newCase("TIFF compress=" + name)
		b.Run(name, func(b *testing.B) {
			b.SetBytes(int64(m.Width() * m.Height()))
			f(b, m, &c.options)
		})
	}
}

func BenchmarkDecode(b *testing.B) {
	benchmark(b, func(b *testing.B, m *raster.Image, o *format.EncodeOptions) {
		var file bytes.Buffer
		if err := format.Encode(&file, []*raster.Image{m}, "TIFF", o); err != nil {
			b.Fatal(err)
		}
		for b.Loop() {
			if _, err := format.Decode(file.Bytes(), "", nil); err != nil {
				b.Fatal(err)
			}
		}
	})
}

func BenchmarkEncode(b *testing.B) {
	benchmark(b, func(b *testing.B, m *raster.Image, o *format.EncodeOptions) {
		for b.Loop() {
			if err := format.Encode(io.Discard, []*raster.Image{m}, "TIFF", o); err != nil {
				b.Fatal(err)
			}
		}
	})
}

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

package miff_test

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/miff"
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/internal/reftest/filetest"
	"github.com/avsuite-go/picturemagic/raster"
)

// head returns the start of a header with the size 4×3.
//
// Parameters:
//   - more: the other words.
func head(more string) string {
	return "id=ImageMagick version=1.0\ncolumns=4 rows=3 " + more + "\n\f\n:\x1a"
}

// ramp returns bytes that increase.
func ramp(count int) string {
	b := make([]byte, count)
	for i := range b {
		b[i] = byte(7*i + i/5)
	}
	return string(b)
}

// written has files that the tests make without a program.
var written = map[string]string{
	"no words":     "ID=IMAGEMAGICK columns=4 rows=3 :\n" + ramp(36),
	"depth 5":      head("depth=5") + ramp(36),
	"depth 12":     head("depth=12") + ramp(72),
	"depth 24":     head("depth=24") + ramp(144),
	"depth 64":     head("depth=64") + ramp(288),
	"LSB":          head("depth=16 endian=LSB") + ramp(72),
	"half":         head("depth=16 quantum:format=floating-point colorspace=Gray") + strings.Repeat("\x3a\x12\x35\x67", 6),
	"float 32":     head("depth=32 quantum-format={FloatingPoint} endian=LSB colorspace=Gray") + strings.Repeat("\x12\x34\x56\x3e", 12),
	"signed":       head("depth=8 quantum:format=signed colorspace=Gray") + ramp(12),
	"gray ramp":    head("class=PseudoClass") + ramp(12),
	"index 16":     head("class=PseudoClass colors=300 depth=16") + ramp(1800) + strings.Repeat("\x01\x02\x00\x07", 6),
	"index 32":     head("class=PseudoClass colors=3 depth=32") + ramp(36) + strings.Repeat("\x00\x00\x00\x02\x00\x00\x00\x01", 6),
	"index alpha":  head("class=PseudoClass colors=3 alpha-trait=Blend") + ramp(9) + strings.Repeat("\x02\x80\x01\xff", 6),
	"index gray":   head("class=PseudoClass colors=3 colorspace=Gray") + "\x05\x05\x05\x90\x90\x90\xf0\xf0\xf0" + strings.Repeat("\x02\x01\x00", 4),
	"runs":         head("compression=RLE") + "\x01\x02\x03\x04\x05\x06\x07\x05\x08\x09\x0a\xff",
	"runs 32":      head("compression=RLE depth=32 colorspace=CMYK matte=True") + ramp(20) + "\x02" + ramp(20) + "\x08",
	"runs index":   head("compression=RLE class=PseudoClass colors=3 depth=16 matte=1") + ramp(18) + "\x00\x02\x80\x10\x03\x00\x01\xff\xff\x07",
	"JPEG":         head("compression=JPEG quality=77") + ramp(36),
	"comment":      "{a \\} comment\\\\ {}id=ImageMagick columns=4 rows=3 , ;label={two\nlines \\{x\\}} Empty={} number=3 nothing=x a\\b=c :\n" + ramp(36),
	"unknown":      head("colorspace=nothing compression=nothing units=x orientation=y dispose=z rendering-intent=w endian=v alpha-trait=u") + ramp(36),
	"names":        head("colorspace=Lab units=Pixels-Per_Inch orientation=right-top dispose=previous rendering-intent=saturation") + ramp(36),
	"numbers":      head("delay=7 ticks-per-second=50 iterations=3 gamma=0.7 resolution=300x150 page=20x10-2+1 quality=33") + ramp(36),
	"paper":        head("page=A4 resolution=96 units=PixelsPerCentimeter") + ramp(36),
	"primaries":    head("depth=16 red-primary=0.6,0.3 green-primary=0.2 blue-primary=0.1,0.2 white-point=0.3,0.4 background-color=#FFFFA5A50000") + ramp(72),
	"montage":      head("montage=4x3+0+0") + "a.png\nb.png\n\x00" + ramp(36),
	"profiles":     head("profile=xmp profile=iptc profile=other") + "\x00\x00\x00\x03abc\x00\x00\x00\x00\x00\x00\x00\x02xy" + ramp(36),
	"two images":   head("") + ramp(36) + " \n\x00" + head("depth=16 colorspace=Gray") + ramp(24) + "end",
	"other spaces": head("colorspace=YCbCr") + ramp(36),
}

// made has the arguments for the C program that make files from an image with noise.
var made = map[string]string{
	"plain": "", "8": "-depth 8", "16": "-depth 16", "32": "-depth 32", "gray": "-colorspace Gray -depth 8", "CMYK": "-colorspace CMYK -depth 16",
	"alpha": "-alpha on -channel A -evaluate multiply 0.5 +channel -depth 8", "palette": "-colors 20 -depth 8",
	"palette 16": "-colors 20 -depth 16", "gray alpha": "-colorspace Gray -alpha on -depth 16", "LSB": "-depth 16 -endian LSB",
	"small float": "-depth 16 -evaluate multiply 0.777", "large float": "-depth 32 -evaluate multiply 1.777",
	"animation": "( -clone 0 -flip ) ( -clone 0 -depth 8 -page +2+3 ) -set delay 5 -set dispose background -loop 4",
	"text":      "-set comment {a\\b} -set label one -set Zone -set density 200x100 -units PixelsPerInch", "equal": "-threshold 60%",
}

// compressions has the names of the compressions that the C program writes.
var compressions = []string{"", "None", "RLE", "Zip", "LZW", "BZip", "JPEG"}

// files returns the files that the C program makes from an image.
func files(t *testing.T, magick reftest.Program) map[string][]byte {
	source, all := reftest.Noise(t, 23, 9, raster.SRGB), map[string][]byte{}
	for i := range source.Pix[:300] { // The start of the image has equal pixels.
		source.Pix[i] = 4000
	}
	for name, args := range made {
		for _, c := range compressions {
			args := strings.Fields(args)
			for i, arg := range args {
				if arg == "Zone" {
					args[i] = "Zone two words"
					args = append(args[:i+1], append([]string{"x y"}, args[i+1:]...)...)
					break
				}
			}
			if c != "" {
				args = append(args, "-compress", c)
			}
			data, err := magick.TryEncode(source, "MIFF", args...)
			if err != nil {
				t.Fatal(name, c, err)
			}
			all[strings.TrimSpace(name+" "+c)] = data
		}
	}
	return all
}

// each calls a function for each test file, in separate tests.
func each(t *testing.T, magick reftest.Program, test func(t *testing.T, data []byte)) {
	all := files(t, magick)
	for name, data := range all { // These are the usual values. The port does not keep them.
		all[name] = bytes.ReplaceAll(data, []byte("endian=MSB\n"), nil)
	}
	for name, data := range written {
		all["written "+name] = []byte(data)
	}
	for name, data := range all {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			test(t, data)
		})
	}
}

// TestDecodeReference compares the samples and the metadata of the reader with the C program.
func TestDecodeReference(t *testing.T) {
	magick := reftest.Find(t)
	each(t, magick, func(t *testing.T, data []byte) {
		images, err := format.Decode(data, "MIFF", nil)
		if err != nil {
			t.Fatal(err)
		}
		reftest.Same(t, images, magick.Read(t, data, "MIFF"), 0)
		if !bytes.Contains(data, []byte("montage=")) { // The C program cannot write these images as JSON.
			magick.SameMetadata(t, images[0], data, "MIFF")
		}
	})
}

// TestEncodeReference compares the files of the writer with the C program.
func TestEncodeReference(t *testing.T) {
	magick := reftest.Find(t)
	options := []format.EncodeOptions{{}, {Compression: raster.CompressionNone}, {Compression: raster.CompressionRLE},
		{Compression: raster.CompressionJPEG}}
	for _, setting := range []string{"endian=LSB", "endian=MSB", "quantum:format=floating-point", "quantum:format=unsigned", "quality=35"} {
		o := format.EncodeOptions{}
		name, value, _ := strings.Cut(setting, "=")
		o.Defines.Set(name, value)
		options = append(options, o)
	}
	each(t, magick, func(t *testing.T, data []byte) {
		if bytes.Contains(data, []byte("montage=")) {
			return // An image of the port does not have this information.
		}
		for _, o := range options {
			if kind, _ := o.Defines.Get("quantum:format"); kind == "floating-point" && bytes.Contains(data, []byte("PseudoClass")) {
				continue // The port writes integers for the numbers of colors.
			}
			filetest.SameWriter(t, magick, data, "MIFF", "MIFF", o)
		}
	})
}

// encode writes images to memory.
func encode(t testing.TB, images []*raster.Image, compression raster.Compression) []byte {
	t.Helper()
	var file bytes.Buffer
	if err := format.Encode(&file, images, "MIFF", &format.EncodeOptions{Compression: compression}); err != nil {
		t.Fatal(err)
	}
	return file.Bytes()
}

// TestStreamReference makes sure that the C program can read the compressed streams. Their bytes are not the same as in its own files.
func TestStreamReference(t *testing.T) {
	magick := reftest.Find(t)
	each(t, magick, func(t *testing.T, data []byte) {
		images, err := format.Decode(data, "MIFF", nil)
		if err != nil {
			t.Fatal(err)
		}
		// Without a compression, the bytes are the same as those of the C program.
		plain := magick.Read(t, encode(t, images, raster.CompressionNone), "MIFF")
		for _, c := range []raster.Compression{raster.CompressionZip, raster.CompressionLZW} {
			file := encode(t, images, c)
			back, err := format.Decode(file, "", nil)
			if err != nil {
				t.Fatal(err)
			}
			want := magick.Read(t, file, "MIFF")
			reftest.Same(t, back, want, 0)
			for i := range want {
				if fmt.Sprint(want[i]) != fmt.Sprint(plain[i]) {
					t.Errorf("image %d with the compression %v is different", i, c)
				}
			}
		}
	})
}

// TestDecodeDamaged makes sure that the reader and the C program give an error.
func TestDecodeDamaged(t *testing.T) {
	palette := "class=PseudoClass colors=3"
	for name, data := range map[string]string{
		"only id": "id=ImageMagick", "no end": "id=ImageMagick columns=4 rows=3\n", "no size": "id=ImageMagick\n:\x1a",
		"no rows": "id=ImageMagick columns=4\n:\x1a", "short": head("") + ramp(35), "two ids": head("id=ImageMagick") + ramp(36),
		"open value": "id=ImageMagick columns=4 rows=3 label={x\n:\x1a" + ramp(36), "depth 0": head("depth=0") + ramp(36),
		"depth 65": head("depth=65") + ramp(400), "class": head("class=Undefined") + ramp(36), "space": head("colorspace=Undefined") + ramp(36),
		"compression": head("compression=Undefined") + ramp(36), "profile": head("profile=icc") + "\xff\x00\x00\x00abc",
		"palette": head(palette) + ramp(8), "colors": head("class=PseudoClass colors=70000") + ramp(9),
		"index": head(palette) + ramp(9) + "\x03" + strings.Repeat("\x00", 11), "runs": head("compression=RLE") + "\x01\x02\x03\x04",
		"runs 64": head("compression=RLE depth=64") + ramp(400), "float runs": head("compression=RLE depth=32 quantum:format=floating-point") + ramp(400),
		"zip": head("compression=Zip") + ramp(100), "zip length": head("compression=Zip") + "\x00\x00\x00\x00", "bzip": head("compression=BZip") + "\x00\x00\x00\x04BZh9",
		"second image": head("") + ramp(36) + head("") + ramp(35),
	} {
		if _, err := format.Decode([]byte(data), "MIFF", nil); !errors.Is(err, format.ErrCorrupt) {
			t.Errorf("%s: the error is %v", name, err)
		}
		t.Run(name, func(t *testing.T) {
			if _, err := reftest.Find(t).Try([]byte(data), "MIFF:-", "null:"); err == nil {
				t.Error("the C program gives no error")
			}
		})
	}
}

// TestUnsupported makes sure that the errors tell which files the port does not support.
func TestUnsupported(t *testing.T) {
	for _, more := range []string{"compression=LZMA", "number-meta-channels=2", "class=PseudoClass colorspace=CMYK", "class=PseudoClass depth=64",
		"class=PseudoClass colors=70000"} {
		if _, err := format.Decode([]byte(head(more)+ramp(300000)), "", nil); !errors.Is(err, format.ErrUnsupported) {
			t.Errorf("%s: the error is %v", more, err)
		}
	}
	images := []*raster.Image{reftest.Noise(t, 4, 3, raster.SRGB)}
	o := &format.EncodeOptions{Compression: raster.CompressionBZip}
	if err := format.Encode(io.Discard, images, "MIFF", o); !errors.Is(err, format.ErrUnsupported) {
		t.Errorf("BZip: the error is %v", err)
	}
}

// FuzzDecode makes sure that no file stops the program, and that the writer accepts each image from the reader.
func FuzzDecode(f *testing.F) {
	for _, data := range written {
		f.Add([]byte(data))
	}
	images := []*raster.Image{reftest.Noise(f, 5, 4, raster.SRGB, raster.Alpha)}
	f.Add(encode(f, images, raster.CompressionZip))
	f.Fuzz(func(t *testing.T, data []byte) {
		images, err := format.Decode(data, "MIFF", &format.DecodeOptions{Limits: &format.Limits{Memory: 1 << 20}})
		if err != nil {
			return
		}
		for _, c := range []raster.Compression{raster.CompressionNone, raster.CompressionRLE, raster.CompressionZip} {
			if _, err := format.Decode(encode(t, images, c), "MIFF", nil); err != nil {
				t.Errorf("the compression %v: %v", c, err)
			}
		}
	})
}

// speeds are the images for the benchmarks.
var speeds = []struct {
	name        string
	depth       int
	compression raster.Compression
}{
	{"8 bits", 8, raster.CompressionNone}, {"16 bits", 16, raster.CompressionNone}, {"RLE", 8, raster.CompressionRLE},
	{"Zip", 8, raster.CompressionZip},
}

// gradient returns an image with two million pixels. The colors change slowly.
func gradient(b *testing.B, depth int) []*raster.Image {
	b.Helper()
	m, err := raster.New(1920, 1080, raster.SRGB)
	if err != nil {
		b.Fatal(err)
	}
	m.Depth = depth
	for i := range m.Pix {
		m.Pix[i] = raster.From8(uint8(i / 60 * (i%3 + 1)))
	}
	return []*raster.Image{m}
}

// BenchmarkDecode measures the reader.
func BenchmarkDecode(b *testing.B) {
	for _, test := range speeds {
		b.Run(test.name, func(b *testing.B) {
			file := encode(b, gradient(b, test.depth), test.compression)
			for b.Loop() {
				if _, err := format.Decode(file, "", nil); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// BenchmarkEncode measures the writer.
func BenchmarkEncode(b *testing.B) {
	for _, test := range speeds {
		b.Run(test.name, func(b *testing.B) {
			images := gradient(b, test.depth)
			for b.Loop() {
				encode(b, images, test.compression)
			}
		})
	}
}

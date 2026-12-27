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

package pnm_test

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/pnm"
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
)

// file is a test file.
type file struct {
	name string
	data []byte
}

// binaryFile returns a file with a header and random samples.
//
// Parameters:
//   - header: the text before the samples.
//   - count: the number of samples.
//   - limit: the integer for full intensity. It selects the size of a sample. Some samples are higher than it.
func binaryFile(header string, count int, limit uint64) []byte {
	r := rand.New(rand.NewPCG(1, limit))
	data := []byte(header)
	for range count {
		switch v := r.Uint64N(limit + 1 + limit/50); {
		case limit < 256:
			data = append(data, byte(min(v, 255)))
		case limit < 65536:
			data = binary.BigEndian.AppendUint16(data, uint16(min(v, 65535)))
		default:
			data = binary.BigEndian.AppendUint32(data, uint32(min(v, math.MaxUint32)))
		}
	}
	return data
}

// floatFile returns a file with floating-point samples, which include values outside of the usual range.
//
// Parameters:
//   - header: the text before the samples.
//   - count: the number of samples.
//   - half: selects samples with 16 bits.
//   - order: the order of the bytes.
func floatFile(header string, count int, half bool, order binary.AppendByteOrder) []byte {
	r := rand.New(rand.NewPCG(2, 2))
	data := []byte(header)
	for range count {
		if half {
			v := uint16(r.Uint32())
			if v&0x7c00 == 0x7c00 { // Infinity and NaN have no exact comparison.
				v &^= 0x4000
			}
			data = order.AppendUint16(data, v)
		} else {
			data = order.AppendUint32(data, math.Float32bits(1.5*r.Float32()-0.25))
		}
	}
	return data
}

// files returns files for each variant and for many values of the highest sample.
func files() []file {
	list := []file{
		{"P1", []byte("P1\n# one\n5 2\n1 0 1 1 0\n01 0 1 1")},
		{"P1 end in last pixel", []byte("P1 2 1 1 ")},
		{"P2", []byte("P2\n3 2 # two\n# three\n15\n0 1 2 13 14 15\n")},
		{"P2 too large", []byte("P2 2 1 100 101 99999999999\n")},
		{"P3 gray", []byte("P3 2 1 255 1 1 1 255 255 255\n")},
		{"P3 black and white", []byte("P3 2 1 255 0 0 0 255 255 255\n")},
		{"P3 several", []byte("P3 1 1 7 1 2 3 text\nP3 1 1 255 9 8 7\nP2 1 1 9 4")},
		{"P4", []byte("P4\n11 2\n\xa5\x5f\x0f\x80")},
		{"P5 several", []byte("P5 2 1 255\n\x01\x02P5\n1 1 65535\n\x01\x02")},
		{"P6 gray", []byte("P6 1 1 255\n\x07\x07\x07")},
		{"P7 no type", []byte("P7\nWIDTH 1\nHEIGHT 1\nDEPTH 4\nMAXVAL 255\nENDHDR\n\x01\x02\x03\x04")},
		{"P7 comment", []byte("P7\n#a\n#b\nWIDTH 1\nHEIGHT 1\nDEPTH 2\nMAXVAL 255\nTUPLTYPE grayscale_alpha\nENDHDR\n\x01\x02")},
	}
	for _, limit := range []uint64{1, 3, 5, 100, 127, 200, 255, 256, 1000, 1023, 4095, 65534, 65535, 65536, 1 << 24, math.MaxUint32 - 1, math.MaxUint32} {
		list = append(list,
			file{fmt.Sprintf("P5 %d", limit), binaryFile(fmt.Sprintf("P5\n7 5\n%d\n", limit), 7*5, limit)},
			file{fmt.Sprintf("P6 %d", limit), binaryFile(fmt.Sprintf("P6\n7 5\n%d\n", limit), 7*5*3, limit)})
		for _, tuple := range []struct {
			name  string
			depth int
		}{{"GRAYSCALE", 1}, {"BLACKANDWHITE_ALPHA", 2}, {"RGB", 3}, {"RGB_ALPHA", 4}, {"CMYK", 4}, {"CMYK_ALPHA", 5}} {
			header := fmt.Sprintf("P7\nWIDTH 7\nHEIGHT 5\nDEPTH %d\nMAXVAL %d\nTUPLTYPE %s\nENDHDR\n", tuple.depth, limit, tuple.name)
			list = append(list, file{fmt.Sprintf("P7 %s %d", tuple.name, limit), binaryFile(header, 7*5*tuple.depth, limit)})
		}
	}
	for _, order := range []struct {
		scale string
		order binary.AppendByteOrder
	}{{"1.0", binary.BigEndian}, {"-1.0", binary.LittleEndian}, {"-0.3", binary.LittleEndian}} {
		list = append(list,
			file{"PF " + order.scale, floatFile("PF\n7 5\n"+order.scale+"\n", 7*5*3, false, order.order)},
			file{"PF4 " + order.scale, floatFile("PF4\n7 5\n"+order.scale+"\n", 7*5*4, false, order.order)},
			file{"Pf " + order.scale, floatFile("Pf\n7 5\n"+order.scale+"\n", 7*5, false, order.order)},
			file{"PH " + order.scale, floatFile("PH\n7 5\n"+order.scale+"\n", 7*5*3, true, order.order)},
			file{"Ph " + order.scale, floatFile("Ph\n7 5\n"+order.scale+"\n", 7*5, true, order.order)})
	}
	return list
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
			reftest.Same(t, got, magick.Read(t, f.data, "PNM"), 0)
		})
	}
}

// TestEncodeReference compares the bytes of the writer with the C program, for all names and with and without text variants.
func TestEncodeReference(t *testing.T) {
	magick := reftest.Find(t)
	for _, f := range files() {
		t.Run(f.name, func(t *testing.T) {
			t.Parallel()
			images, err := format.Decode(f.data, "", nil)
			if err != nil {
				t.Fatal(err)
			}
			for _, name := range []string{"PAM", "PBM", "PFM", "PGM", "PHM", "PNM", "PPM"} {
				for _, text := range []bool{false, true} {
					var options format.EncodeOptions
					if text {
						options.Compression = raster.CompressionNone
					}
					var got bytes.Buffer
					err := format.Encode(&got, images, name, &options)
					if errors.Is(err, format.ErrUnsupported) {
						continue
					}
					if err != nil {
						t.Fatal(err)
					}
					args := []string{"PNM:-", name + ":-"}
					if text {
						args = []string{"PNM:-", "-compress", "none", name + ":-"}
					}
					if want := magick.Run(t, f.data, args...); !bytes.Equal(got.Bytes(), want) {
						t.Errorf("%s, text %v:\n%.120q\nthe C program has\n%.120q", name, text, got.Bytes(), want)
					}
				}
			}
		})
	}
}

// damaged returns files that a reader must refuse.
func damaged() []file {
	return []file{
		{"empty header", []byte("P6")},
		{"no size", []byte("P6\n0 1 255\n")},
		{"no highest sample", []byte("P5 1 1 0\n\x00")},
		{"large size", []byte("P6 2147483647 2147483647 255\n000")},
		{"short", []byte("P6 2 2 255\n0000")},
		{"short bits", []byte("P4 9 2\n000")},
		{"short text", []byte("P2 3 1 255\n1 2")},
		{"wrong number of samples", []byte("P7\nWIDTH 1\nHEIGHT 1\nDEPTH 3\nMAXVAL 255\nTUPLTYPE GRAYSCALE\nENDHDR\n000")},
		{"no end of header", []byte("P7\nWIDTH 1\nHEIGHT 1\nDEPTH 1\nMAXVAL 255\n")},
		{"scale", []byte("Pf 1 1 0\n0000")},
		{"second image", []byte("P5 1 1 255\n0P6")},
	}
}

// TestDecodeDamaged makes sure that the reader gives an error, and that the C program does the same.
func TestDecodeDamaged(t *testing.T) {
	for _, f := range damaged() {
		if _, err := format.Decode(f.data, "PNM", nil); !errors.Is(err, format.ErrCorrupt) {
			t.Errorf("%s: the error is %v", f.name, err)
		}
	}
	magick := reftest.Find(t)
	for _, f := range damaged() {
		if output, err := magick.Try(f.data, "PNM:-", "PAM:-"); err == nil {
			t.Errorf("%s: the C program gives no error and %.60q", f.name, output)
		}
	}
}

// TestLimits makes sure that the reader obeys the limits, for one image and for all images of a file.
func TestLimits(t *testing.T) {
	one := []byte("P5 4 1 255\n0123")
	for name, test := range map[string]struct {
		data   []byte
		limits format.Limits
		want   error
	}{
		"width":      {one, format.Limits{Width: 3}, format.ErrLimit},
		"height":     {one, format.Limits{Height: 1}, nil},
		"memory":     {one, format.Limits{Memory: 15}, format.ErrLimit},
		"two images": {append(one, one...), format.Limits{Memory: 31}, format.ErrLimit},
		"sufficient": {append(one, one...), format.Limits{Memory: 32}, nil},
	} {
		if _, err := format.Decode(test.data, "", &format.DecodeOptions{Limits: &test.limits}); !errors.Is(err, test.want) {
			t.Errorf("%s: the error is %v", name, err)
		}
	}
}

// FuzzDecode makes sure that no file stops the program, and that the reader accepts all files of the writer.
func FuzzDecode(f *testing.F) {
	for _, file := range append(files(), damaged()...) {
		f.Add(file.data)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		images, err := format.Decode(data, "PNM", &format.DecodeOptions{Limits: &format.Limits{Memory: 1 << 20}})
		if err != nil {
			return
		}
		var b bytes.Buffer
		if err := format.Encode(&b, images, "PAM", nil); err != nil {
			t.Fatal(err)
		}
		again, err := format.Decode(b.Bytes(), "PAM", nil)
		if err != nil || len(again) != len(images) {
			t.Fatalf("%d images, then %d and the error %v", len(images), len(again), err)
		}
	})
}

// BenchmarkDecode measures the reader for a photo with two million pixels.
func BenchmarkDecode(b *testing.B) {
	for _, limit := range []uint64{255, 65535, 1023} {
		data := binaryFile(fmt.Sprintf("P6\n1920 1080\n%d\n", limit), 1920*1080*3, limit)
		b.Run(fmt.Sprint(limit), func(b *testing.B) {
			b.SetBytes(int64(len(data)))
			for b.Loop() {
				if _, err := format.Decode(data, "", nil); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// BenchmarkEncode measures the writer for a photo with two million pixels.
func BenchmarkEncode(b *testing.B) {
	for _, limit := range []uint64{255, 65535, 1023} {
		images, err := format.Decode(binaryFile(fmt.Sprintf("P6\n1920 1080\n%d\n", limit), 1920*1080*3, limit), "", nil)
		if err != nil {
			b.Fatal(err)
		}
		for _, name := range []string{"PPM", "PGM"} {
			b.Run(fmt.Sprintf("%s %d", name, limit), func(b *testing.B) {
				b.SetBytes(int64(len(images[0].Pix)) * int64(raster.Layout{Depth: images[0].Depth}.Size()))
				for b.Loop() {
					if err := format.Encode(io.Discard, images, name, nil); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}

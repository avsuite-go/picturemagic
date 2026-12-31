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

package ipl_test

import (
	"bytes"
	"encoding/binary"
	"slices"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/ipl"
	_ "github.com/avsuite-go/picturemagic/format/pnm"
	"github.com/avsuite-go/picturemagic/internal/formattest"
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
)

// file makes a file.
//
// Parameters:
//   - order: the order of the bytes.
//   - numbers: the width, the height, the number of colors, the positions of the focus, the points in time and the type.
//   - data: the samples.
func file(order binary.AppendByteOrder, data []byte, numbers ...uint32) []byte {
	mark := "iiii"
	if order == binary.AppendByteOrder(binary.BigEndian) {
		mark = "mmmm"
	}
	b := append(order.AppendUint32([]byte(mark), 4), "100fdata"...)
	b = order.AppendUint32(b, uint32(28+len(data)))
	for _, v := range numbers {
		b = order.AppendUint32(b, v)
	}
	return append(append(b, data...), "fini\x00\x00\x00\x00"...)
}

// suite has the files for the tests.
var suite = formattest.Suite{
	Files: []formattest.File{
		{Name: "colors", Format: "IPL", Data: file(binary.LittleEndian, formattest.Random(105), 7, 5, 3, 1, 1, 5)},
		{Name: "signed", Format: "IPL", Data: file(binary.BigEndian, formattest.Random(210), 7, 5, 3, 1, 1, 1)},
		{Name: "16 bits", Format: "IPL", Data: file(binary.LittleEndian, formattest.Random(210), 7, 5, 3, 1, 1, 6)},
		{Name: "32 bits", Format: "IPL", Data: file(binary.BigEndian, formattest.Random(420), 7, 5, 3, 1, 1, 3)},
		{Name: "unknown type", Format: "IPL", Data: file(binary.BigEndian, formattest.Random(210), 7, 5, 3, 1, 1, 7)},
		{Name: "series", Format: "IPL", Data: file(binary.LittleEndian, formattest.Random(6*105), 7, 5, 3, 2, 3, 0)},
	},
	Damaged: []formattest.File{
		{Name: "empty", Format: "IPL"},
		{Name: "mark", Format: "IPL", Data: bytes.Repeat([]byte("m"), 80)},
		{Name: "width", Format: "IPL", Data: file(binary.LittleEndian, make([]byte, 80), 0, 5, 1, 1, 1, 0)},
		{Name: "large", Format: "IPL", Data: file(binary.LittleEndian, make([]byte, 80), 1<<31, 1<<31, 3, 1<<31, 1<<31, 10)},
		{Name: "short", Format: "IPL", Data: file(binary.LittleEndian, make([]byte, 20), 7, 5, 1, 1, 1, 0)},
	},
	Multiple: true,
}

// TestDecode compares the reader with the C program.
func TestDecode(t *testing.T) { suite.Decode(t) }

// TestGray compares the samples of a gray image with the C program. In the other images of the file, the C program has only red.
func TestGray(t *testing.T) {
	program := reftest.Find(t)
	data := file(binary.LittleEndian, formattest.Random(6*70), 7, 5, 1, 2, 3, 2)
	images, err := format.Decode(data, "IPL", nil)
	if err != nil {
		t.Fatal(err)
	}
	want := program.Read(t, data, "IPL")
	if len(images) != len(want) {
		t.Fatalf("there are %d images and not %d", len(images), len(want))
	}
	reftest.SamePixels(t, images[0], want[0], 0)
}

// TestEncode compares the writer with the C program. The writer of ImageMagick is correct only for one image with 8 bits.
func TestEncode(t *testing.T) {
	program := reftest.Find(t)
	m := reftest.Noise(t, 9, 7, raster.SRGB)
	m.Depth = 8
	var input bytes.Buffer
	if err := format.Encode(&input, []*raster.Image{m}, "PPM", nil); err != nil {
		t.Fatal(err)
	}
	want := program.Run(t, input.Bytes(), "ppm:-", "ipl:-")
	var got bytes.Buffer
	if err := format.Encode(&got, []*raster.Image{m}, "IPL", nil); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got.Bytes(), want) {
		t.Errorf("the file is\n%x and not\n%x", got.Bytes()[:60], want[:60])
	}
}

// TestDamaged makes sure that the reader refuses damaged files.
func TestDamaged(t *testing.T) { suite.Refuse(t) }

// TestTypes writes all types of samples and reads them again.
func TestTypes(t *testing.T) {
	m := reftest.Noise(t, 9, 7, raster.SRGB)
	for _, test := range []struct {
		depth         int
		kind, endian  string
		want, maximum float64
	}{{1, "", "MSB", 8, 129}, {8, "", "LSB", 8, 129}, {12, "", "LSB", 16, 0.51}, {32, "", "MSB", 32, 0.01}, {16, "floating-point", "LSB", 32, 0.01},
		{64, "floating-point", "MSB", 64, 0}} {
		m.Depth = test.depth
		var o format.EncodeOptions
		o.Defines.Set("quantum:format", test.kind)
		o.Defines.Set("endian", test.endian)
		var out bytes.Buffer
		if err := format.Encode(&out, []*raster.Image{m, m}, "IPL", &o); err != nil {
			t.Fatal(err)
		}
		images, err := format.Decode(out.Bytes(), "", nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(images) != 2 || float64(images[1].Depth) != test.want {
			t.Fatalf("depth %d: %d images with the depth %d", test.depth, len(images), images[0].Depth)
		}
		for i, v := range images[1].Pix {
			if d := float64(v - m.Pix[i]); max(d, -d) > test.maximum {
				t.Fatalf("depth %d: sample %d is %v and not %v", test.depth, i, v, m.Pix[i])
			}
		}
	}
	small := reftest.Noise(t, 9, 6, raster.SRGB)
	if err := format.Encode(&bytes.Buffer{}, slices.Concat([]*raster.Image{m}, []*raster.Image{small}), "IPL", nil); err == nil {
		t.Error("images with different sizes give no error")
	}
}

// FuzzDecode makes sure that no file stops the program.
func FuzzDecode(f *testing.F) { suite.Fuzz(f) }

// BenchmarkDecode measures the reader.
func BenchmarkDecode(b *testing.B) { suite.BenchmarkDecode(b) }

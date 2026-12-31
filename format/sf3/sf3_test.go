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

package sf3_test

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"slices"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/sf3"
	"github.com/avsuite-go/picturemagic/internal/formattest"
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
)

// file makes a file with random samples.
//
// Parameters:
//   - width, height, count: the size and the number of the images.
//   - order, kind: the numbers for the components and for the type of the samples.
//   - missing: the number of bytes that the file does not have.
func file(width, height, count uint32, order, kind byte, missing int) []byte {
	b := []byte("\x81SF3\x00\xe0\xd0\r\n\n\x03\x01\x02\x03\x04\x00")
	for _, v := range []uint32{width, height, count} {
		b = binary.LittleEndian.AppendUint32(b, v)
	}
	size := int(width*height*count) * int(order&15) * int(kind&15)
	return append(append(b, order, kind), formattest.Random(max(size-missing, 0))...)
}

// suite has the files for the tests.
var suite = formattest.Suite{
	Files: func() (files []formattest.File) {
		add := func(order, kind byte, count uint32) {
			files = append(files, formattest.File{Name: fmt.Sprintf("%x %x %d", order, kind, count), Format: "SF3", Data: file(7, 5, count, order, kind, 0)})
		}
		for _, order := range []byte{0x01, 0x02, 0x12, 0x03, 0x13, 0x04, 0x14, 0x24, 0x34, 0x44, 0x54} {
			add(order, 0x11, 1)
		}
		for _, kind := range []byte{0x01, 0x02, 0x12, 0x14, 0x18} {
			add(0x03, kind, 2)
		}
		return files
	}(),
	Damaged: []formattest.File{
		{Name: "empty", Format: "SF3"},
		{Name: "signature", Format: "SF3", Data: make([]byte, 100)},
		{Name: "width", Format: "SF3", Data: file(0, 5, 1, 1, 0x11, -50)},
		{Name: "count", Format: "SF3", Data: file(7, 5, 0, 1, 0x11, -50)},
		{Name: "order", Format: "SF3", Data: file(7, 5, 1, 0x22, 0x11, 0)},
		{Name: "kind", Format: "SF3", Data: file(7, 5, 1, 3, 0x21, -50)},
		{Name: "short", Format: "SF3", Data: file(7, 5, 1, 3, 0x11, 50)},
	},
	Tolerated: []formattest.File{{Name: "one missing image", Format: "SF3", Data: file(7, 5, 3, 3, 0x11, 50)}},
	Writers:   []string{"SF3"},
	Options:   []format.EncodeOptions{{}, formattest.Settings(0, "quantum:format", "signed")},
	Multiple:  true,
}

// TestDecode compares the reader with the C program.
func TestDecode(t *testing.T) { suite.Decode(t) }

// TestEncode compares the writer with the C program.
func TestEncode(t *testing.T) { suite.Encode(t) }

// TestDamaged makes sure that the reader refuses damaged files.
func TestDamaged(t *testing.T) { suite.Refuse(t) }

// TestFloat writes floating-point samples and reads them again.
func TestFloat(t *testing.T) {
	m := reftest.Noise(t, 9, 7, raster.CMYK)
	for depth, maximum := range map[int]float32{16: 32, 32: 0.01, 64: 0} {
		m.Depth = depth
		o := formattest.Settings(0, "quantum:format", "floating-point")
		var out bytes.Buffer
		if err := format.Encode(&out, []*raster.Image{m, m}, "SF3", &o); err != nil {
			t.Fatal(err)
		}
		images, err := format.Decode(out.Bytes(), "", nil)
		if err != nil || len(images) != 2 || images[1].Depth != depth {
			t.Fatalf("depth %d: %d images and %v", depth, len(images), err)
		}
		for i, v := range images[1].Pix {
			if d := v - m.Pix[i]; max(d, -d) > maximum {
				t.Fatalf("depth %d: sample %d is %v and not %v", depth, i, v, m.Pix[i])
			}
		}
	}
}

// TestDifferent makes sure that the writer refuses images that cannot be in the same file.
func TestDifferent(t *testing.T) {
	m := reftest.Noise(t, 9, 7, raster.SRGB)
	for _, other := range []*raster.Image{reftest.Noise(t, 9, 6, raster.SRGB), reftest.Noise(t, 9, 7, raster.GRAY)} {
		if err := format.Encode(&bytes.Buffer{}, slices.Concat([]*raster.Image{m}, []*raster.Image{other}), "SF3", nil); err == nil {
			t.Error("different images give no error")
		}
	}
}

// FuzzDecode makes sure that no file stops the program.
func FuzzDecode(f *testing.F) { suite.Fuzz(f) }

// BenchmarkDecode measures the reader.
func BenchmarkDecode(b *testing.B) { suite.BenchmarkDecode(b) }

// BenchmarkEncode measures the writer.
func BenchmarkEncode(b *testing.B) { suite.BenchmarkEncode(b) }

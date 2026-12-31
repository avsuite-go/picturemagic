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

package pgx_test

import (
	"bytes"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/pgx" // The format to test.
	"github.com/avsuite-go/picturemagic/internal/formattest"
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
)

// suite has the files that the C program reads correctly.
var suite = formattest.Suite{
	Files: []formattest.File{
		{Name: "8 bits", Format: "PGX", Data: slices.Concat([]byte("PG ML + 8 3 2\n"), formattest.Random(6))},
		{Name: "no sign", Format: "PGX", Data: slices.Concat([]byte("PG\tML 8 3\t2\n"), formattest.Random(6))},
		{Name: "16 bits", Format: "PGX", Data: slices.Concat([]byte("PG ML +16 3 2\n"), formattest.Random(12))},
	},
	Damaged: []formattest.File{
		{Name: "empty", Format: "PGX"},
		{Name: "no width", Format: "PGX", Data: []byte("PG ML + 8 0 2\nabcdef")},
		{Name: "no bits", Format: "PGX", Data: []byte("PG ML + 0 3 2\nabcdef")},
		{Name: "large", Format: "PGX", Data: []byte("PG ML + 8 99999999 99999999\nabcdef")},
	},
	Tolerated: []formattest.File{
		{Name: "no order", Format: "PGX", Data: []byte("PG + 8 3 2\nabcdef")},
	},
}

// TestDecode compares the reader with the C program.
func TestDecode(t *testing.T) { suite.Decode(t) }

// TestDamaged makes sure that the reader refuses damaged files.
func TestDamaged(t *testing.T) { suite.Refuse(t) }

// TestSamples reads files that the C program reads incorrectly: with signed samples, and with other numbers of bits.
func TestSamples(t *testing.T) {
	for file, want := range map[string][]float32{
		"PG LM + 16 2 1\n\x34\x12\xff\xff":                 {0x1234, raster.Max},
		"PG ML - 8 3 1\n\x80\x00\x7f":                      {0, 128 * 257, raster.Max},
		"PG ML - 12 2 1\n\xf8\x00\x07\xff":                 {0, raster.Max},
		"PG ML + 12 2 1\n\x0f\xff\x00\x00":                 {raster.Max, 0},
		"PG ML + 1 3 1\n\x01\x00\x01":                      {raster.Max, 0, raster.Max},
		"PG ML + 32 1 1\n\xff\xff\xff\xff":                 {raster.Max},
		"PG LM - 24 2 1\n\x00\x00\x80\xff\xff\x7f":         {0, raster.Max},
		"PG ML + 8 2 1\n\x00\xff" + strings.Repeat("x", 9): {0, raster.Max},
	} {
		images, err := format.Decode([]byte(file), "", nil)
		if err != nil {
			t.Errorf("%q: %v", file, err)
		} else if !slices.Equal(images[0].Pix, want) {
			t.Errorf("%q: the samples are %v and not %v", file, images[0].Pix, want)
		}
	}
	if _, err := format.Decode([]byte("PG ML + 40 1 1\nabcde"), "PGX", nil); !errors.Is(err, format.ErrUnsupported) {
		t.Errorf("the error for 40 bits is %v", err)
	}
}

// TestEncode compares the files with the C program. The width is an even number, because the C program adds a byte to rows with an odd
// number of bytes, and then no program can read the file.
func TestEncode(t *testing.T) {
	magick := reftest.Find(t)
	for name, m := range reftest.Kinds(t, 12, 5) {
		for _, depth := range []int{8, 16} {
			if depth == 8 && !m.Space.IsGray() {
				continue // The option of the C program changes the colors to 8 bits before it calculates the gray values.
			}
			m := m.Clone()
			m.Depth = depth
			var got bytes.Buffer
			if err := format.Encode(&got, []*raster.Image{m}, "PGX", nil); err != nil {
				t.Fatal(err)
			}
			want, err := magick.TryEncode(m, "PGX", "-depth", strconv.Itoa(depth))
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got.Bytes(), want) {
				t.Errorf("%s, %d bits: the file is %.60q and not %.60q", name, depth, got.Bytes(), want)
			}
		}
	}
}

// FuzzDecode makes sure that no file stops the program.
func FuzzDecode(f *testing.F) { suite.Fuzz(f) }

// BenchmarkEncode measures the writer.
func BenchmarkEncode(b *testing.B) {
	m := reftest.Noise(b, 1920, 1080, raster.GRAY)
	m.Depth = 8
	for b.Loop() {
		if err := format.Encode(&bytes.Buffer{}, []*raster.Image{m}, "PGX", nil); err != nil {
			b.Fatal(err)
		}
	}
}

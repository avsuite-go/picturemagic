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

package palm_test

import (
	"encoding/binary"
	"slices"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/palm"
	"github.com/avsuite-go/picturemagic/internal/formattest"
	"github.com/avsuite-go/picturemagic/raster"
)

var random = formattest.Random

// file returns a file with 9×3 pixels.
//
// Parameters:
//   - bits: the number of bits of a pixel.
//   - flags: the bits for special functions.
//   - transparent, method: the number of the transparent color and the compression.
//   - parts: the bytes after the header. If there are no parts, the function makes the pixels.
func file(name string, bits byte, flags uint16, transparent, method byte, parts ...[]byte) formattest.File {
	stride := (9*int(bits) + 15) / 16 * 2
	b := []byte{0, 9, 0, 3, 0, byte(stride), byte(flags >> 8), byte(flags), bits, 1, 0, 0, transparent, method, 0, 0}
	if len(parts) == 0 {
		parts = [][]byte{random(3 * stride)}
	}
	return formattest.File{Name: name, Format: "PALM", Data: append(b, slices.Concat(parts...)...)}
}

// change returns a copy of a file with one different byte.
func change(f formattest.File, name string, position int, value byte) formattest.File {
	f.Name, f.Data = name, slices.Clone(f.Data)
	f.Data[position] = value
	return f
}

// pair returns a file with two images.
func pair(first, second formattest.File) formattest.File {
	data := slices.Clone(first.Data)
	for len(data)%4 != 0 {
		data = append(data, 0)
	}
	binary.BigEndian.PutUint16(data[10:], uint16(len(data)/4))
	return formattest.File{Name: "pair", Format: "PALM", Data: append(data, second.Data...)}
}

var (
	runs    = []byte{0, 0, 12, 7, 5, 9, 5, 1, 0, 4, 200, 2} // A run stops at the end of a row.
	rows    = slices.Concat([]byte{0, 0, 0xff}, random(8), []byte{0xc0, 1, 2, 0x81, 5, 6, 0x40, 9, 0x00, 0x80, 7})
	palette = append([]byte{0, 200}, random(800)...)
	color   = []byte{5, 6, 5, 0, 0, 3, 40, 5} // The bytes before the pixels with 16 bits.
	small   = file("8 bits", 8, 0, 0, 255)
	pixels  = []byte{0x18, 0x0d, 0x1a, 0x05, 0x1d, 0x05} // The second and third pixels are transparent with the bytes of color.
)

// suite has the files for the tests.
var suite = formattest.Suite{
	Multiple: true,
	Files: []formattest.File{
		file("1 bit", 1, 0, 0, 255), file("2 bits", 2, 0, 0, 255), file("4 bits", 4, 0, 0, 255), small,
		file("palette", 8, 0x4000, 0, 255, palette, random(30)), file("16 bits", 16, 0x0400, 0, 255, color, random(54)),
		file("transparent", 4, 0x2000, 3, 255), file("transparent, 8 bits", 8, 0x2000, random(30)[4], 255),
		file("transparent, 16 bits", 16, 0x2400, 0, 255, color, pixels, random(48)),
		file("transparent, 1 bit", 1, 0x2000, 1, 255),
		file("runs", 8, 0x8000, 0, 1, runs), file("rows", 8, 0x8000, 0, 0, rows),
		file("runs, 16 bits", 16, 0x8400, 0, 1, color, runs, []byte{255, 1, 255, 2, 255, 3}),
		pair(small, file("", 1, 0, 0, 255)), pair(file("", 16, 0, 0, 255, color, random(54)), small),
	},
	Damaged: []formattest.File{
		{Name: "empty", Format: "PALM"},
		change(small, "bits", 8, 3), change(small, "version", 9, 3), change(small, "compression", 13, 2), change(small, "no width", 1, 0),
		change(small, "no compression", 6, 0x80), change(small, "stride", 5, 8), change(small, "position", 11, 40),
		file("large palette", 8, 0x4000, 0, 255, []byte{1, 1}, random(2000)),
	},
	Tolerated: []formattest.File{
		file("short", 8, 0, 0, 255, random(29)), file("short runs", 8, 0x8000, 0, 1, runs[:6]), file("short rows", 8, 0x8000, 0, 0, rows[:12]),
		file("transparent color", 2, 0x2000, 4, 255),
	},
	Writers: []string{"PALM"},
	Options: []format.EncodeOptions{{}, formattest.Settings(raster.CompressionRLE), formattest.Settings(raster.CompressionFax)},
}

// TestDecode compares the reader with the C program.
func TestDecode(t *testing.T) { suite.Decode(t) }

// TestEncode compares the writer with the C program.
func TestEncode(t *testing.T) { suite.Encode(t) }

// TestDamaged makes sure that the reader refuses damaged files.
func TestDamaged(t *testing.T) { suite.Refuse(t) }

// FuzzDecode makes sure that no file stops the program.
func FuzzDecode(f *testing.F) { suite.Fuzz(f) }

// BenchmarkDecode measures the reader.
func BenchmarkDecode(b *testing.B) { suite.BenchmarkDecode(b) }

// BenchmarkEncode measures the writer.
func BenchmarkEncode(b *testing.B) { suite.BenchmarkEncode(b) }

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

package sun_test

import (
	"encoding/binary"
	"slices"
	"testing"

	_ "github.com/avsuite-go/picturemagic/format/sun"
	"github.com/avsuite-go/picturemagic/internal/formattest"
)

// file returns the bytes of an image.
//
// Parameters:
//   - numbers: the numbers of the header after the mark: width, height, depth, length, type, type and length of the palette.
//   - parts: the palette and the pixels. If the length in the header is 0, it becomes the number of the bytes of the last part.
func file(numbers [7]uint32, parts ...[]byte) formattest.File {
	if numbers[3] == 0 && len(parts) > 0 {
		numbers[3] = uint32(len(parts[len(parts)-1]))
	}
	data := []byte("\x59\xa6\x6a\x95")
	for _, v := range numbers {
		data = binary.BigEndian.AppendUint32(data, v)
	}
	return formattest.File{Format: "RAS", Data: append(data, slices.Concat(parts...)...)}
}

// named returns the file with a name.
func named(name string, f formattest.File) formattest.File { f.Name = name; return f }

var (
	random = formattest.Random
	// numbers8 has color numbers for 5×4 pixels and a palette with 7 colors.
	numbers8 = []byte{0, 1, 2, 3, 4, 0, 5, 6, 0, 1, 2, 9, 3, 4, 5, 6, 0, 0, 1, 2, 3, 4, 5, 0}
	runs     = []byte{0x80, 5, 3, 0x80, 0, 0x80, 1, 6, 1, 2, 0x80, 20, 4}
	plain    = file([7]uint32{5, 4, 8, 0, 1, 1, 21}, random(21), numbers8)
)

// suite has the files for the tests.
var suite = formattest.Suite{
	Multiple: true,
	Files: []formattest.File{
		named("palette", plain),
		named("bits", file([7]uint32{17, 3, 1, 0, 1, 0, 0}, random(12))),
		named("bits and an odd number of bytes", file([7]uint32{7, 3, 1, 0, 1, 0, 0}, random(6))),
		named("bits and a palette", file([7]uint32{7, 3, 1, 0, 1, 1, 6}, random(6), random(6))),
		named("no palette", file([7]uint32{5, 2, 8, 0, 1, 0, 0}, random(12))),
		named("raw palette", file([7]uint32{5, 4, 8, 0, 1, 2, 20}, random(20), numbers8)),
		named("24 bits", file([7]uint32{5, 3, 24, 0, 1, 0, 0}, random(48))),
		named("24 bits, no padding at the end", file([7]uint32{5, 3, 24, 0, 1, 0, 0}, random(45))),
		named("24 bits, red first", file([7]uint32{4, 3, 24, 0, 3, 0, 0}, random(36))),
		named("24 bits and a raw palette", file([7]uint32{4, 3, 24, 0, 3, 2, 9}, random(9), random(36))),
		named("32 bits", file([7]uint32{4, 3, 32, 0, 1, 0, 0}, random(48))),
		named("32 bits, red first", file([7]uint32{4, 3, 32, 0, 3, 0, 0}, random(48))),
		named("runs", file([7]uint32{5, 3, 8, 0, 2, 0, 0}, runs)),
		named("runs with 24 bits", file([7]uint32{2, 3, 24, 0, 2, 0, 0}, runs)),
		{Name: "two images", Format: "SUN", Data: slices.Concat(plain.Data, plain.Data)},
		{Name: "more bytes", Format: "SUN", Data: append(slices.Clone(plain.Data), 1, 2, 3, 4, 5)},
	},
	Damaged: []formattest.File{
		{Name: "empty", Format: "SUN"},
		{Name: "short header", Format: "SUN", Data: plain.Data[:30]},
		{Name: "short", Format: "SUN", Data: plain.Data[:len(plain.Data)-1]},
		named("other start", formattest.File{Format: "RAS", Data: append([]byte("abcd"), plain.Data[4:]...)}),
		named("depth", file([7]uint32{5, 4, 4, 0, 1, 1, 21}, random(21), numbers8)),
		named("type", file([7]uint32{5, 4, 8, 0, 4, 1, 21}, random(21), numbers8)),
		named("type of the palette", file([7]uint32{5, 4, 8, 0, 1, 3, 21}, random(21), numbers8)),
		named("no colors", file([7]uint32{5, 4, 8, 0, 1, 1, 0}, numbers8)),
		named("24 bits and a palette", file([7]uint32{4, 3, 24, 0, 3, 1, 9}, random(9), random(36))),
		named("palette without type", file([7]uint32{5, 4, 8, 0, 1, 0, 21}, random(21), numbers8)),
		named("no height", file([7]uint32{5, 0, 8, 0, 1, 0, 0}, numbers8)),
		named("too many bytes", file([7]uint32{2, 2, 8, 0, 1, 0, 0}, numbers8)),
		named("large", file([7]uint32{1 << 31, 1 << 31, 8, 0, 1, 0, 0}, numbers8)),
		named("short runs", file([7]uint32{50, 4, 8, 0, 2, 0, 0}, runs)),
		named("no pixels", file([7]uint32{5, 4, 8, 0, 1, 0, 0})),
	},
	Tolerated: []formattest.File{named("number of a color", file([7]uint32{5, 4, 8, 0, 1, 1, 15}, random(15), numbers8))},
	Writers:   []string{"SUN", "RAS"},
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

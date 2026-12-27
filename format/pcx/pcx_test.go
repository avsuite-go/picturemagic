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

package pcx_test

import (
	"encoding/binary"
	"slices"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/pcx"
	"github.com/avsuite-go/picturemagic/internal/formattest"
	"github.com/avsuite-go/picturemagic/raster"
)

var random = formattest.Random

// file returns a PCX file with one image.
//
// Parameters:
//   - start: the version, the compression, the number of bits and the number of planes.
//   - width, height, stride: the size and the number of bytes of a row.
//   - parts: the pixels and the palette. If there are no parts, the function makes the pixels.
func file(name string, start [4]byte, width, height, stride int, parts ...[]byte) formattest.File {
	b := []byte{0x0a, start[0], start[1], start[2]}
	for _, v := range []int{3, 4, 3 + width - 1, 4 + height - 1, 300, 150} {
		b = binary.LittleEndian.AppendUint16(b, uint16(v))
	}
	b = append(append(b, random(48)...), 0, start[3])
	b = binary.LittleEndian.AppendUint16(b, uint16(stride))
	b = append(b, make([]byte, 60)...)
	if len(parts) == 0 {
		parts = [][]byte{random(height * stride * int(start[3]))}
	}
	return formattest.File{Name: name, Format: "PCX", Data: append(b, slices.Concat(parts...)...)}
}

// list returns a DCX file with images.
func list(name string, images ...formattest.File) formattest.File {
	b := binary.LittleEndian.AppendUint32(nil, 987654321)
	position := 4 * (len(images) + 2)
	for _, f := range images {
		b = binary.LittleEndian.AppendUint32(b, uint32(position))
		position += len(f.Data)
	}
	b = append(b, 0, 0, 0, 0)
	for _, f := range images {
		b = append(b, f.Data...)
	}
	return formattest.File{Name: name, Format: "DCX", Data: b}
}

// change returns a copy of a file with one different byte.
func change(f formattest.File, name string, position int, value byte) formattest.File {
	f.Name, f.Data = name, slices.Clone(f.Data)
	f.Data[position] = value
	return f
}

var (
	palette = append([]byte{12}, random(768)...)
	// runs has 3 rows with 6 bytes for each of 3 planes. The runs can continue in the next plane.
	runs  = []byte{0xc9, 7, 1, 2, 0xc1, 0xff, 0xc0, 9, 0xff, 33, 0xd0, 44, 1, 2, 3, 0xd2, 5, 0xff, 6}
	small = file("small", [4]byte{5, 0, 8, 1}, 5, 3, 6, random(18), palette)
	bits  = file("bits", [4]byte{5, 0, 1, 1}, 13, 3, 2)
	color = file("color", [4]byte{5, 0, 8, 3}, 5, 3, 6)
)

// suite has the files for the tests.
var suite = formattest.Suite{
	Multiple: true,
	Files: []formattest.File{
		small, bits, color,
		file("alpha", [4]byte{5, 0, 8, 4}, 5, 3, 5),
		file("2 bits", [4]byte{5, 0, 2, 1}, 13, 3, 4),
		file("4 bits", [4]byte{5, 0, 4, 1}, 13, 3, 8),
		file("2 planes", [4]byte{5, 0, 1, 2}, 13, 3, 2),
		file("3 planes", [4]byte{5, 0, 1, 3}, 13, 3, 2),
		file("4 planes", [4]byte{5, 0, 1, 4}, 13, 3, 2),
		file("6 planes", [4]byte{5, 0, 1, 6}, 13, 3, 2, random(36), palette),
		file("2 planes with 2 bits", [4]byte{5, 0, 2, 2}, 13, 3, 4),
		file("version 2, bits", [4]byte{2, 0, 1, 1}, 13, 3, 2),
		file("version 2, 4 planes", [4]byte{2, 0, 1, 4}, 13, 3, 2),
		file("version 2, 2 bits", [4]byte{2, 0, 2, 1}, 13, 3, 4),
		file("version 3, 8 bits", [4]byte{3, 0, 8, 1}, 5, 3, 6),
		file("runs", [4]byte{5, 1, 8, 3}, 5, 3, 6, runs),
		file("runs and a palette", [4]byte{5, 1, 8, 1}, 5, 3, 6, runs[:15], palette),
		list("one image", small),
		list("three images", small, bits, color),
	},
	Damaged: []formattest.File{
		{Name: "empty", Format: "PCX"},
		{Name: "empty", Format: "DCX"},
		change(small, "mark", 0, 11), change(small, "bits", 3, 3), change(small, "no planes", 65, 0), change(small, "7 planes", 65, 7),
		change(small, "2 planes with 8 bits", 65, 2), change(small, "right before left", 8, 2), change(small, "stride", 66, 4),
		change(small, "large", 9, 200),
		file("short", [4]byte{5, 0, 8, 3}, 5, 3, 6, random(53)),
		file("short runs", [4]byte{5, 1, 8, 3}, 5, 3, 6, runs[:6]),
		file("short length of a run", [4]byte{5, 1, 8, 3}, 5, 3, 6, runs[:1]),
		file("short palette", [4]byte{5, 0, 8, 1}, 5, 3, 6, random(18), palette[:768]),
		change(list("list mark", small), "list mark", 0, 0), change(list("", small), "no position", 5, 1),
		change(list("", small), "empty list", 4, 0),
		change(list("", small, small), "wrong position", 8, 9),
	},
	Tolerated: []formattest.File{file("number of a color", [4]byte{2, 0, 8, 1}, 5, 3, 6)},
	Writers:   []string{"PCX", "DCX"},
	Options:   []format.EncodeOptions{{}, formattest.Settings(raster.CompressionNone)},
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

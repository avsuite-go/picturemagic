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

package wpg_test

import (
	"bytes"
	"encoding/binary"
	"slices"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/wpg"
	"github.com/avsuite-go/picturemagic/internal/formattest"
	"github.com/avsuite-go/picturemagic/raster"
)

// numbers makes the bytes of numbers with 16 bits.
//
// Parameters:
//   - values: the numbers.
func numbers(values ...uint16) []byte {
	var out []byte
	for _, v := range values {
		out = binary.LittleEndian.AppendUint16(out, v)
	}
	return out
}

// file makes a file.
//
// Parameters:
//   - version: the level of the format.
//   - records: the records.
func file(version byte, records ...[]byte) []byte {
	return append([]byte("\xffWPC\x10\x00\x00\x00\x01\x16"+string(version)+"\x00\x00\x00\x00\x00"), slices.Concat(records...)...)
}

// record makes a record of level 1. The length has 5 bytes.
//
// Parameters:
//   - kind: the type of the record.
//   - parts: the bytes of the record.
func record(kind byte, parts ...[]byte) []byte {
	data := slices.Concat(parts...)
	return slices.Concat([]byte{kind, 0xff}, numbers(uint16(0x8000|len(data)>>16), uint16(len(data))), data)
}

// record2 makes a record of level 2.
//
// Parameters: refer to record.
func record2(kind byte, parts ...[]byte) []byte {
	data := slices.Concat(parts...)
	return slices.Concat([]byte{1, kind, 0, 0xff}, numbers(uint16(len(data))), data)
}

// literal makes the instruction for bytes without compression.
//
// Parameters:
//   - data: not more than 127 bytes.
func literal(data []byte) []byte { return append([]byte{byte(len(data))}, data...) }

// These are parts of the files. Most pictures have 9×5 pixels.
var (
	size     = numbers(9, 5)
	dots     = numbers(940, 470)
	colors16 = slices.Concat(numbers(0, 16), formattest.Random(16*3))
	some16   = slices.Concat(numbers(3, 14), formattest.Random(11*3))
	some32   = slices.Concat(numbers(3, 14), formattest.Random(11*4))
	more     = record(0x0f, make([]byte, 300)) // ImageMagick refuses pictures with 8 bits in short files.
	place    = numbers(4700, 940, 9400, 1880)
	mixed    = []byte("\x03abc\x84z\x80\x02\x00\x01\x02pq\x83\x15\x7fabcdefghijklmnopqrstuvwxyz" + string(formattest.Random(120)))
	mixed2   = []byte("\x02abc\x7d\x02\x81yz\xfd\x01\x7f\x00\x7d\x01\x7e\xff\x02\x01pq\x7e\xfe\x01\x03wert" + string(make([]byte, 120)))
	turn     = slices.Concat(numbers(0xb8), make([]byte, 10), numbers(0, 0xffff, 0, 1), make([]byte, 40))
)

// suite has the files for the tests.
var suite = formattest.Suite{
	Files: []formattest.File{
		{Name: "1 bit", Format: "WPG", Data: file(1, record(0x0b, size, numbers(1), dots, literal(formattest.Random(10))))},
		{Name: "1 bit and palette", Format: "WPG", Data: file(1, record(0x0e, colors16), record(0x0b, size, numbers(1), dots, literal(formattest.Random(10))))},
		{Name: "2 bits", Format: "WPG", Data: file(1, record(0x0e, colors16), record(0x0b, size, numbers(2), dots, literal(formattest.Random(15))))},
		{Name: "4 bits", Format: "WPG", Data: file(1, record(0x0e, some16), record(0x0b, size, numbers(4, 0, 0), literal(formattest.Random(25))))},
		{Name: "8 bits", Format: "WPG", Data: file(1, record(0x0e, some16), record(0x0b, size, numbers(8), dots, mixed), more)},
		{Name: "24 bits", Format: "WPG", Data: file(1, record(0x0b, size, numbers(24), dots, literal(formattest.Random(127)), literal(formattest.Random(8))))},
		{Name: "flop", Format: "WPG", Data: file(1, record(0x0e, colors16), record(0x14, numbers(0x8000), place, size, numbers(4), dots, literal(formattest.Random(25))))},
		{Name: "flip", Format: "WPG", Data: file(1, record(0x0e, colors16), record(0x14, numbers(0x2000), make([]byte, 8), size, numbers(4), dots, literal(formattest.Random(25))))},
		{Name: "turn", Format: "WPG", Data: file(1, record(0x0e, colors16), record(0x14, numbers(90), make([]byte, 8), size, numbers(4), dots, literal(formattest.Random(25))))},
		{Name: "small turn", Format: "WPG", Data: file(1, record(0x0e, colors16), record(0x14, numbers(30), make([]byte, 8), size, numbers(4), dots, literal(formattest.Random(25))))},
		{Name: "page", Format: "WPG", Data: file(1, record(0x0e, colors16), record(0x14, numbers(0), numbers(9400, 9400, 940, 940), size, numbers(4), dots, literal(formattest.Random(25))))},
		{Name: "two pictures", Format: "WPG", Data: file(1, record(0x0e, colors16), record(0x0b, size, numbers(4), dots, literal(formattest.Random(25))),
			[]byte{0x11, 2, 0, 0}, record(0x0b, size, numbers(1), dots, literal(formattest.Random(10))), []byte{0x10, 0})},

		{Name: "level 2, 1 bit", Format: "WPG", Data: file(2, record2(0x0e, size, []byte{1, 0}, formattest.Random(10)))},
		{Name: "level 2, 2 bits", Format: "WPG", Data: file(2, record2(0x0c, some32), record2(0x0e, size, []byte{2, 0}, formattest.Random(15)))},
		{Name: "level 2, 4 bits", Format: "WPG", Data: file(2, record2(0x0e, size, []byte{3, 0}, formattest.Random(25)))},
		{Name: "level 2, 8 bits", Format: "WPG", Data: file(2, record2(0x0c, some32), record2(0x0e, size, []byte{4, 0}, formattest.Random(45)))},
		{Name: "level 2, 24 bits", Format: "WPG", Data: file(2, record2(0x0e, size, []byte{8, 0}, formattest.Random(135)))},
		{Name: "level 2, compression", Format: "WPG", Data: file(2, record2(0x0e, size, []byte{4, 1}, mixed2))},
		{Name: "level 2, turn", Format: "WPG", Data: file(2, record2(0x1b, turn), record2(0x0e, size, []byte{4, 0}, formattest.Random(45)))},
		{Name: "level 2, long numbers", Format: "WPG", Data: file(2, record2(0x01, make([]byte, 4), []byte{1}), record2(0x1b, turn), record2(0x0e, size, []byte{4, 0}, formattest.Random(45)))},
		{Name: "level 2, unknown pictures", Format: "WPG", Data: file(2, record2(0x0e, size, []byte{5, 0}), record2(0x0e, size, []byte{4, 2}), record2(0x0e, size, []byte{1, 0}, formattest.Random(10)))},
	},
	Damaged: []formattest.File{
		{Name: "empty", Format: "WPG"},
		{Name: "short header", Format: "WPG", Data: file(1)[:12]},
		{Name: "no picture", Format: "WPG", Data: file(1, []byte{0x10, 0})},
		{Name: "text", Format: "WPG", Data: bytes.Replace(file(1, more), []byte{0x16}, []byte{0x0a}, 1)},
		{Name: "record", Format: "WPG", Data: file(1, record(0x0b, size, numbers(1), dots, literal(formattest.Random(10))), []byte{0x0b, 200})},
		{Name: "palette", Format: "WPG", Data: file(1, record(0x0e, numbers(0, 17), formattest.Random(16*3)), more)},
		{Name: "order of the palette", Format: "WPG", Data: file(1, record(0x0e, numbers(17, 0), formattest.Random(16*3)), more)},
		{Name: "bits", Format: "WPG", Data: file(1, record(0x0b, size, numbers(3), dots, literal(formattest.Random(10))))},
		{Name: "width", Format: "WPG", Data: file(1, record(0x0b, numbers(0, 9, 1), dots, literal(formattest.Random(10))))},
		{Name: "large width", Format: "WPG", Data: file(1, record(0x0b, numbers(5000, 9, 1), dots, literal(formattest.Random(10))))},
		{Name: "short pixels", Format: "WPG", Data: file(1, record(0x0b, size, numbers(1), dots, literal(formattest.Random(10))[:8]))},
		{Name: "repeat in a row", Format: "WPG", Data: file(1, record(0x0b, size, numbers(1), dots, []byte("\x01a\x00\x02"), literal(formattest.Random(10))))},
		{Name: "too many rows", Format: "WPG", Data: file(1, record(0x0b, size, numbers(1), dots, []byte("\x02ab\x00\x08"), literal(formattest.Random(10))))},
		{Name: "level 2, short pixels", Format: "WPG", Data: file(2, record2(0x0e, size, []byte{1, 0}, formattest.Random(9)))},
		{Name: "level 2, short compression", Format: "WPG", Data: file(2, record2(0x0e, size, []byte{1, 1}, []byte("\x02abc")))},
		{Name: "level 2, size of a sample", Format: "WPG", Data: file(2, record2(0x0e, size, []byte{1, 1}, []byte("\x7d\x09"), formattest.Random(50)))},
		{Name: "level 2, repeat in a row", Format: "WPG", Data: file(2, record2(0x0e, size, []byte{1, 1}, []byte("\x00a\xfe\x04"), formattest.Random(50)))},
	},
	Writers:  []string{"WPG"},
	Multiple: true,
}

// TestDecode compares the reader with the C program.
func TestDecode(t *testing.T) { suite.Decode(t) }

// TestEncode compares the writer with the C program.
func TestEncode(t *testing.T) { suite.Encode(t) }

// TestDamaged makes sure that the reader refuses damaged files.
func TestDamaged(t *testing.T) { suite.Refuse(t) }

// TestUsualColors reads a picture without a palette. ImageMagick exchanges green and blue in the usual palette.
func TestUsualColors(t *testing.T) {
	images, err := format.Decode(file(1, record(0x0b, numbers(4, 1, 4), dots, literal([]byte{0x12, 0x4f}))), "WPG", nil)
	if err != nil {
		t.Fatal(err)
	}
	var want []float32
	for i, c := range [][3]byte{{0, 0, 168}, {0, 168, 0}, {168, 0, 0}, {252, 252, 252}} { // Blue, green, red and white.
		want = append(want, raster.From8(c[0]), raster.From8(c[1]), raster.From8(c[2]), []float32{1, 2, 4, 15}[i])
	}
	if got := images[0].Pix; !slices.Equal(got, want) {
		t.Errorf("the samples are %v, not %v", got, want)
	}
}

// FuzzDecode makes sure that no file stops the program.
func FuzzDecode(f *testing.F) { suite.Fuzz(f) }

// BenchmarkDecode measures the reader.
func BenchmarkDecode(b *testing.B) { suite.BenchmarkDecode(b) }

// BenchmarkEncode measures the writer.
func BenchmarkEncode(b *testing.B) { suite.BenchmarkEncode(b) }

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

package tga_test

import (
	"encoding/binary"
	"slices"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/tga"
	"github.com/avsuite-go/picturemagic/internal/formattest"
	"github.com/avsuite-go/picturemagic/raster"
)

var random = formattest.Random

// parts describes a file with 11×4 pixels.
type parts struct {
	kind, bits, attributes byte
	comment                string
	start, colors          int  // The number of the first color, and the number of colors in the file.
	colorBits              byte // The number of bits of a color.
	pixels                 []byte
	after                  []byte
}

// file returns the bytes of the file. If there are no pixels, the function makes them.
func (p parts) file(name string) formattest.File {
	hasPalette := byte(0)
	if p.colors > 0 {
		hasPalette = 1
	}
	b := []byte{byte(len(p.comment)), hasPalette, p.kind}
	b = binary.LittleEndian.AppendUint16(b, uint16(p.start))
	b = binary.LittleEndian.AppendUint16(b, uint16(p.colors))
	b = append(b, p.colorBits, 2, 0, 3, 0, 11, 0, 4, 0, p.bits, p.attributes)
	b = append(append(b, p.comment...), random(p.colors*((int(p.colorBits)+7)/8))...)
	if p.pixels == nil {
		p.pixels = random(44 * max(1, (int(p.bits)+1)/8))
	}
	return formattest.File{Name: name, Format: "TGA", Data: slices.Concat(b, p.pixels, p.after)}
}

// extension returns the data at the end of a file.
//
// Parameters:
//   - position: the number of bytes before the data.
//   - alpha: the type of alpha.
func extension(position int, alpha byte) []byte {
	b := make([]byte, 495)
	binary.LittleEndian.PutUint16(b, 495)
	copy(b[2:], "The author")
	copy(b[43:], "The first line")
	copy(b[426:], "The program")
	b[494] = alpha
	b = binary.LittleEndian.AppendUint32(b, uint32(position))
	return append(append(b, 0, 0, 0, 0), "TRUEVISION-XFILE.\x00"...)
}

// numbers returns color numbers below a limit.
func numbers(count, limit int) []byte {
	b := random(count)
	for i := range b {
		b[i] = byte(int(b[i]) % limit)
	}
	return b
}

// runs returns compressed pixels. The parts can continue in the next row.
//
// Parameters:
//   - size: the number of bytes of a pixel.
func runs(size int) []byte {
	var b []byte
	for i, part := range []byte{0x84, 0x02, 0x80, 0x8f, 0x00, 0x05, 0x8c} { // These are 5+3+1+16+1+6+13 pixels.
		count := 1
		b = append(b, part)
		if part < 0x80 {
			count = int(part) + 1
		}
		b = append(b, random(count*size + i)[i:]...)
	}
	return b
}

var (
	color    = parts{kind: 2, bits: 24}.file("24 bits")
	alpha    = parts{kind: 2, bits: 32, attributes: 8}
	position = 18 + 44*4
)

// suite has the files for the tests.
var suite = formattest.Suite{
	Files: []formattest.File{
		color,
		parts{kind: 1, bits: 8, colors: 9, colorBits: 24, pixels: numbers(44, 9)}.file("palette"),
		parts{kind: 1, bits: 8, colors: 9, colorBits: 32, pixels: numbers(44, 9)}.file("palette with alpha"),
		parts{kind: 1, bits: 8, colors: 9, colorBits: 16, pixels: numbers(44, 9)}.file("palette with 16 bits"),
		parts{kind: 1, bits: 8, colors: 9, colorBits: 15, pixels: numbers(44, 9)}.file("palette with 15 bits"),
		parts{kind: 1, bits: 8, colors: 9, colorBits: 8, pixels: numbers(44, 9)}.file("gray palette"),
		parts{kind: 1, bits: 8, colors: 9, start: 5, colorBits: 24, pixels: numbers(44, 9)}.file("palette with a start"),
		parts{kind: 1, bits: 8, colors: 9, colorBits: 24, attributes: 8, pixels: numbers(44, 9)}.file("palette and alpha bits"),
		parts{kind: 1, bits: 16, colors: 256, colorBits: 24, pixels: slices.Repeat([]byte{3, 0, 255, 0}, 22)}.file("numbers with 16 bits"),
		parts{kind: 1, bits: 1, colors: 2, colorBits: 24, pixels: random(8)}.file("numbers with 1 bit"),
		parts{kind: 2, bits: 15}.file("15 bits"), parts{kind: 2, bits: 16}.file("16 bits"), parts{kind: 2, bits: 16, attributes: 1}.file("16 bits and alpha"),
		alpha.file("32 bits"), parts{kind: 2, bits: 8}.file("8 bits"), parts{kind: 2, bits: 32}.file("32 bits without attributes"),
		parts{kind: 2, bits: 8, attributes: 8}.file("8 bits and alpha"), parts{kind: 2, bits: 1, pixels: random(8)}.file("color with 1 bit"),
		parts{kind: 3, bits: 8}.file("gray"), parts{kind: 3, bits: 1, pixels: random(8)}.file("gray with 1 bit"),
		parts{kind: 3, bits: 16, attributes: 8}.file("gray with 16 bits"), parts{kind: 3, bits: 24}.file("gray with 24 bits"),
		parts{kind: 2, bits: 24, attributes: 0x10}.file("bottom right"), parts{kind: 2, bits: 24, attributes: 0x20}.file("top left"),
		parts{kind: 2, bits: 24, attributes: 0x30}.file("top right"), parts{kind: 2, bits: 32, attributes: 0x38}.file("top right and alpha"),
		parts{kind: 2, bits: 24, attributes: 0x80}.file("interlace"), parts{kind: 2, bits: 24, attributes: 0xc0}.file("4 groups of rows"),
		parts{kind: 2, bits: 24, comment: "A comment"}.file("comment"), parts{kind: 2, bits: 24, colors: 9, colorBits: 15}.file("palette without function"),
		parts{kind: 9, bits: 8, colors: 256, colorBits: 24, pixels: runs(1)}.file("palette, runs"), parts{kind: 10, bits: 24, pixels: runs(3)}.file("runs"),
		parts{kind: 10, bits: 16, attributes: 0x31, pixels: runs(2)}.file("16 bits, runs"), parts{kind: 10, bits: 32, pixels: runs(4)}.file("32 bits, runs"),
		parts{kind: 11, bits: 8, pixels: runs(1)}.file("gray, runs"),
		parts{kind: 11, bits: 1, pixels: []byte{0x82, 0xaa, 0x0f, 0x55, 0x33, 0x9f, 0xcc, 0xaa}}.file("1 bit, runs"),
		parts{kind: 2, bits: 32, attributes: 8, after: extension(position, 3)}.file("extension"),
		parts{kind: 2, bits: 32, attributes: 8, after: extension(position, 0)}.file("extension without alpha"),
		parts{kind: 2, bits: 32, attributes: 8, after: extension(3, 0)}.file("no extension"),
		parts{kind: 2, bits: 32, attributes: 8, after: extension(position+9, 0)}.file("extension at a wrong position"),
		parts{kind: 1, bits: 8, colors: 9, colorBits: 32, pixels: numbers(44, 9), after: extension(18+36+44, 0)}.file("palette without alpha"),
		{Name: "ICB", Format: "ICB", Data: color.Data}, {Name: "VDA", Format: "VDA", Data: color.Data}, {Name: "VST", Format: "VST", Data: color.Data},
	},
	Damaged: []formattest.File{
		{Name: "empty", Format: "TGA"},
		{Name: "short header", Format: "TGA", Data: color.Data[:17]},
		{Name: "short", Format: "TGA", Data: color.Data[:len(color.Data)-1]},
		parts{kind: 4, bits: 24}.file("type"), parts{kind: 8, bits: 24}.file("compression without type"), parts{kind: 1, bits: 8}.file("no palette"),
		parts{kind: 2, bits: 17}.file("bits"), parts{kind: 2}.file("no bits"),
		parts{kind: 1, bits: 8, colors: 9, colorBits: 24, pixels: random(10)}.file("short palette"),
		parts{kind: 10, bits: 24, pixels: runs(3)[:25]}.file("short runs"), parts{kind: 11, bits: 1, pixels: []byte{0x8c, 1, 5}}.file("short bits"),
		{Name: "no width", Format: "TGA", Data: append([]byte{0, 0, 2, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 4, 0, 24, 0}, random(99)...)},
	},
	Writers: []string{"TGA", "VST"},
	Options: []format.EncodeOptions{{}, formattest.Settings(raster.CompressionNone), formattest.Settings(raster.CompressionRLE),
		formattest.Settings(0, "tga:write-footer", "true")},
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

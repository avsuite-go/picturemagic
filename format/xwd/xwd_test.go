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

package xwd

import (
	"encoding/binary"
	"slices"
	"testing"

	"github.com/avsuite-go/picturemagic/internal/formattest"
)

var random = formattest.Random

// file returns a file with 9×4 pixels.
//
// Parameters:
//   - h: the numbers that are not the usual ones. The function sets the size, the version and the number of colors.
//   - colors: the number of colors in the file.
//   - limit: the bytes of the pixels are below this number. The value 0 permits all bytes.
func file(name string, h header, colors, limit int) formattest.File {
	h.Size, h.Version, h.Width, h.Height, h.Colors = headerSize+8, version, 9, 4, uint32(colors)
	b, err := binary.Append(nil, binary.BigEndian, h)
	if err != nil {
		panic(err) // This cannot occur, because the header has only numbers.
	}
	b = append(b, "A name\x00\x00"...)
	for i := range colors {
		b = append(binary.BigEndian.AppendUint32(b, uint32(i)), random(7 * (i + 1))[7*i:]...)
		b = append(b, 0)
	}
	pixels := random(4 * int(max(h.Stride, 64)) * int(max(h.Depth, 1)))
	if h.Format == formatPixels {
		pixels = pixels[:4*max(h.Stride, (9*h.Bits+h.Pad-1)/h.Pad*h.Pad/8)]
	}
	for i := range pixels {
		if limit > 0 {
			pixels[i] = byte(int(pixels[i]) % limit)
		}
	}
	return formattest.File{Name: name, Format: "XWD", Data: append(b, pixels...)}
}

// change returns a copy of a file with a different number in the header.
func change(f formattest.File, name string, index int, value uint32) formattest.File {
	f.Name, f.Data = name, slices.Clone(f.Data)
	binary.BigEndian.PutUint32(f.Data[4*index:], value)
	return f
}

// screen returns the numbers of a screen with components.
func screen(bits, depth uint32, masks [3]uint32) header {
	return header{Format: formatPixels, Depth: depth, ByteOrder: msbFirst, BitOrder: msbFirst, Unit: 32, Pad: 32, Bits: bits, Class: classDirect,
		Masks: masks}
}

// paletted returns the numbers of a screen with a palette.
func paletted(format, bits, depth uint32) header {
	return header{Format: format, Depth: depth, ByteOrder: msbFirst, BitOrder: msbFirst, Unit: 8, Pad: 8, Bits: bits, Class: classPalette, PaletteSize: 16}
}

var (
	masks24 = [3]uint32{0xff0000, 0xff00, 0xff}
	masks16 = [3]uint32{0xf800, 0x07e0, 0x1f}
	small   = file("palette", paletted(formatPixels, 8, 8), 16, 16)
	full    = file("24 bits", screen(24, 24, masks24), 0, 0)
	planes  = paletted(formatPlanes, 1, 4)
	bitmap  = header{Format: formatBitmap, Depth: 1, ByteOrder: msbFirst, BitOrder: msbFirst, Unit: 8, Pad: 8, Bits: 1, Class: classGray, PaletteSize: 2}
)

// with returns changed numbers.
func with(h header, change func(h *header)) header { change(&h); return h }

// suite has the files for the tests.
var suite = formattest.Suite{
	Files: []formattest.File{
		small, full,
		file("32 bits", screen(32, 24, masks24), 0, 0), file("16 bits", screen(16, 16, masks16), 0, 0),
		file("32 bits, other order", with(screen(32, 24, masks24), func(h *header) { h.ByteOrder = 0 }), 0, 0),
		file("24 bits, other order", with(screen(24, 24, masks24), func(h *header) { h.ByteOrder = 0 }), 0, 0),
		file("16 bits, other order", with(screen(16, 15, [3]uint32{0x7c00, 0x3e0, 0x1f}), func(h *header) { h.ByteOrder = 0 }), 0, 0),
		file("components in a palette", screen(16, 16, masks16), 64, 0),
		file("no masks", screen(16, 16, [3]uint32{}), 0, 0),
		file("long rows", with(paletted(formatPixels, 8, 8), func(h *header) { h.Stride = 13 }), 16, 16),
		file("4 bits", paletted(formatPixels, 4, 4), 16, 0),
		file("4 bits, other order", with(paletted(formatPixels, 4, 4), func(h *header) { h.ByteOrder = 0 }), 16, 0),
		file("planes", planes, 16, 0), file("bitmap", bitmap, 2, 0),
		file("bitmap in groups", with(bitmap, func(h *header) { h.Unit, h.Pad = 32, 32 }), 2, 0),
		file("bitmap, other bytes", with(bitmap, func(h *header) { h.ByteOrder, h.Unit, h.Pad = 0, 32, 32 }), 2, 0),
		file("bitmap, other bits", with(bitmap, func(h *header) { h.BitOrder, h.Unit, h.Pad = 0, 16, 32 }), 2, 0),
		file("bitmap, other order", with(bitmap, func(h *header) { h.ByteOrder, h.BitOrder, h.Unit, h.Pad = 0, 0, 16, 16 }), 2, 0),
		file("bitmap with an offset", with(bitmap, func(h *header) { h.Offset, h.Unit, h.Pad = 5, 32, 32 }), 2, 0),
		file("planes with an offset", with(planes, func(h *header) { h.Offset, h.Unit, h.Pad = 5, 32, 32 }), 16, 0),
	},
	Damaged: []formattest.File{
		{Name: "empty", Format: "XWD"}, {Name: "short", Format: "XWD", Data: full.Data[:len(full.Data)-1]},
		{Name: "short palette", Format: "XWD", Data: small.Data[:150]}, {Name: "short name", Format: "XWD", Data: small.Data[:104]},
		change(small, "size", 0, 99), change(small, "version", 1, 6), change(small, "format", 2, 3), change(small, "depth", 3, 33),
		change(small, "width", 4, 0), change(small, "height", 5, 70000), change(small, "offset", 6, 9), change(small, "order", 7, 2),
		change(small, "unit", 8, 7), change(small, "bit order", 9, 2), change(small, "pad", 10, 5), change(small, "bits", 11, 16),
		change(small, "stride", 12, 5), change(small, "class", 13, 6), change(small, "no colors", 18, 0),
		file("number of a color", paletted(formatPixels, 8, 8), 16, 0),
	},
	Writers: []string{"XWD"},
	Records: "testdata/magick.zip", // The usual C program has no library for the X Window System.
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

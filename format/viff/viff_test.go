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

package viff_test

import (
	"encoding/binary"
	"math"
	"slices"
	"testing"

	_ "github.com/avsuite-go/picturemagic/format/viff"
	"github.com/avsuite-go/picturemagic/internal/formattest"
)

// numbers has the numbers of a header.
type numbers struct {
	Width, Height, SubRow, X, Y, PixelWidth, PixelHeight, LocationType, LocationSize, Images, Bands, Storage, Compression,
	MapScheme, MapStorage, MapRows, MapColumns, MapSub, MapEnable, MapCycle, Colors uint32
}

// file returns a file with 9×2 pixels.
//
// Parameters:
//   - machine: the type of the machine. The number 8 selects the numbers that start with the low bits.
//   - storage: the type of the samples.
//   - bands: the number of components.
//   - change: changes the other numbers. It can be nil.
//   - data: the bytes after the header.
func file(machine byte, storage, bands uint32, change func(n *numbers), data []byte) []byte {
	header := append([]byte{0xab, 1, 1, 3, machine, 0, 0, 0}, make([]byte, 512)...)
	copy(header[8:], "a comment")
	n := numbers{Width: 9, Height: 2, LocationType: 1, Images: 1, Bands: bands, Storage: storage, Colors: 15, PixelWidth: 8}
	if change != nil {
		change(&n)
	}
	order := binary.ByteOrder(binary.BigEndian)
	if machine == 8 {
		order = binary.LittleEndian
	}
	header, _ = binary.Append(header, order, &n)
	return slices.Concat(header, make([]byte, 420), data)
}

// palette returns a function that adds a palette to the header.
//
// Parameters:
//   - storage: the type of the values.
//   - rows, columns: the size of the palette.
func palette(storage, rows, columns uint32) func(n *numbers) {
	return func(n *numbers) {
		n.MapScheme, n.MapStorage, n.MapRows, n.MapColumns = 1, storage, rows, columns
	}
}

// wide selects samples that need more than 8 bits.
func wide(n *numbers) { n.PixelWidth = 16 }

// pack returns the bytes of numbers.
func pack(order binary.ByteOrder, values any) []byte {
	data, _ := binary.Append(nil, order, values)
	return data
}

// These are color numbers and palette values.
var (
	indexes = []byte("\x00\x01\x02\x03\x03\x02\x01\x00\x01\x02\x02\x02\x01\x01\x01\x00\x00\x03")
	shorts  = []int16{-1, 300, 255, 254, 3, 2, 1, 0, 77, 78, 79, 80}
	floats  = []float32{-1, 300, 255, 254.9, 3.5, 2, 1, 0, 77, 78, float32(math.NaN()), 80}
	doubles = []float64{-1, 300, 255, 254.9, 3.5, 2, 1, 0, 77, 78, math.Inf(1), 80}
	big     = binary.BigEndian
	little  = binary.LittleEndian
	direct  = file(2, 1, 3, nil, formattest.Random(54))
)

// ones returns equal numbers.
//
// Parameters:
//   - v: the number.
func ones(v int32) []int32 { return slices.Repeat([]int32{v}, 18) }

// suite has the files for the tests.
var suite = formattest.Suite{
	Multiple: true,
	Files: []formattest.File{
		{Name: "color", Format: "VIFF", Data: direct},
		{Name: "color with alpha", Format: "XV", Data: file(2, 1, 4, nil, formattest.Random(72))},
		{Name: "one component", Format: "VIFF", Data: file(2, 1, 1, nil, formattest.Random(18))},
		{Name: "two components", Format: "VIFF", Data: file(2, 1, 2, wide, formattest.Random(36))},
		{Name: "bits", Format: "VIFF", Data: file(2, 0, 1, nil, formattest.Random(4))},
		{Name: "bits with alpha", Format: "VIFF", Data: file(2, 0, 4, nil, formattest.Random(4))},
		{Name: "bits with a palette", Format: "VIFF", Data: file(2, 0, 1, palette(1, 1, 2), formattest.Random(6))},
		{Name: "16 bits", Format: "VIFF", Data: file(2, 2, 3, wide, formattest.Random(108))},
		{Name: "16 bits low", Format: "VIFF", Data: file(8, 2, 1, wide, formattest.Random(36))},
		{Name: "16 bits with one byte", Format: "VIFF", Data: file(8, 2, 1, nil, formattest.Random(36))},
		{Name: "32 bits", Format: "VIFF", Data: file(2, 4, 1, wide, pack(big, []int32{0, 1, 2, 3, 5000, 9000, 1 << 20, 7, 8, 1, 2, 3, 4, 5, 6, 7, 8, 9}))},
		{Name: "32 bits low", Format: "VIFF", Data: file(8, 4, 3, nil, formattest.Random(216))},
		{Name: "zeros", Format: "VIFF", Data: file(8, 4, 1, nil, pack(little, ones(0)))},
		{Name: "equal numbers", Format: "VIFF", Data: file(8, 4, 1, nil, pack(little, ones(7)))},
		{Name: "floats", Format: "VIFF", Data: file(2, 5, 4, wide, formattest.Random(288))},
		{Name: "doubles", Format: "VIFF", Data: file(8, 9, 3, nil, formattest.Random(432))},
		{Name: "palette", Format: "VIFF", Data: file(2, 1, 1, palette(1, 3, 4), slices.Concat(formattest.Random(12), indexes))},
		{Name: "palette with alpha", Format: "VIFF", Data: file(2, 1, 4, palette(1, 3, 4), slices.Concat(formattest.Random(12), indexes, make([]byte, 54)))},
		{Name: "palette with one row", Format: "VIFF", Data: file(2, 1, 1, palette(1, 1, 4), slices.Concat(formattest.Random(4), indexes))},
		{Name: "palette with two rows", Format: "VIFF", Data: file(2, 1, 1, palette(1, 2, 4), slices.Concat(formattest.Random(8), indexes))},
		{Name: "palette with five rows", Format: "VIFF", Data: file(2, 1, 1, palette(0, 5, 4), slices.Concat(formattest.Random(20), indexes))},
		{Name: "palette with 16 bits", Format: "VIFF", Data: file(8, 1, 1, palette(2, 3, 4), slices.Concat(pack(little, shorts), indexes))},
		{Name: "palette with 32 bits", Format: "VIFF", Data: file(2, 1, 1, palette(4, 3, 4), slices.Concat(formattest.Random(48), indexes))},
		{Name: "palette with floats", Format: "VIFF", Data: file(2, 1, 1, palette(5, 3, 4), slices.Concat(pack(big, floats), indexes))},
		{Name: "palette with doubles", Format: "VIFF", Data: file(8, 1, 1, palette(7, 3, 4), slices.Concat(pack(little, doubles), indexes))},
		{Name: "palette and wide numbers", Format: "VIFF", Data: file(2, 4, 1, palette(1, 3, 4), slices.Concat(formattest.Random(12), pack(big, ones(3))))},
		{Name: "two images", Format: "VIFF", Data: slices.Concat(direct, file(8, 1, 1, wide, formattest.Random(18)), []byte("other bytes"))},
	},
	Damaged: []formattest.File{
		{Name: "empty", Format: "VIFF"},
		{Name: "mark", Format: "VIFF", Data: direct[1:]},
		{Name: "short header", Format: "VIFF", Data: direct[:1000]},
		{Name: "short", Format: "VIFF", Data: direct[:len(direct)-1]},
		{Name: "short palette", Format: "VIFF", Data: file(2, 1, 1, palette(1, 3, 4), formattest.Random(11))},
		{Name: "no colors", Format: "VIFF", Data: file(2, 1, 1, palette(1, 3, 0), indexes)},
		{Name: "many colors", Format: "VIFF", Data: file(2, 1, 1, palette(1, 1, 65537), make([]byte, 70000))},
		{Name: "size", Format: "VIFF", Data: file(2, 1, 1, func(n *numbers) { n.Width = 0 }, indexes)},
		{Name: "large", Format: "VIFF", Data: file(2, 1, 1, func(n *numbers) { n.Width, n.Height = 1<<31, 1<<31 }, indexes)},
		{Name: "components", Format: "VIFF", Data: file(2, 1, 5, nil, formattest.Random(200))},
		{Name: "samples", Format: "VIFF", Data: file(2, 3, 1, nil, formattest.Random(200))},
		{Name: "values", Format: "VIFF", Data: file(2, 1, 1, palette(3, 3, 4), formattest.Random(200))},
		{Name: "map", Format: "VIFF", Data: file(2, 1, 1, func(n *numbers) { n.MapScheme, n.MapRows, n.MapColumns = 2, 1, 1 }, formattest.Random(200))},
		{Name: "compression", Format: "VIFF", Data: file(2, 1, 1, func(n *numbers) { n.Compression = 1 }, indexes)},
		{Name: "color space", Format: "VIFF", Data: file(2, 1, 1, func(n *numbers) { n.Colors = 2 }, indexes)},
		{Name: "positions", Format: "VIFF", Data: file(2, 1, 1, func(n *numbers) { n.LocationType = 2 }, indexes)},
		{Name: "images", Format: "VIFF", Data: file(2, 1, 1, func(n *numbers) { n.Images = 2 }, indexes)},
		{Name: "short second image", Format: "VIFF", Data: slices.Concat(direct, direct[:1030])},
	},
	Tolerated: []formattest.File{
		{Name: "color number", Format: "VIFF", Data: file(2, 1, 1, palette(1, 3, 3), slices.Concat(formattest.Random(9), indexes))},
	},
	Writers: []string{"VIFF", "XV"},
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

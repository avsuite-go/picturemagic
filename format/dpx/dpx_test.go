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

package dpx_test

import (
	"encoding/binary"
	"math"
	"os"
	"slices"
	"strconv"

	"testing"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/dpx"
	"github.com/avsuite-go/picturemagic/internal/formattest"
	"github.com/avsuite-go/picturemagic/raster"
)

// init gives the same time to the two programs.
func init() { os.Setenv("SOURCE_DATE_EPOCH", "1234567890") }

// element has the information about the samples of an image in a file.
type element struct {
	descriptor, transfer, primaries, depth byte
	packing                                uint16
	position                               uint32
}

// layout has the information for the header of a file.
type layout struct {
	elements             []element
	width, height        uint32
	offset, user         uint32 // The position of the samples and the size of the data of the user.
	fill                 byte   // The bytes of the fields that have only information.
	littleEndian         bool
	orientation, missing uint16 // The orientation, and a number that the function adds to the number of elements.
}

// file returns a file with 9×5 pixels.
//
// Parameters:
//   - l: the layout. A size and an offset of 0 give the usual value.
//   - size: the number of bytes of the samples.
func file(l layout, size int) []byte {
	if l.offset == 0 {
		l.offset = 2080 + 100 + l.user
	}
	if l.width == 0 && l.height == 0 {
		l.width, l.height = 9, 5
	}
	var order binary.AppendByteOrder = binary.BigEndian
	mark := "SDPX"
	if l.littleEndian {
		order, mark = binary.LittleEndian, "XPDS"
	}
	header := slices.Repeat([]byte{l.fill}, max(int(l.offset), 1408))
	if l.fill >= 0x80 { // A text with such bytes is not correct.
		for _, part := range [][2]int{{8, 16}, {36, 660}, {1432, 1620}, {1664, 1712}, {1732, 1920}, {2048, 2080}} {
			if part[1] <= len(header) {
				clear(header[part[0]:part[1]])
			}
		}
	}
	put := func(at int, v uint32) { copy(header[at:], order.AppendUint32(nil, v)) }
	putShort := func(at int, v uint16) { copy(header[at:], order.AppendUint16(nil, v)) }
	copy(header, mark)
	put(4, l.offset)
	put(32, l.user)
	putShort(768, l.orientation)
	putShort(770, uint16(len(l.elements))+l.missing)
	put(772, l.width)
	put(776, l.height)
	for i, e := range l.elements {
		at := 780 + 72*i
		copy(header[at+20:], []byte{e.descriptor, e.transfer, e.primaries, e.depth})
		putShort(at+24, e.packing)
		put(at+28, e.position)
	}
	if len(header) >= 1920 && l.fill == 0 {
		put(1416, math.Float32bits(2.5))
		put(1724, math.Float32bits(23.976))
	}
	return slices.Concat(header, formattest.Random(size))
}

// one returns a file with one element.
//
// Parameters:
//   - e: the element.
//   - size: the number of bytes of the samples.
func one(e element, size int) []byte { return file(layout{elements: []element{e}}, size) }

// deep returns a file for each important type of samples.
func deep() []formattest.File {
	var files []formattest.File
	for _, descriptor := range []byte{0, 6, 50, 51, 52, 100, 101, 102, 103} {
		for _, depth := range []byte{1, 5, 8, 10, 12, 16, 24, 32} {
			for packing := range uint16(2) {
				for _, little := range []bool{false, true} {
					name := strconv.Itoa(int(descriptor)) + " " + strconv.Itoa(int(depth)) + " bits " + strconv.Itoa(int(packing))
					if little {
						name += " little"
					}
					l := layout{elements: []element{{descriptor: descriptor, depth: depth, packing: packing}}, littleEndian: little}
					files = append(files, formattest.File{Name: name, Format: "DPX", Data: file(l, 5*4*9*4)})
				}
			}
		}
	}
	return files
}

// film is the usual type of samples.
var film = element{descriptor: 50, transfer: 1, primaries: 1, depth: 10, packing: 1}

// suite has the files for the tests.
var suite = formattest.Suite{
	Files: append(deep(), []formattest.File{
		{Name: "text", Format: "DPX", Data: file(layout{elements: []element{film}, fill: 'A'}, 180)},
		{Name: "text and orientation", Format: "DPX", Data: file(layout{elements: []element{film}, fill: 1, orientation: 6}, 180)},
		{Name: "unknown fields", Format: "DPX", Data: file(layout{elements: []element{film}, fill: 0xff}, 180)},
		{Name: "logarithm", Format: "DPX", Data: one(element{descriptor: 50, transfer: 3, primaries: 9, depth: 8}, 180)},
		{Name: "transfer", Format: "DPX", Data: one(element{descriptor: 50, transfer: 200, primaries: 9, depth: 8}, 180)},
		{Name: "gray density", Format: "DPX", Data: one(element{descriptor: 1, transfer: 1, depth: 16}, 180)},
		{Name: "user", Format: "DPX", Data: file(layout{elements: []element{film}, user: 300, fill: 'u'}, 180)},
		{Name: "small user", Format: "DPX", Data: file(layout{elements: []element{film}, user: 20, fill: 'u'}, 180)},
		{Name: "small header", Format: "DPX", Data: file(layout{elements: []element{film}, offset: 100}, 180)},
		{Name: "orientation header", Format: "DPX", Data: file(layout{elements: []element{film}, offset: 1664, fill: 3}, 180)},
		{Name: "film header", Format: "DPX", Data: file(layout{elements: []element{film}, offset: 1920, fill: 3}, 180)},
		{Name: "television header", Format: "DPX", Data: file(layout{elements: []element{film}, offset: 2080, fill: 3}, 180)},
		{Name: "position", Format: "DPX", Data: one(element{descriptor: 50, depth: 8, position: 2200}, 180)},
		{Name: "earlier position", Format: "DPX", Data: one(element{descriptor: 50, depth: 8, position: 1000}, 180)},
		{Name: "unknown position", Format: "DPX", Data: one(element{descriptor: 50, depth: 8, position: math.MaxUint32}, 180)},
		{Name: "elements", Format: "DPX", Data: file(layout{elements: []element{
			{descriptor: 50, depth: 8, primaries: 9}, {descriptor: 50, depth: 8, primaries: 9}, {descriptor: 6, depth: 8, primaries: 10},
			{descriptor: 51, depth: 10, primaries: 10, packing: 1}, {descriptor: 50, depth: 16, transfer: 1, primaries: 10},
			{descriptor: 50, depth: 8, primaries: 6}, {descriptor: 100, depth: 8}, {descriptor: 0, depth: 8, primaries: 10},
		}}, 2000)},
		{Name: "positions", Format: "DPX", Data: file(layout{elements: []element{
			{descriptor: 50, depth: 8, position: 2200}, {descriptor: 6, depth: 8, position: 2210}, {descriptor: 50, depth: 8, position: 2000},
		}}, 2000)},
	}...),
	Damaged: []formattest.File{
		{Name: "empty", Format: "DPX"},
		{Name: "header", Format: "DPX", Data: one(film, 0)[:2000]},
		{Name: "offset", Format: "DPX", Data: file(layout{elements: []element{film}, offset: 3000}, 0)[:2900]},
		{Name: "orientation", Format: "DPX", Data: file(layout{elements: []element{film}, orientation: 8}, 180)},
		{Name: "no elements", Format: "DPX", Data: file(layout{}, 180)},
		{Name: "elements", Format: "DPX", Data: file(layout{elements: []element{film}, missing: 8}, 1800)},
		{Name: "no depth", Format: "DPX", Data: one(element{descriptor: 50}, 180)},
		{Name: "depth", Format: "DPX", Data: one(element{descriptor: 50, depth: 33}, 1800)},
		{Name: "size", Format: "DPX", Data: file(layout{elements: []element{film}, width: 1000, height: 1000}, 180)},
		{Name: "no width", Format: "DPX", Data: file(layout{elements: []element{film}, height: 1}, 180)},
		{Name: "user", Format: "DPX", Data: file(layout{elements: []element{film}, user: 5000, offset: 2200}, 180)},
		{Name: "position", Format: "DPX", Data: one(element{descriptor: 50, depth: 8, position: 3000}, 180)},
		{Name: "short", Format: "DPX", Data: one(film, 179)},
	},
	Writers: []string{"DPX"},
	Options: []format.EncodeOptions{
		{},
		formattest.Settings(raster.CompressionUnknown, "endian", "LSB"),
		formattest.Settings(raster.CompressionUnknown, "quantum:polarity", "min-is-white"),
		formattest.Settings(raster.CompressionUnknown, "dpx:file.filename", "scan", "dpx:file.creator", "me", "dpx:film.id", "abc",
			"dpx:orientation.x_offset", "-7", "dpx:orientation.y_offset", "5000000000", "dpx:orientation.border", "3x4-5+6", "dpx:orientation.aspect_ratio", "16",
			"dpx:television.time.code", "12:34:ab:CDEF", "dpx:television.user.bits", "1234567", "dpx:television.interlace", "300",
			"dpx:television.gamma", "2.2", "dpx:user.id", "user"),
	},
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

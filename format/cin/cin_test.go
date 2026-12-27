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

package cin_test

import (
	"encoding/binary"
	"math"
	"os"
	"slices"
	"strconv"

	"testing"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/cin"
	"github.com/avsuite-go/picturemagic/internal/formattest"
	"github.com/avsuite-go/picturemagic/raster"
)

// init gives the same time to the two programs.
func init() { os.Setenv("SOURCE_DATE_EPOCH", "1234567890") }

// layout has the information for the header of a file.
type layout struct {
	components, depth, width, height int
	offset, user                     int  // The position of the samples and the size of the data of the user.
	fill                             byte // The bytes of the fields that have only information.
}

// file returns a file with 9×5 pixels.
//
// Parameters:
//   - l: the layout. A size and an offset of 0 give the usual value.
//   - size: the number of bytes of the samples.
func file(l layout, size int) []byte {
	if l.offset == 0 {
		l.offset = 2048 + l.user
	}
	if l.width == 0 && l.height == 0 {
		l.width, l.height = 9, 5
	}
	header := slices.Repeat([]byte{l.fill}, max(l.offset, 1024))
	if l.fill >= 0x80 { // A text with such bytes is not correct.
		clear(header[24:192])
		if len(header) >= 2048 {
			clear(header[452:1024])
			clear(header[1036:1068])
			clear(header[1076:])
		}
	}
	put := func(at, v int) { binary.BigEndian.PutUint32(header[at:], uint32(v)) }
	put(0, 0x802a5fd7)
	put(4, l.offset)
	put(16, l.user)
	header[192], header[193], header[198] = l.fill, byte(l.components), byte(l.depth)
	put(200, l.width)
	put(204, l.height)
	if len(header) >= 2048 {
		put(1072, int(math.Float32bits(23.976)))
	}
	return slices.Concat(header, formattest.Random(size))
}

// deep returns a file for each important number of bits.
func deep() []formattest.File {
	var files []formattest.File
	for _, depth := range []int{1, 3, 8, 10, 12, 14, 16, 24, 32, 48, 64} {
		for _, components := range []int{1, 3} {
			files = append(files, formattest.File{
				Name: strconv.Itoa(components) + "×" + strconv.Itoa(depth), Format: "CIN",
				Data: file(layout{components: components, depth: depth}, 5*8*9*components),
			})
		}
	}
	return files
}

// suite has the files for the tests.
var suite = formattest.Suite{
	Files: append(deep(), []formattest.File{
		{Name: "text", Format: "CIN", Data: file(layout{components: 3, depth: 10, fill: 'A'}, 180)},
		{Name: "unknown fields", Format: "CIN", Data: file(layout{components: 3, depth: 10, fill: 0xff}, 180)},
		{Name: "orientation", Format: "CIN", Data: file(layout{components: 3, depth: 10, fill: 5}, 180)},
		{Name: "user", Format: "CIN", Data: file(layout{components: 3, depth: 10, user: 100, fill: 'x'}, 180)},
		{Name: "user and space", Format: "CIN", Data: file(layout{components: 3, depth: 10, user: 100, offset: 3000, fill: 2}, 180)},
		{Name: "user after the offset", Format: "CIN", Data: file(layout{components: 3, depth: 10, user: 100, offset: 2050, fill: 2}, 300)},
		{Name: "small offset", Format: "CIN", Data: file(layout{components: 3, depth: 10, offset: 712}, 180)},
		{Name: "no film", Format: "CIN", Data: file(layout{components: 3, depth: 10, offset: 1024, user: 9}, 180)},
	}...),
	Damaged: []formattest.File{
		{Name: "empty", Format: "CIN"},
		{Name: "header", Format: "CIN", Data: file(layout{components: 3, depth: 10}, 0)[:1000]},
		{Name: "offset", Format: "CIN", Data: file(layout{components: 3, depth: 10, offset: 711}, 180)},
		{Name: "no depth", Format: "CIN", Data: file(layout{components: 3}, 180)},
		{Name: "depth", Format: "CIN", Data: file(layout{components: 3, depth: 65}, 180)},
		{Name: "size", Format: "CIN", Data: file(layout{components: 3, depth: 10, width: 1000, height: 1000}, 180)},
		{Name: "no width", Format: "CIN", Data: file(layout{components: 3, depth: 10, height: 1}, 180)},
	},
	Tolerated: []formattest.File{
		{Name: "short", Format: "CIN", Data: file(layout{components: 3, depth: 10}, 179)},
	},
	Writers: []string{"CIN"},
	Options: []format.EncodeOptions{
		{},
		formattest.Settings(raster.CompressionUnknown, "endian", "LSB"),
		formattest.Settings(raster.CompressionUnknown, "quantum:polarity", "min-is-white"),
		formattest.Settings(raster.CompressionUnknown, "dpx:file.filename", "scan", "dpx:film.id", "-3", "dpx:film.frame_rate", "24.5",
			"dpx:origination.x_offset", "-7", "dpx:origination.y_offset", "-7", "dpx:origination.x_pitch", "0.25", "dpx:film.count", "99", "dpx:film.format", "35 mm",
			"dpx:film.slate_info", "slate", "dpx:image.label", "label"),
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

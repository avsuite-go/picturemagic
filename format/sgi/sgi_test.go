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

package sgi_test

import (
	"bytes"
	"encoding/binary"
	"slices"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/sgi"
	"github.com/avsuite-go/picturemagic/internal/formattest"
	"github.com/avsuite-go/picturemagic/raster"
)

// header returns the first 512 bytes of an image.
//
// Parameters:
//   - compressed, size: the compression and the number of bytes of a sample.
//   - numbers: the number of dimensions, the width, the height and the number of components.
//   - name: the name of the image.
func header(compressed, size byte, numbers [4]uint16, name string) []byte {
	b := []byte{0x01, 0xda, compressed, size}
	for _, v := range numbers {
		b = binary.BigEndian.AppendUint16(b, v)
	}
	b = append(b, make([]byte, 500)...)
	copy(b[24:], name)
	return b
}

// plain returns an image without compression.
func plain(name string, size byte, width, height, planes uint16) formattest.File {
	data := formattest.Random(int(size) * int(width) * int(height) * int(planes))
	return formattest.File{Name: name, Format: "SGI", Data: append(header(0, size, [4]uint16{3, width, height, planes}, name), data...)}
}

// compressed returns an image with 5×2 pixels.
//
// Parameters:
//   - size: the number of bytes of a sample.
//   - planes: the number of components.
//   - swap: the last row is the first one in the file.
//   - rows: the compressed rows. If there are not sufficient rows, the function uses them again.
func compressed(name string, size byte, planes int, swap bool, rows ...string) formattest.File {
	count := 2 * planes
	b := header(1, size, [4]uint16{3, 5, 2, uint16(planes)}, "")
	var data []byte
	positions, lengths := make([]byte, 4*count), make([]byte, 4*count)
	for i := range count {
		at := i
		if swap {
			at = count - 1 - i
		}
		row := rows[i%len(rows)]
		binary.BigEndian.PutUint32(positions[4*at:], uint32(512+8*count+len(data)))
		binary.BigEndian.PutUint32(lengths[4*at:], uint32(len(row)))
		data = append(data, row...)
	}
	return formattest.File{Name: name, Format: "SGI", Data: slices.Concat(b, positions, lengths, data)}
}

// change returns a copy of a file with one different byte.
func change(name string, position int, value byte) formattest.File {
	f := plain("small", 1, 5, 3, 3)
	f.Name = name
	f.Data[position] = value
	return f
}

// These are compressed rows with 5 pixels, with 1 and 2 bytes for each sample.
const (
	row1, row2, row3 = "\x05\x64\x00", "\x82\x01\x02\x03\x07", "\x83\x09\x08\x07\x00"
	wide1, wide2     = "\x00\x05\x12\x34\x00\x00", "\x00\x82\x01\x02\x03\x04\x00\x03\x00\x07"
)

// suite has the files for the tests. The reader finds only the first one of several compressed images, thus Multiple is false.
var suite = formattest.Suite{
	Files: []formattest.File{
		plain("gray", 1, 5, 3, 1), plain("gray and alpha", 1, 5, 3, 2), plain("color", 1, 5, 3, 3), plain("color and alpha", 1, 5, 3, 4),
		plain("gray, 16 bits", 2, 5, 3, 1), plain("color, 16 bits", 2, 5, 3, 3), plain("alpha, 16 bits", 2, 5, 3, 4),
		compressed("runs", 1, 3, false, row1, row2, row3),
		compressed("runs in a different order", 1, 3, true, row1, row2, row3),
		compressed("gray runs", 1, 1, false, row2, row1),
		compressed("runs, 16 bits", 2, 3, true, wide1, wide2),
		compressed("alpha runs, 16 bits", 2, 4, false, wide2, wide1, wide2),
		{Name: "two images", Format: "SGI", Data: bytes.Repeat(plain("two", 1, 5, 3, 3).Data, 2)},
		{Name: "two images with runs", Format: "SGI", Data: bytes.Repeat(compressed("", 1, 3, true, row1, row2, row3).Data, 2)[:577+10]},
		{Name: "long name", Format: "SGI", Data: append(header(0, 1, [4]uint16{2, 1, 1, 1}, string(bytes.Repeat([]byte("a"), 80))), 7)},
	},
	Damaged: []formattest.File{
		{Name: "empty", Format: "SGI"},
		change("other start", 0, 2), change("compression", 2, 2), change("size of a sample", 3, 3), change("dimensions", 5, 4),
		change("no dimensions", 5, 0), change("components", 11, 5), change("no width", 7, 0), change("type of the palette", 107, 1),
		change("large", 6, 255),
		compressed("long run", 1, 3, false, "\x06\x64\x00"),
		compressed("short run", 1, 3, false, "\x04"),
		compressed("short row", 1, 3, false, "\x82\x01\x02"),
		compressed("short row, 16 bits", 2, 3, false, "\x00\x82\x01\x02"),
		{Name: "short tables", Format: "SGI", Data: compressed("", 1, 3, false, row1).Data[:540]},
	},
	Tolerated: []formattest.File{
		{Name: "short", Format: "SGI", Data: plain("", 1, 5, 3, 3).Data[:550]},
		{Name: "short runs", Format: "SGI", Data: compressed("", 1, 3, true, row1).Data[:570]},
	},
	Writers: []string{"SGI"},
	Options: []format.EncodeOptions{{}, formattest.Settings(raster.CompressionNone), formattest.Settings(raster.CompressionRLE)},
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

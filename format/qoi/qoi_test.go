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

package qoi_test

import (
	"slices"
	"testing"

	_ "github.com/avsuite-go/picturemagic/format/qoi"
	"github.com/avsuite-go/picturemagic/internal/formattest"
)

// file returns a file with 5×3 pixels.
//
// Parameters:
//   - channels: the number of components.
//   - linear: the field for the color space.
//   - parts: the compressed data.
func file(channels, linear byte, parts ...byte) []byte {
	return slices.Concat([]byte("qoif\x00\x00\x00\x05\x00\x00\x00\x03"), []byte{channels, linear}, parts, []byte{0, 0, 0, 0, 0, 0, 0, 1})
}

// parts has all types of compressed data: two colors, small differences, a run, the difference of green and a color of the table.
var parts = []byte{0xfe, 1, 2, 3, 0xff, 200, 100, 50, 25, 0x40 | 0x1b, 0x40, 0xc3, 0x80 | 10, 0x5a, 0xbf, 0xff, 0x35, 0x00, 0xff, 7, 7, 7, 7, 0xc0}

// suite has the files for the tests.
var suite = formattest.Suite{
	Files: []formattest.File{
		{Name: "3 components", Format: "QOI", Data: file(3, 0, parts...)},
		{Name: "4 components", Format: "QOI", Data: file(4, 0, parts...)},
		{Name: "linear", Format: "QOI", Data: file(4, 1, parts...)},
		{Name: "run after the end", Format: "QOI", Data: file(3, 0, 0xfd)},
	},
	Damaged: []formattest.File{
		{Name: "empty", Format: "QOI"},
		{Name: "other start", Format: "QOI", Data: append([]byte("qoig"), file(3, 0, parts...)[4:]...)},
		{Name: "2 components", Format: "QOI", Data: file(2, 0, parts...)},
		{Name: "color space", Format: "QOI", Data: file(3, 2, parts...)},
		{Name: "short", Format: "QOI", Data: file(3, 0, parts...)[:30]},
		{Name: "large", Format: "QOI", Data: []byte("qoif\x00\x00\xff\xff\x00\x00\x0f\xff\x03\x00\xfd")},
	},
	Writers: []string{"QOI"},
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

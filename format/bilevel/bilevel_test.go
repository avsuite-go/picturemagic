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

package bilevel_test

import (
	"bytes"
	"slices"
	"testing"

	_ "github.com/avsuite-go/picturemagic/format/bilevel"
	"github.com/avsuite-go/picturemagic/internal/formattest"
)

// page is a page of MacPaint with runs and literal bytes. A run does not continue in the next row, because ImageMagick makes the pixels
// after it black.
var page = bytes.Repeat([]byte{0xb9, 0x55, 7, 1, 2, 4, 8, 16, 32, 64, 128, 0xfb, 9, 5, 1, 2, 3, 4, 5, 6, 0xcf, 0x0f, 1, 7, 8}, 360)

// suite has the files for the tests of ART, MAC and OTB.
var suite = formattest.Suite{
	Files: []formattest.File{
		{Name: "even", Format: "ART", Data: slices.Concat([]byte{1, 2, 13, 0, 3, 4, 5, 0}, formattest.Random(10))},
		{Name: "odd", Format: "ART", Data: slices.Concat([]byte{0, 0, 24, 0, 0, 0, 3, 0}, formattest.Random(12))},
		{Name: "page", Format: "MAC", Data: slices.Concat(make([]byte, 512), page)},
		{Name: "long header", Format: "MAC", Data: slices.Concat([]byte{0, 1}, make([]byte, 638), page)},
		{Name: "short", Format: "MAC", Data: slices.Concat(make([]byte, 512), page[:500])},
		{Name: "short run", Format: "MAC", Data: slices.Concat(make([]byte, 512), page[:399], []byte{100, 1, 2})},
		{Name: "small", Format: "OTB", Data: slices.Concat([]byte{0, 9, 3, 1}, formattest.Random(6))},
		{Name: "large numbers", Format: "OTB", Data: slices.Concat([]byte{0x10, 1, 4, 0, 5, 1}, formattest.Random(300))},
	},
	Damaged: []formattest.File{
		{Name: "empty", Format: "ART"},
		{Name: "no width", Format: "ART", Data: []byte{0, 0, 0, 0, 0, 0, 1, 0, 1, 1}},
		{Name: "short", Format: "ART", Data: []byte{0, 0, 8, 0, 0, 0, 2, 0, 1, 1, 1}},
		{Name: "empty", Format: "MAC"},
		{Name: "header", Format: "MAC", Data: make([]byte, 511)},
		{Name: "number", Format: "MAC", Data: slices.Concat([]byte{1}, make([]byte, 1000))},
		{Name: "empty", Format: "OTB"},
		{Name: "no width", Format: "OTB", Data: []byte{0, 0, 3, 1, 1, 1, 1}},
		{Name: "depth", Format: "OTB", Data: []byte{0, 3, 3, 2, 1, 1, 1}},
		{Name: "short", Format: "OTB", Data: []byte{0, 9, 3, 1, 1, 2, 3, 4, 5}},
	},
	Writers: []string{"ART", "OTB"},
}

// robot has the files for the tests of RGF.
var robot = formattest.Suite{
	Files: []formattest.File{
		{Name: "small", Format: "RGF", Data: slices.Concat([]byte{9, 3}, formattest.Random(6))},
		{Name: "large", Format: "RGF", Data: slices.Concat([]byte{178, 128}, formattest.Random(23*128))},
	},
	Damaged: []formattest.File{
		{Name: "empty", Format: "RGF"},
		{Name: "no width", Format: "RGF", Data: []byte{0, 3, 1, 1, 1}},
	},
	Tolerated: []formattest.File{
		{Name: "short", Format: "RGF", Data: []byte{9, 3, 1, 2, 3, 4, 5}},
	},
	Writers: []string{"RGF"},
	Largest: 255,
}

// TestDecode compares the reader with the C program.
func TestDecode(t *testing.T) {
	suite.Decode(t)
	robot.Decode(t)
}

// TestEncode compares the writer with the C program.
func TestEncode(t *testing.T) {
	suite.Encode(t)
	robot.Encode(t)
}

// TestDamaged makes sure that the reader refuses damaged files.
func TestDamaged(t *testing.T) {
	suite.Refuse(t)
	robot.Refuse(t)
}

// FuzzDecode makes sure that no file stops the program.
func FuzzDecode(f *testing.F) { suite.Fuzz(f) }

// FuzzRobot makes sure that no RGF file stops the program.
func FuzzRobot(f *testing.F) { robot.Fuzz(f) }

// BenchmarkDecode measures the reader.
func BenchmarkDecode(b *testing.B) { suite.BenchmarkDecode(b) }

// BenchmarkEncode measures the writer.
func BenchmarkEncode(b *testing.B) { suite.BenchmarkEncode(b) }

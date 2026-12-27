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

package wbmp_test

import (
	"slices"
	"testing"

	_ "github.com/avsuite-go/picturemagic/format/wbmp"
	"github.com/avsuite-go/picturemagic/internal/formattest"
)

// suite has the files for the tests.
var suite = formattest.Suite{
	Files: []formattest.File{
		{Name: "small", Format: "WBMP", Data: slices.Concat([]byte{0, 0, 9, 3}, formattest.Random(6))},
		{Name: "large numbers", Format: "WBMP", Data: slices.Concat([]byte{0, 0, 0x82, 0x01, 0x80, 0x80, 0x02}, formattest.Random(66))},
	},
	Damaged: []formattest.File{
		{Name: "empty", Format: "WBMP"},
		{Name: "type", Format: "WBMP", Data: []byte{0, 1, 1, 1, 0}},
		{Name: "no width", Format: "WBMP", Data: []byte{0, 0, 0, 1, 0}},
		{Name: "number without end", Format: "WBMP", Data: []byte{0, 0, 0x81, 0x81, 0x81, 0x81}},
		{Name: "very large", Format: "WBMP", Data: []byte{0, 0, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0x7f, 1, 1, 1}},
		{Name: "short", Format: "WBMP", Data: []byte{0, 0, 9, 3, 1, 2, 3, 4, 5}},
	},
	Writers: []string{"WBMP"},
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

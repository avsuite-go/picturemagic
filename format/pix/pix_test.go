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

package pix_test

import (
	"slices"
	"testing"

	_ "github.com/avsuite-go/picturemagic/format/pix"
	"github.com/avsuite-go/picturemagic/internal/formattest"
)

// These images have 3×2 pixels. The runs in them do not stop at the end of a row.
var (
	gray  = []byte("\x00\x03\x00\x02\x00\x01\x00\x02\x00\x08\x01a\x04b\x01c")
	color = []byte("\x00\x03\x00\x02\x00\x00\x00\x00\x00\x18\x02abc\x03def\x01ghi")
)

// suite has the files for the tests.
var suite = formattest.Suite{
	Multiple: true,
	Files: []formattest.File{
		{Name: "gray", Format: "PIX", Data: gray},
		{Name: "color", Format: "PIX", Data: color},
		{Name: "two images", Format: "PIX", Data: slices.Concat(color, gray)},
		{Name: "more bytes", Format: "PIX", Data: slices.Concat(color, make([]byte, 20))},
		{Name: "long run", Format: "PIX", Data: []byte("\x00\x03\x00\x02\x00\x01\x00\x02\x00\x08\xffa")},
	},
	Damaged: []formattest.File{
		{Name: "empty", Format: "PIX"},
		{Name: "no width", Format: "PIX", Data: []byte("\x00\x00\x00\x02\x00\x01\x00\x02\x00\x08\x01a\x05b")},
		{Name: "depth", Format: "PIX", Data: []byte("\x00\x03\x00\x02\x00\x01\x00\x02\x00\x09\x01a\x05b")},
		{Name: "large", Format: "PIX", Data: []byte("\xff\xff\xff\xff\x00\x01\x00\x02\x00\x08\x01a\x05b")},
	},
	Tolerated: []formattest.File{
		{Name: "short", Format: "PIX", Data: gray[:len(gray)-2]},
		{Name: "empty run", Format: "PIX", Data: []byte("\x00\x03\x00\x02\x00\x01\x00\x02\x00\x08\x00a\x06b")},
	},
}

// TestDecode compares the reader with the C program.
func TestDecode(t *testing.T) { suite.Decode(t) }

// TestDamaged makes sure that the reader refuses damaged files.
func TestDamaged(t *testing.T) { suite.Refuse(t) }

// FuzzDecode makes sure that no file stops the program.
func FuzzDecode(f *testing.F) { suite.Fuzz(f) }

// BenchmarkDecode measures the reader.
func BenchmarkDecode(b *testing.B) { suite.BenchmarkDecode(b) }

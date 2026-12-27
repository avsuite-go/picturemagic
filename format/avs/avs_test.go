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

package avs_test

import (
	"slices"
	"testing"

	_ "github.com/avsuite-go/picturemagic/format/avs"
	"github.com/avsuite-go/picturemagic/internal/formattest"
)

// These files have 3×2 pixels.
var (
	avs = slices.Concat([]byte("\x00\x00\x00\x03\x00\x00\x00\x02"), formattest.Random(24))
	aai = slices.Concat([]byte("\x03\x00\x00\x00\x02\x00\x00\x00"), formattest.Random(24))
)

// suite has the files for the tests.
var suite = formattest.Suite{
	Multiple: true,
	Files: []formattest.File{
		{Name: "small", Format: "AVS", Data: avs},
		{Name: "small", Format: "AAI", Data: aai},
		{Name: "two images", Format: "AVS", Data: slices.Concat(avs, avs)},
		{Name: "two images", Format: "AAI", Data: slices.Concat(aai, aai)},
		{Name: "more bytes", Format: "AVS", Data: slices.Concat(avs, make([]byte, 9))},
		{Name: "alpha values", Format: "AAI", Data: []byte("\x04\x00\x00\x00\x01\x00\x00\x00abc\xffabc\xfeabc\xfdabc\x00")},
		{Name: "opaque", Format: "AAI", Data: []byte("\x02\x00\x00\x00\x01\x00\x00\x00abc\xffdef\xfe")},
	},
	Damaged: []formattest.File{
		{Name: "empty", Format: "AVS"},
		{Name: "no width", Format: "AVS", Data: make([]byte, 100)},
		{Name: "short", Format: "AVS", Data: avs[:len(avs)-1]},
		{Name: "short", Format: "AAI", Data: aai[:len(aai)-1]},
		{Name: "large", Format: "AVS", Data: []byte("\xff\xff\xff\xff\xff\xff\xff\xff")},
		{Name: "short second image", Format: "AVS", Data: slices.Concat(avs, avs[:20])},
	},
	Writers: []string{"AVS", "AAI"},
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

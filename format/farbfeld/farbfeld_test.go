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

package farbfeld_test

import (
	"slices"
	"testing"

	_ "github.com/avsuite-go/picturemagic/format/farbfeld"
	"github.com/avsuite-go/picturemagic/internal/formattest"
)

// small is a file with 3×2 pixels.
var small = slices.Concat([]byte("farbfeld\x00\x00\x00\x03\x00\x00\x00\x02"), formattest.Random(48))

// suite has the files for the tests.
var suite = formattest.Suite{
	Files: []formattest.File{{Name: "small", Format: "FF", Data: small}, {Name: "other letters", Format: "FARBFELD", Data: append([]byte("farbfeld"), small[8:]...)}},
	Damaged: []formattest.File{
		{Name: "empty", Format: "FF"},
		{Name: "other start", Format: "FF", Data: append([]byte("farbfelt"), small[8:]...)},
		{Name: "no width", Format: "FF", Data: slices.Concat(small[:11], []byte{0}, small[12:])},
		{Name: "short", Format: "FF", Data: small[:len(small)-1]},
		{Name: "large", Format: "FF", Data: []byte("farbfeld\xff\xff\xff\xff\xff\xff\xff\xff")},
	},
	Writers: []string{"FARBFELD", "FF"},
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

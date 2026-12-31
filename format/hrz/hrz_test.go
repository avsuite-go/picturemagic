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

package hrz_test

import (
	"testing"

	_ "github.com/avsuite-go/picturemagic/format/hrz"
	"github.com/avsuite-go/picturemagic/internal/formattest"
)

// suite has the files for the tests.
var suite = formattest.Suite{
	Files: []formattest.File{
		{Name: "picture", Format: "HRZ", Data: formattest.Random(3 * 256 * 240)},
	},
	Damaged: []formattest.File{
		{Name: "empty", Format: "HRZ"},
		{Name: "short", Format: "HRZ", Data: make([]byte, 3*256*240-1)},
	},
	Writers: []string{"HRZ"},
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

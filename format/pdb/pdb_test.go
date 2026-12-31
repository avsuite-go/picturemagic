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

package pdb_test

import (
	"os"
	"slices"
	"testing"

	_ "github.com/avsuite-go/picturemagic/format/pdb"
	"github.com/avsuite-go/picturemagic/internal/formattest"
)

// init selects a constant time for the two programs.
func init() { os.Setenv("SOURCE_DATE_EPOCH", "1234567890") }

// header is the start of a file with a comment, and record is the start of the picture in it.
const (
	header = "picture\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00" +
		"\x00\x00\x00\x00\x00\x00\x00\x01\x00\x00\x00\x02\x00\x00\x00\x03\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00vIMGView" +
		"\x00\x00\x00\x00\x00\x00\x00\x00\x00\x02\x00\x00\x00\x60\x40\x6f\x80\x00\x00\x00\x01\x00\x40\x6f\x80\x01ab"
	record = "picture\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00"
)

// file makes a file with 9×3 pixels.
//
// Parameters:
//   - version: the value 1 is for data with a compression.
//   - kind: the number for the bits of a pixel.
//   - data: the pixels.
func file(version, kind byte, data []byte) []byte {
	result := slices.Concat([]byte(header), []byte(record), []byte{version, kind}, make([]byte, 16), []byte("\xff\xff\xff\xff\x00\x09\x00\x03"), data)
	return append(append(result, make([]byte, 256-len(result))...), "A comment that makes the file longer, because ImageMagick refuses short files. "+
		"It must have more than 257 bytes."...)
}

// suite has the files for the tests.
var suite = formattest.Suite{
	Files: []formattest.File{
		{Name: "black and white", Format: "PDB", Data: file(0, 0xff, formattest.Random(6))},
		{Name: "4 values", Format: "PDB", Data: file(0, 0, formattest.Random(9))},
		{Name: "16 values", Format: "PDB", Data: file(0, 2, formattest.Random(15))},
		{Name: "compression", Format: "PDB", Data: file(1, 2, []byte("\x03abcd\x84z\x01xy\x8fw"))},
	},
	Damaged: []formattest.File{
		{Name: "empty", Format: "PDB"},
		{Name: "short header", Format: "PDB", Data: file(0, 2, formattest.Random(15))[:90]},
		{Name: "short record", Format: "PDB", Data: file(0, 2, formattest.Random(15))[:140]},
		{Name: "short pixels", Format: "PDB", Data: file(0, 2, formattest.Random(15))[:160]},
		{Name: "short compression", Format: "PDB", Data: file(1, 2, []byte("\x03abcd\x84z"))[:161]},
		{Name: "version", Format: "PDB", Data: file(3, 2, formattest.Random(15))},
		{Name: "no width", Format: "PDB", Data: slices.Concat([]byte(header), []byte(record), make([]byte, 300))},
		{Name: "type", Format: "PDB", Data: slices.Concat(make([]byte, 90), []byte(record), make([]byte, 300))},
	},
	Writers: []string{"PDB"},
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

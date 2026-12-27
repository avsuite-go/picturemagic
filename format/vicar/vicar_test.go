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

package vicar_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/vicar"
	"github.com/avsuite-go/picturemagic/internal/formattest"
	"github.com/avsuite-go/picturemagic/raster"
)

// file returns a file with a label of 200 bytes and 5×3 pixels.
//
// Parameters:
//   - fields: the names and the values.
//   - bytes: the number of bytes of the pixels.
func file(fields string, bytes int) []byte {
	label := "LBLSIZE=200 " + fields + " LAST=1"
	return slices.Concat([]byte(label), []byte(strings.Repeat(" ", 200-len(label))), formattest.Random(bytes))
}

// suite has the files for the tests.
var suite = formattest.Suite{
	Files: []formattest.File{
		{Name: "bytes", Format: "VICAR", Data: file("FORMAT='BYTE' NL=3 NS=5", 15)},
		{Name: "half", Format: "VICAR", Data: file("FORMAT='HALF' LINES=3 NS=5", 30)},
		{Name: "half low", Format: "VICAR", Data: file("FORMAT='HALF' INTFMT='LOW' NL=3 NS=5", 30)},
		{Name: "full", Format: "VICAR", Data: file("FORMAT=\"FULL\" INTFMT=HIGH NL=3 NS=5", 60)},
		{Name: "full low", Format: "VICAR", Data: file("FORMAT=full INTFMT = 'low' NL=3 NS=5", 60)},
		{Name: "real", Format: "VICAR", Data: file("FORMAT='REAL' NL=3 NS=5", 60)},
		{Name: "real low", Format: "VICAR", Data: file("FORMAT='REAL' REALFMT='RIEEE' NL=3 NS=5", 60)},
		{Name: "double", Format: "VICAR", Data: file("FORMAT='DOUB' REALFMT='IEEE' NL=3 NS=5", 120)},
		{Name: "double low", Format: "VICAR", Data: file("FORMAT='DOUB' REALFMT='RIEEE' NL=3 NS=5", 120)},
		{Name: "fields", Format: "VICAR", Data: file("DIM=3 LIST=(1,2, 3) word OTHER_NAME = -4 'a b' EMPTY='' TASK=\"x y\" NS=5 NL=3", 20)},
		{
			Name: "records", Format: "VICAR",
			Data: slices.Concat([]byte("PDS_VERSION_ID=PDS3\r\nLBLSIZE=50\r\nLABEL_RECORDS=2\r\nNL=3\r\nNS=5\r\nEND\r\n"), formattest.Random(120)),
		},
	},
	Damaged: []formattest.File{
		{Name: "empty", Format: "VICAR"},
		{Name: "no size", Format: "VICAR", Data: file("FORMAT='BYTE'", 15)},
		{Name: "end", Format: "VICAR", Data: file("NS=5 END=1 NL=3", 15)},
		{Name: "type", Format: "VICAR", Data: file("FORMAT='COMP' NL=3 NS=5", 120)},
		{Name: "open quote", Format: "VICAR", Data: file("FORMAT='BYTE NL=3 NS=5", 15)},
		{Name: "large", Format: "VICAR", Data: file("FORMAT='BYTE' NL=300 NS=500", 15)},
		{Name: "larger", Format: "VICAR", Data: file("FORMAT='BYTE' NL=99999999999999999999 NS=99999999999", 15)},
	},
	Tolerated: []formattest.File{
		// ImageMagick reads the first sample as a part of the label.
		{Name: "no name after the size", Format: "VICAR", Data: slices.Concat([]byte("LBLSIZE=30 NL=3 NS=5          "), formattest.Random(15))},
		{Name: "short", Format: "VICAR", Data: file("FORMAT='BYTE' NL=3 NS=5", 14)},
		{Name: "short doubles", Format: "VICAR", Data: file("FORMAT='DOUB' NL=3 NS=5", 100)},
	},
	Writers: []string{"VICAR"},
	Options: []format.EncodeOptions{{}, formattest.Settings(raster.CompressionUnknown, "quantum:polarity", "min-is-white")},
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

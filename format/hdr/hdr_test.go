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

package hdr_test

import (
	"slices"
	"strings"
	"testing"

	_ "github.com/avsuite-go/picturemagic/format/hdr"
	"github.com/avsuite-go/picturemagic/internal/formattest"
)

// size is the last line before the pixels of 10×3 pixels.
const size = "-Y 3 +X 10\n"

// file returns a file with some lines before the pixels.
//
// Parameters:
//   - lines: the lines before the line with the size.
//   - pixels: the pixels.
func file(lines string, pixels ...[]byte) []byte {
	return slices.Concat([]byte("#?RADIANCE\n"+lines+size), slices.Concat(pixels...))
}

// runs is a row of 10 pixels with runs and literals.
const runs = "\x02\x02\x00\x0a" + "\x8a\x55" + "\x03abc\x87\x10" + "\x0a0123456789" + "\x84\x80\x86\x89"

const (
	rgbe = "FORMAT=32-bit_rle_rgbe\n\n"
	xyze = "FORMAT=32-bit_rle_xyze\n\n"
)

// names has all kinds of lines.
const names = `# a comment
#another comment
SOFTWARE=test program
EXPOSURE=  2.5e0
GAMMA=2.0
View without a value
PRIMARIES=0.7 0.3 0.2 0.6 0.1 0.05 0.31 0.33
Format= 32-bit_rle_rgbe
fire=1
gate=2
place=3
yes=4
y=5

`

// suite has the files for the tests.
var suite = formattest.Suite{
	Files: []formattest.File{
		{Name: "old", Format: "HDR", Data: file(rgbe, formattest.Random(120))},
		{Name: "XYZ", Format: "HDR", Data: file(xyze, formattest.Random(120))},
		{Name: "runs", Format: "HDR", Data: file(rgbe, []byte(strings.Repeat(runs, 3)))},
		{Name: "runs and then old", Format: "HDR", Data: file(rgbe, []byte(runs), formattest.Random(80))},
		{Name: "names", Format: "HDR", Data: file(names, []byte(strings.Repeat(runs, 3)), []byte("more"))},
		{Name: "RGBE", Format: "HDR", Data: slices.Concat([]byte("#?RGBE\nFORMAT=32-bit_rle_rgbe\nPRIMARIES=1 2 3\n\n-Y 2 +X 4\n"), formattest.Random(32))},
	},
	Damaged: []formattest.File{
		{Name: "empty", Format: "HDR"},
		{Name: "no format", Format: "HDR", Data: file("\n", formattest.Random(120))},
		{Name: "no size", Format: "HDR", Data: []byte("#?RADIANCE\n" + rgbe)},
		{Name: "negative size", Format: "HDR", Data: []byte("#?RADIANCE\n" + rgbe + "-Y -3 +X 3\n")},
		{Name: "other direction", Format: "HDR", Data: []byte("#?RADIANCE\n" + rgbe + "+X 3 -Y 3\n" + strings.Repeat("abcd", 9))},
		{Name: "short", Format: "HDR", Data: file(rgbe, formattest.Random(119))},
		{Name: "short run", Format: "HDR", Data: file(rgbe, []byte(runs[:20]))},
		{Name: "long run", Format: "HDR", Data: file(rgbe, []byte("\x02\x02\x00\x0a\x8b\x55"+strings.Repeat("a", 200)))},
		{Name: "long literal", Format: "HDR", Data: file(rgbe, []byte("\x02\x02\x00\x0a\x0b"+strings.Repeat("a", 200)))},
		{Name: "empty run", Format: "HDR", Data: file(rgbe, []byte("\x02\x02\x00\x0a\x00"+strings.Repeat("a", 200)))},
		{Name: "large", Format: "HDR", Data: []byte("#?RADIANCE\n" + rgbe + "-Y 99999999 +X 99999999\nabcd")},
	},
	Writers: []string{"HDR"},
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

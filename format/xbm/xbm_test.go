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

package xbm_test

import (
	"strings"
	"testing"

	_ "github.com/avsuite-go/picturemagic/format/xbm"
	"github.com/avsuite-go/picturemagic/internal/formattest"
)

// text returns a file with C source code.
func text(name, source string) formattest.File {
	return formattest.File{Name: name, Format: "XBM", Data: []byte(source)}
}

// size is the start of a file with 10×3 pixels.
const size = "#define a_width 10\n#define a_height 3\n"

// row11 has the numbers for 6 bytes, and row10 for 3 groups of 2 bytes.
const (
	row11 = "0x01, 0x02,\n 0xff,0x3, 0X55, 0xAa};\n"
	row10 = "0x0201, 0x3ff, 0xaa55 };"
)

// suite has the files for the tests.
var suite = formattest.Suite{
	Files: []formattest.File{
		text("usual", size+"static char a_bits[] = {\n"+row11),
		text("unsigned", size+"static unsigned char a_bits[] = {"+row11),
		text("const", size+"static const unsigned char a_bits[] = {"+row11),
		text("const without unsigned", size+"static const char bits[] = {"+row11),
		text("short", size+"static short a_bits[] = {\n"+row10),
		text("short with small rows", "#define a_width 5\n#define a_height 3\nstatic short a_bits[] = {\n"+row10),
		text("more lines", "/* A */\n#define a_x 5\n"+size+"#define a_hot 1\nint a;\nstatic char a_bits[] = {\n"+row11),
		text("brace in the next line", size+"static char a_BITS[] =\n"+row11),
		text("large numbers", size+"static char a_bits[] = { 0x123456789, 1, 2, 3, 4, 5 };"),
		text("ends of lines", strings.ReplaceAll(size+"static char a_bits[] = {\n"+row11, "\n", "\r\n")),
	},
	Damaged: []formattest.File{
		text("empty", ""), text("no height", "#define a_width 10\nstatic char a_bits[] = {\n"+row11),
		text("width 0", "#define a_width 0\n#define a_height 3\nstatic char a_bits[] = {\n"+row11),
		text("no bits", size), text("other variable", size+"static char a_pixels[] = {\n"+row11),
		text("short", size+"static char a_bits[] = { 1, 2, 3 };"), text("no end", size+"static char a_bits[] = { 1, 2, 3, 4, 5, 6"),
		text("letter", size+"static char a_bits[] = { 1, 2, 3, z, 5, 6 };"),
		text("large", "#define a_width 100000\n#define a_height 100000\nstatic char a_bits[] = {\n"+row11),
	},
	Writers: []string{"XBM"},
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

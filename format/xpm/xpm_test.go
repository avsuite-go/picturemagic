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

package xpm_test

import (
	"strings"
	"testing"

	_ "github.com/avsuite-go/picturemagic/format/xpm"
	"github.com/avsuite-go/picturemagic/internal/formattest"
)

// text returns a file with C source code.
func text(name, format, source string) formattest.File {
	return formattest.File{Name: name, Format: format, Data: []byte(source)}
}

// The parts of a small file.
const (
	start  = "/* XPM */\nstatic char *a[] = {\n/* size */\n\"4 2 3 1\",\n"
	colors = "\"  c #FF0000\",\n\"a c blue\",\n\"b c None\",\n"
	pixels = "\" aab\",\n\"bb a\"\n};\n"
)

// suite has the files for the tests.
var suite = formattest.Suite{
	Files: []formattest.File{
		text("transparent", "XPM", start+colors+pixels),
		text("opaque", "PM", start+strings.Replace(colors, "None", "gray", 1)+pixels),
		text("grays", "XPM", start+"\"  c grey\",\n\"a c gray 50\",\n\"b c light grey\",\n"+pixels),
		text("short digits", "XPM", start+"\"  c #F00\",\n\"a c #0A0\",\n\"b c #00F\",\n"+pixels),
		text("many digits", "XPM", start+"\"  c #F00012345678\",\n\"a c #0A0\",\n\"b c #00F\",\n"+pixels),
		text("symbolic names", "XPM", start+"\"  c red s first name\",\n\"a s second c green\",\n\"b\ts third\tm white\tc blue\",\n"+pixels),
		text("types of screens", "XPM", start+"\"  m white g gray50 c red\",\n\"a m black g4 gray70\",\n\"b m white\",\n"+pixels),
		text("no color", "XPM", start+"\"  x red\",\n\"a\",\n\"b c \",\n"+pixels),
		text("two characters", "XPM", "/* XPM */ \"4 2 3 2 1 1\",\n\"   c red\", \"ab c blue\", \"ba c white\",\n\"  abab  \", \"babaabab\" };"),
		text("three characters", "XPM", "/* XPM */ \"2 2 3 3\",\n\"    c red\", \"abc c blue\", \"ba  c white\",\n\"   abc\", \"ba abc\" };"),
		text("equal characters", "XPM", start+"\"a c red\",\n\"a c blue\",\n\"b c white\",\n\"aabb\", \"baba\"};"),
		text("more pixels", "XPM", start+colors+"\" aabbbbbb\",\n\"bb a\"\n,\"aaaa\"};\n"),
		text("before the header", "XPM", "#include \"x\"\nchar \"b\";\n"+start+colors+pixels),
		text("ends of lines", "XPM", strings.ReplaceAll(start+colors+pixels, "\n", "\r\n")),
		text("functions", "XPM", start+"\"  c rgb(1,2,3)\",\n\"a c hsl(50,50%,50%)\",\n\"b c rgb(red)\",\n"+pixels),
	},
	Damaged: []formattest.File{
		text("empty", "XPM", ""), text("no header", "XPM", "/* XPM */ static char *a[] = {\"1 2\"};"),
		text("4 characters", "XPM", "/* XPM */ \"4 2 3 4\", \"a c red\"};"), text("no width", "XPM", "/* XPM */ \"0 2 3 1\", \"a c red\"};"),
		text("no quotation mark", "XPM", start+colors+"\" aab\",\n\"bb a\n};\n"),
		text("few colors", "XPM", start+"\"a c red\"};"), text("few pixels", "XPM", start+colors+"\" aab\"};"),
		text("short row", "XPM", start+colors+"\" aa\",\n\"bb a\"\n};\n"), text("unknown characters", "XPM", start+colors+"\" axb\",\n\"bb a\"\n};\n"),
		text("unknown color", "XPM", start+strings.Replace(colors, "blue", "foo", 1)+pixels),
		text("name of a different standard", "XPM", start+strings.Replace(colors, "blue", "RebeccaPurple", 1)+pixels),
	},
	Writers: []string{"XPM", "PM", "PICON"},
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

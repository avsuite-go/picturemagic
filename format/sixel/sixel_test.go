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

package sixel_test

import (
	"testing"

	_ "github.com/avsuite-go/picturemagic/format/sixel"
	"github.com/avsuite-go/picturemagic/internal/formattest"
)

// suite has the files for the tests.
var suite = formattest.Suite{
	Files: []formattest.File{
		{Name: "colors", Format: "SIXEL", Data: []byte("\x1bP0;0;0q\"1;1;9;8#0;2;100;0;0#1;2;0;60;13#0ABC$#1???~!5n-#0B!3@\x1b\\more")},
		{Name: "transparent", Format: "SIXEL", Data: []byte("\x1bP0;1q\"1;1;9;8#4ABC$#200???~!5n-#5B!3@\x1b\\")},
		{Name: "transparent, no gaps", Format: "SIXEL", Data: []byte("\x1bP;1;q#4~~\x1b\\")},
		{Name: "8-bit controls", Format: "SIXEL", Data: []byte("\x90q#1!600~-#2!3~\x9c~~~")},
		{Name: "usual colors", Format: "SIXEL", Data: []byte("\x1bPq#0~#3~#15~#16~#17~#22~#52~#231~#232~#255~#256~#1023~#5000~#5;1;2~")},
		{Name: "hue", Format: "SIXEL", Data: []byte("\x1bPq#0;1;0;50;100~#3;1;120;30;60~#4;1;240;70;20~#5;1;300;50;0~#6;1;999;999;999~#7;1;60;40;90~#8;1;200;80;80~")},
		{Name: "spaces and unknown bytes", Format: "SIXEL", Data: []byte("\x1bPq # 1 ; 2 ; 10 ; 20 ; 30 ~\n\t! 4 @ %&(#2;7;1;1;1~\x1b[A")},
		{Name: "no pixels", Format: "SIXEL", Data: []byte("\x1bPq\x1b\\")},
		{Name: "only a size", Format: "SIXEL", Data: []byte("\x1bP0;1q\"1;1;5;4\x1b\\")},
		{Name: "large size", Format: "SIXEL", Data: []byte("\x1bPq\"1;1;700;900#1!650~---------------------------------------!700~\x1b\\")},
	},
	Damaged: []formattest.File{
		{Name: "empty", Format: "SIXEL"},
		{Name: "long run", Format: "SIXEL", Data: []byte("\x1bPq!99999999999~")},
		{Name: "large", Format: "SIXEL", Data: []byte("\x1bPq\"1;1;9999;2~")},
	},
	Writers: []string{"SIXEL"},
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

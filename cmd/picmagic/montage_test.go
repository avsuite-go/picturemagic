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

package main

import (
	"bytes"
	"io/fs"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/internal/testfonts"
)

// montageLines are the command lines for the tool "montage", one in each line. The files have different sizes.
const montageLines = `
a.ppm b.ppm c.ppm out.miff
-mode concatenate a.ppm b.ppm c.ppm out.pam
-mode concatenate -tile 2x a.ppm b.ppm c.ppm alpha.pam out.pam
-mode frame a.ppm b.ppm c.ppm out.pam
-mode frame -mode unframe a.ppm b.ppm c.ppm out.pam
-mode frame -frame 4 -mattecolor red -bordercolor blue a.ppm b.ppm out.pam
-geometry +0+0 a.ppm b.ppm c.ppm out.miff
-geometry 20x10-3+2 a.ppm b.ppm c.ppm out.pam
-geometry 50% a.ppm b.ppm out.pam
-geometry 20x20! a.ppm b.ppm out.pam
+geometry a.ppm b.ppm c.ppm out.pam
a.ppm -geometry 30x30 b.ppm out.pam
-geometry 9x9+0+0 -border 3 a.ppm b.ppm c.ppm out.pam
-geometry 9x9+0+0 a.ppm b.ppm c.ppm -borderwidth 2 -bordercolor red -tile 1x out.pam
-geometry 20x20+1+1 -frame 6 a.ppm b.ppm c.ppm out.miff
-geometry 20x20+1+1 -frame 3x7 a.ppm b.ppm c.ppm out.pam
-geometry 20x20+1+1 -frame 10x8+1+2 alpha.pam b.ppm c.ppm out.pam
-geometry 20x20+1+1 -frame 1 a.ppm b.ppm out.pam
-geometry 20x20+1+1 -frame 5 +frame a.ppm b.ppm out.pam
-geometry 20x20+1+1 -frame 5 -compose DstOut alpha.pam b.ppm out.pam
-geometry 20x20+1+1 -shadow a.ppm b.ppm c.ppm out.pam
-geometry 20x20+1+1 -shadow -background none -frame 5 a.ppm alpha.pam c.ppm out.pam
-geometry 20x20+1+1 -shadow +shadow a.ppm out.pam
-geometry 20x20+1+1 -background #ff000080 a.ppm alpha.pam c.ppm out.pam
-geometry 20x20+1+1 -background gray50 gray.pgm out.pam
-geometry 40x20+1+1 -gravity southeast a.ppm b.ppm out.pam
-geometry 40x20+1+1 a.ppm b.ppm -gravity west out.pam
-geometry 20x20+1+1 -tile 2x2+5+7 a.ppm b.ppm c.ppm out.miff
-geometry 20x20+1+1 -tile x3 a.ppm b.ppm c.ppm alpha.pam out.pam
-geometry 20x20+1+1 -tile 6x a.ppm b.ppm c.ppm out.pam
-geometry 20x20+1+1 -tile 1x2 a.ppm b.ppm c.ppm out.miff
-geometry 20x20+1+1 -tile 2x1 a.ppm b.ppm c.ppm out.pam
-geometry 20x20+1+1 -texture c.ppm a.ppm b.ppm out.pam
-geometry 20x20+1+1 -texture nofile a.ppm b.ppm out.pam
-geometry 20x20+1+1 a.ppm null: b.ppm -compose multiply out.pam
-geometry 20x20+1+1 ( a.ppm -border 3 -frame 5 ) b.ppm out.pam
-geometry 20x20+1+1 a.ppm ( -clone 0 -shadow 80x3+5+5 ) out.pam
-geometry 20x20+1+1 a.ppm b.ppm ( +clone -negate ) -clone 0 out.pam
-geometry 20x20+1+1 -scenes 1-2 a%d.ppm out.pam
-geometry 20x20+1+1 a.ppm b.ppm -negate -rotate 90 out.pam
-geometry 20x20+1+1 -scene 3 a.ppm -scene 1 b.ppm -set scene 5 out.pam
-geometry 40x40+1+1 -font font.ttf -label %f-%w a.ppm b.ppm out.miff
-geometry 40x40+1+1 -font font.ttf -label a a.ppm -label b\nc b.ppm -tile 1x out.pam
-geometry 40x40+1+1 -font font.ttf -pointsize 17 -title Hg:%f a.ppm b.ppm out.miff
-geometry 40x40+1+1 -font font.ttf -label x -title T -frame 5 -shadow -fill blue -stroke red a.ppm b.ppm out.pam
-geometry 40x40+1+1 -font font.ttf -label x -border 2 -shadow +fill -stroke green a.ppm b.ppm out.pam
-geometry +1+1 -font font.ttf -label x -tile 2x a.ppm b.ppm c.ppm out.pam
-mode foo a.ppm out.pam
-frame x a.ppm out.pam
-foo a.ppm out.pam
-tile
a.ppm
nofile out.pam
`

// TestMontage compares the tool "montage" with the C program.
func TestMontage(t *testing.T) {
	program := reftest.Find(t)
	font, err := fs.ReadFile(testfonts.Files, testfonts.TrueType)
	if err != nil {
		t.Fatal(err)
	}
	noise := func(name, size, seed string, more ...string) {
		program.Run(t, nil, append(append([]string{"-size", size, "-seed", seed, "xc:", "+noise", "random", "-depth", "8"}, more...), name)...)
	}
	sameTools(t, program, "montage", montageLines, func() {
		noise("a.ppm", "20x15", "4")
		noise("b.ppm", "10x25", "6")
		noise("c.ppm", "13x13", "7")
		noise("gray.pgm", "9x8", "5")
		noise("alpha.pam", "16x15", "8", "-alpha", "set", "-channel", "A", "+noise", "random", "+channel")
		if err := os.WriteFile("font.ttf", font, 0o600); err != nil {
			t.Fatal(err)
		}
	})
}

// overviews are command lines for the formats that put many images on a page. The character ; is between two command lines.
const overviews = `-font truetype.ttf vid:*.p?m out.miff;-font truetype.ttf -pointsize 9 -size 40x40 -background gray vid:noise.ppm out.pam;
vid:nothing*.png info:;noise.ppm red.ppm gray.pgm -extract 40x30+1+1 ashlar:out.pam;
noise.ppm red.ppm gray.pgm noise.ppm -extract 40x30+1+1 -define ashlar:best-fit=true ashlar:out;
noise.ppm red.ppm gray.pgm noise.ppm -extract 40x30+1+2 -define ashlar:tiles=2 -background none -compose multiply ashlar:out.miff;
noise.ppm red.ppm -resize 900% -font truetype.ttf -label %wx%h -extract 90x90+5+5 ashlar:out.miff`

// init adds the command lines for [overviews] to the comparison with the C program.
func init() {
	for text := range strings.SplitSeq(overviews, ";") {
		lines = append(lines, strings.Fields(text))
	}
}

// TestBooklet compares the sheets of a small book with the C program.
func TestBooklet(t *testing.T) {
	program := reftest.Find(t)
	t.Chdir(t.TempDir())
	args := []string{"-seed", "3", "-size", "9x12"}
	for range 10 {
		args = append(args, "gradient:red-blue")
	}
	args = append(args, "gradient:#f008-#0f0", "-extent", "9x13", "pocketmod:a.pdf")
	names := regexp.MustCompile(`D:\d{14}|/Im\d`) // ImageMagick gives the same name to the pictures of all sheets.
	read := func() []byte {
		data, err := os.ReadFile("a.pdf")
		if err != nil {
			t.Fatal(err)
		}
		return names.ReplaceAll(data, nil)
	}
	program.Run(t, nil, args...)
	want := read()
	var stderr bytes.Buffer
	if code := run(args, strings.NewReader(""), &stderr, &stderr); code != 0 {
		t.Fatalf("the result is %d: %s", code, &stderr)
	}
	if got := read(); !bytes.Equal(got, want) {
		t.Errorf("the files with %d and %d bytes are different", len(got), len(want))
	}
}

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
	"encoding/binary"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/avsuite-go/picturemagic/internal/reftest"
)

// clippedOperations are the operations that change the area of an image. The character ; is between two operations.
const clippedOperations = `+repage;-extent 30x25-5-3;-gravity center -extent 9x12;-compose copy -extent 30x25-5-3;-trim;-trim +repage;-crop 9x9+3+3;-crop 9x9+3+3 +repage;
-resize 50%;-flip`

// init adds the command lines for the paths of Photoshop to the comparison with the C program.
func init() {
	profile := reftest.Paths()
	const width, height, edge = 20, 16, 2
	var pixels strings.Builder
	for i := range width * height {
		if x, y := i%width, i/width; x < edge || y < edge || x >= width-edge || y >= height-2*edge {
			pixels.WriteString("\xff\xff\xff")
		} else {
			fmt.Fprintf(&pixels, "%c%c%c", x*6, y*7, 40)
		}
	}
	sources["paths.miff"] = fmt.Sprintf("id=ImageMagick version=1.0\nclass=DirectClass colors=0\ncolumns=%d rows=%d depth=8\ncolorspace=sRGB\n"+
		"profile=8bim\n\f\n:\x1a%s%s%s", width, height, binary.BigEndian.AppendUint32(nil, uint32(len(profile))), profile, &pixels)
	names := []string{"#1", "#2", "#3", "#0", "", "first PATH", "ärger", "\x8arger", "#2\nPS", "#1\nps", "ärger\nSVG"}
	for _, name := range names {
		lines = append(lines, []string{"paths.miff", "-format", "%[8BIM:1999,2998:" + name + "]", "info:"})
	}
	for _, key := range []string{"1999,2998", "2001,2001", "1005,1005", "2999,2999", "2999,2999:#1", "3000,3001", "1999", "x,y"} {
		lines = append(lines, []string{"paths.miff", "-format", "%[8bim:" + key + "]", "info:"})
	}
	for operation := range strings.SplitSeq(clippedOperations, ";") {
		lines = append(lines, slices.Concat([]string{"paths.miff"}, strings.Fields(operation),
			[]string{"-format", "%[8BIM:1999,2998:#1]%[8BIM:1999,2998:#2]", "info:"}))
	}
	lines = append(lines, []string{"paths.miff", "-clip-path", "#3", "out.pam"}, []string{"paths.miff", "+clip-path", "none", "out.pam"})
}

// TestClip compares the options -clip and -clip-path with a mask from the C program. The C program for the tests cannot read SVG
// images. Thus the test gives it the path as a command of the option -draw.
func TestClip(t *testing.T) {
	program := reftest.Find(t)
	t.Chdir(t.TempDir())
	if err := os.WriteFile("paths.miff", []byte(sources["paths.miff"]), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, operation := range strings.Split(clippedOperations, ";") {
		area := append([]string{"paths.miff"}, append(strings.Fields(operation), "+repage")...)
		for _, clip := range [][]string{{"-clip"}, {"-clip-path", "#2"}, {"-clip-path", "ärger"}, {"+clip-path", "#2"}} {
			name := "#1"
			if len(clip) > 1 {
				name = clip[1]
			}
			svg := string(program.Run(t, nil, append(slices.Clone(area), "-format", "%[8BIM:1999,2998:"+name+"]", "info:")...))
			_, path, _ := strings.Cut(svg, ` d="`)
			path, _, _ = strings.Cut(path, `"`)
			mask := slices.Concat(area, strings.Fields("+profile * -alpha off -fill white -colorize 100 -fill black -stroke black -strokewidth 0 -draw"),
				[]string{"stroke-antialias 0 fill-rule evenodd path '" + path + "'"})
			if clip[0] != "+clip-path" {
				mask = append(mask, "-negate")
			}
			program.Run(t, nil, append(mask, "mask.miff")...)
			program.Run(t, nil, slices.Concat(area, strings.Fields("-write-mask mask.miff -negate want.ppm"))...)
			var stderr strings.Builder
			if code := run(slices.Concat(area, clip, []string{"-negate", "got.ppm"}), strings.NewReader(""), &strings.Builder{}, &stderr); code != 0 {
				t.Fatalf("%s %s: %s", operation, clip, &stderr)
			}
			got, _ := os.ReadFile("got.ppm")
			if want, err := os.ReadFile("want.ppm"); err != nil || string(got) != string(want) {
				t.Errorf("%s %s: the result is different from the mask of the C program", operation, clip)
			}
		}
	}
}

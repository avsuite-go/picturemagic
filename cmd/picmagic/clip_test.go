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
	"slices"
	"strings"

	"github.com/avsuite-go/picturemagic/internal/reftest"
)

// clippedOperations are the operations that change the area of an image. The character ; is between two operations.
const clippedOperations = `+repage;-extent 30x25-5-3;-extent 9x12+5+2;-compose copy -extent 30x25-5-3;-trim;-trim +repage;-crop 9x9+3+3;-crop 9x9+3+3 +repage;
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
			fmt.Fprintf(&pixels, "%c%c%c", x*6, y*y, 40+x)
		}
	}
	sources["paths.miff"] = fmt.Sprintf("id=ImageMagick version=1.0\nclass=DirectClass colors=0\ncolumns=%d rows=%d depth=8\ncolorspace=sRGB\n"+
		"profile=8bim\n\f\n:\x1a%s%s%s", width, height, binary.BigEndian.AppendUint32(nil, uint32(len(profile))), profile, &pixels)
	names := []string{"#1", "#2", "#3", "#0", "", "first PATH", "ärger", "\x8arger", "#2\nPS", "#1\nps", "ärger\nSVG"}
	for _, name := range names {
		lines = append(lines, []string{"paths.miff", "-format", "%[8BIM:1999,2998:" + name + "]", "info:"})
	}
	for _, key := range []string{"1999,2998", "2001,2001", "1036,1036", "2999,2999", "2999,2999:#1", "3000,3001", "1999", "x,y"} {
		lines = append(lines, []string{"paths.miff", "-format", "%[8bim:" + key + "]", "info:"})
	}
	for operation := range strings.SplitSeq(clippedOperations, ";") {
		lines = append(lines, slices.Concat([]string{"paths.miff"}, strings.Fields(operation),
			[]string{"-format", "%[8BIM:1999,2998:#1]%[8BIM:1999,2998:#2]", "info:"}))
		for _, clip := range [][]string{{"-clip"}, {"-clip-path", "#2"}, {"-clip-path", "ärger"}, {"+clip-path", "#2"}} {
			lines = append(lines, slices.Concat([]string{"paths.miff"}, strings.Fields(operation), clip, []string{"-negate", "out.miff"}))
		}
	}
	for _, output := range []string{"-verbose info:", "json:", "yaml:", "-trim +repage json:", "-set comment a -verbose info:"} {
		lines = append(lines, append([]string{"paths.miff"}, strings.Fields(output)...))
	}
	lines = append(lines, []string{"paths.miff", "-clip-path", "#3", "out.pam"}, []string{"paths.miff", "+clip-path", "none", "out.pam"})
}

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
	"slices"
	"strings"
)

// frames are the options for the comparison of frames and of images side by side. The character ; is between two command lines. Each
// command line operates on more than one file.
const frames = `-border 3;-border 3x2;-border 50%;-border 0;-border foo;-bordercolor red -border 2x3;-bordercolor none -border 2;-bordercolor #ff000080 -border 2;
-compose copy -bordercolor red -border 2;-repage 20x20+3+2 -border 2;-channel R -bordercolor red -border 2;-alpha deactivate -border 2;
-frame 5;-frame 6x5+2+1;-frame 6x5+6+0;-frame 6x5+2+4;-frame 6x5-1+2;-mattecolor red -bordercolor blue -frame 6x7+2+2;
-mattecolor #00ff0040 -bordercolor none -frame 6x7+2+2;-mattecolor blue -compose src -frame 6x7+3+1;-append;+append;noise.ppm -append;gray.pgm +append;
noise.ppm red.ppm -gravity center -append;noise.ppm red.ppm -gravity southeast -background red +append;-background #ff000040 noise.ppm -append;
-repage 20x20+3+3 gray.pgm -append;-alpha copy noise.ppm -append;-smush 1;noise.ppm -smush 0;noise.ppm +smush 2;gray.pgm -smush -1;
( noise.ppm -alpha copy -channel A -threshold 40% ) -gravity center +smush 0;noise.ppm +smush foo`

// frameLines returns the command lines for [frames].
func frameLines() [][]string {
	var lines [][]string
	for text := range strings.SplitSeq(frames, ";") {
		for _, input := range []string{"noise.ppm", "gray.pgm", "pair.pam"} {
			lines = append(lines, slices.Concat([]string{input}, strings.Fields(text), []string{"-write", "out%d.pam", "-format", "%wx%h %g %A|", "info:"}))
		}
	}
	return lines
}

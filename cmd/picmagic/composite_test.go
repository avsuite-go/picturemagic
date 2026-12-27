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

package main

import (
	"testing"

	"github.com/avsuite-go/picturemagic/internal/reftest"
)

// compositeLines are the command lines for the tool "composite", one in each line. The file b.ppm is larger than a.ppm and alpha.pam. The
// files b.ppm and c.ppm have the same size.
const compositeLines = `
a.ppm b.ppm out.pam
-geometry +2+1 a.ppm b.ppm out.pam
a.ppm b.ppm -geometry +2+1 out.pam
-geometry 50% a.ppm b.ppm out.pam
-geometry 3x3+2+2 a.ppm b.ppm out.pam
a.ppm -geometry 3x3+2+2 b.ppm out.pam
-gravity southeast -geometry +1+2 alpha.pam b.ppm out.pam
-blend 30 a.ppm b.ppm out.pam
-blend 30x20 -gravity center a.ppm b.ppm out.pam
-blend 30 +blend a.ppm b.ppm out.pam
-compose blend -define compose:args=30 a.ppm b.ppm out.pam
-compose blend a.ppm b.ppm out.pam
-compose multiply alpha.pam b.ppm out.pam
-compose src -define compose:clip-to-self=true a.ppm b.ppm out.pam
-compose src a.ppm b.ppm out.pam
-compose multiply +compose alpha.pam b.ppm out.pam
-displace 3x3 a.ppm b.ppm out.pam
-dissolve 30 alpha.pam b.ppm out.pam
-watermark 30x20 a.ppm b.ppm out.pam
-tile a.ppm b.ppm out.pam
-tile -compose plus alpha.pam b.ppm out.pam
-tile +tile a.ppm b.ppm out.pam
-stereo +1+1 b.ppm c.ppm out.pam
-stereo 2 c.pam b.ppm out.pam
-stegano 3 a.ppm b.ppm out.pam
-stegano 0 b.ppm c.pam out.pam
-stegano 5 b.ppm a.ppm out.pam
-stegano 5 b.ppm gray.pgm out.pam
-channel R -compose copy a.ppm b.ppm out.pam
a.ppm b.ppm c.ppm out.pam
-geometry +2+2 alpha.pam b.ppm c.pam out.pam
-compose multiply b.ppm c.ppm b.ppm out.pam
a.ppm -resize 50% b.ppm out.pam
-swap 0,1 a.ppm b.ppm out.pam
( a.ppm -negate ) b.ppm out.pam
-verbose a.ppm b.ppm out.pam
-identify a.ppm b.ppm out.pam
-format %w a.ppm b.ppm out.pam
-list metric
a.ppm b.ppm
a.ppm
a.ppm null: out.pam
a.ppm nofile out.pam
-compose foo a.ppm b.ppm out.pam
-blend x a.ppm b.ppm out.pam
-delete 0 a.ppm b.ppm out.pam
-foo a.ppm b.ppm out.pam
`

// TestComposite compares the tool "composite" with the C program.
func TestComposite(t *testing.T) {
	program := reftest.Find(t)
	noise := func(name, size, seed string, more ...string) {
		program.Run(t, nil, append(append([]string{"-size", size, "-seed", seed, "xc:", "+noise", "random", "-depth", "8"}, more...), name)...)
	}
	sameTools(t, program, "composite", compositeLines, func() {
		alpha := []string{"-alpha", "set", "-channel", "A", "+noise", "random", "+channel"}
		noise("a.ppm", "6x5", "4")
		noise("b.ppm", "12x10", "6")
		noise("c.ppm", "12x10", "7")
		noise("alpha.pam", "6x5", "8", alpha...)
		noise("c.pam", "12x10", "9", alpha...)
	})
}

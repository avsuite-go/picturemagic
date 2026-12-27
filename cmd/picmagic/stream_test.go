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

// streamLines are the command lines for the tool "stream", one in each line. The names of the files show their channels.
const streamLines = `
color.ppm out.raw
alpha.miff out.raw
-map bgr color.ppm out.raw
-map rgba alpha.miff out.raw
-map AOP color.ppm out.raw
-map gbip -storage-type short alpha.miff out.raw
-map rgba -storage-type long alpha.miff out.raw
-map rgbai -storage-type longlong alpha.miff out.raw
-map rgbao -storage-type float alpha.miff out.raw
-map irgb -storage-type double alpha.miff out.raw
-map iargb -storage-type quantum alpha.miff out.raw
-map rgba -storage-type quantum gray.miff out.raw
-map cmyk -storage-type short ink.miff out.raw
-map rgbi ink.miff out.raw
-storage-type float -define quantum:minimum=1 color.ppm out.raw
-storage-type float -define quantum:scale=3 color.ppm out.raw
-storage-type double -define quantum:minimum=-2 -define quantum:maximum=2 color.ppm out.raw
-extract 3x2+1+1 color.ppm out.raw
-extract 3x2 color.ppm out.raw
-extract 3x3-1-1 color.ppm out.raw
-extract 3x3+9+9 color.ppm out.raw
-extract 50% color.ppm out.raw
-extract 3x2+1+1 color.ppm alpha.miff out.raw
color.ppm[2x2+1+1] out.raw
color.ppm[3x3] out.raw
color.ppm -map bgr out.raw
color.ppm -map bgr color.ppm out.raw
-colorspace gray color.ppm out.raw
-verbose color.ppm out.raw
-identify color.ppm out.raw
color.ppm -
-map cmyk color.ppm nodir/out.raw
-map foo color.ppm nodir/out.raw
-storage-type foo color.ppm nodir/out.raw
-resize 50% color.ppm nodir/out.raw
( color.ppm nodir/out.raw
nofile nodir/out.raw
color.ppm nodir/out.raw
color.ppm
`

// TestStream compares the tool "stream" with the C program. After an error, the port does not make a file, but the C program does. Thus the
// command lines with an error write to a directory that is not there.
func TestStream(t *testing.T) {
	program := reftest.Find(t)
	sameTools(t, program, "stream", streamLines, func() {
		noise := []string{"-size", "6x5", "-seed", "4", "xc:", "+noise", "random"}
		alpha := append(noise[:len(noise):len(noise)], "-alpha", "set", "-channel", "A", "+noise", "random", "+channel")
		program.Run(t, nil, append(noise[:len(noise):len(noise)], "-depth", "8", "color.ppm")...)
		program.Run(t, nil, append(alpha, "-depth", "16", "alpha.miff")...)
		program.Run(t, nil, "alpha.miff", "-colorspace", "gray", "gray.miff")
		program.Run(t, nil, "alpha.miff", "-alpha", "off", "-colorspace", "cmyk", "ink.miff")
	})
}

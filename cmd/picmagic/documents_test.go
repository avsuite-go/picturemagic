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

import "os"

// documentLines are command lines that write PostScript and PDF documents.
const documentLines = `noise.ppm -page A4 out.ps
noise.ppm -page letter+10+20 -gravity center out.eps
-page letter noise.ppm gray.pgm out.ps3
noise.ppm -density 144 -units PixelsPerInch -label '%w x %h' -pointsize 20 out.ps2
noise.ppm -density 100x50 -compress jpeg out.eps3
gray.pgm -type bilevel -compress group4 out.ps3
gray.pgm out.epi
noise.ppm gray.pgm out.eps
noise.ppm gray.pgm -page A4 -set label '%f' -compress lzw -define pdf:create-epoch=1 -define pdf:modify-epoch=1 out.pdf
noise.ppm -compress rle -define pdf:create-epoch=1 -define pdf:modify-epoch=1 pdfa:out.pdf`

// init adds the command lines for the documents, and sets the time that is in them.
func init() {
	os.Setenv("SOURCE_DATE_EPOCH", "1234567890")
	lines = append(lines, quoted(documentLines)...)
}

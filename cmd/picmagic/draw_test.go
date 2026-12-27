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

import "strings"

// drawLines are command lines for the options that draw something. An argument with spaces has quotation marks.
const drawLines = `noise.ppm -resize 30x20! -draw 'fill red circle 15,10 15,3' out.pam
noise.ppm -resize 30x20! -fill blue -stroke yellow -strokewidth 2.5 -draw 'rectangle 5,5 20,15' out.pam
gray.pgm -resize 30x20! -draw 'rectangle 5,5 20,15' -format %[channels] -write info: out.pam
gray.pgm -resize 30x20! +antialias -stroke gray -draw 'fill none circle 15,10 15,3' out.pam
noise.ppm -resize 30x20! -tile gray.pgm -draw 'rectangle 5,5 20,15' out.pam
noise.ppm -resize 30x20! -fill gray.pgm -draw 'rectangle 5,5 20,15' out.pam
noise.ppm -resize 30x20! -fill red -tile gray.pgm +tile -draw 'rectangle 5,5 20,15' out.pam
noise.ppm -resize 30x20! -fill red -fill gray.pgm +tile -draw 'rectangle 5,5 20,15' out.pam
noise.ppm -resize 30x20! -tile gray.pgm -fill red -draw 'rectangle 5,5 20,15' out.pam
noise.ppm -resize 30x20! -stroke gray.pgm -strokewidth 5 -draw 'rectangle 5,5 20,15' out.pam
noise.ppm -resize 30x20! -stroke gray.pgm +stroke -draw 'rectangle 5,5 20,15' out.pam
noise.ppm -resize 30x20! +fill -draw 'rectangle 5,5 20,15' out.pam
noise.ppm -resize 30x20! -fill nothing.png -draw 'rectangle 5,5 20,15' out.pam
noise.ppm -tile nothing.png out.pam
noise.ppm -resize 30x20! -affine 0.5,0.3,-0.2,1.5,3 -draw 'rectangle 5,5 20,15' out.pam
noise.ppm -resize 30x20! -affine 2,0,0,2 +affine -draw 'rectangle 5,5 20,15' out.pam
noise.ppm -resize 30x20! -gravity center -draw 'image over 1,2 0,0 gray.pgm' out.pam
noise.ppm -resize 30x20! -draw 'image multiply 1,2 9,9 "gray.pgm"' out.pam
noise.ppm -draw 'image over 1,2 0,0 nothing.png' out.pam
noise.ppm -draw 'image over 1,2 0,0 xc:red' out.pam
noise.ppm -draw 'bogus' out.pam
noise.ppm -draw '' out.pam
noise.ppm -draw @nothing.txt out.pam
noise.ppm -resize 30x20! -bordercolor red -fuzz 30% -draw 'fill blue color 9,9 filltoborder' out.pam
noise.ppm -resize 30x20! -draw 'fill blue color 9,9 floodfill' -fuzz 20% -draw 'fill lime color 1,1 replace' out.pam
noise.ppm -resize 30x20! ( +clone -draw 'fill blue point %w,%h point 3,%h point 3,3' ) -append out.pam
noise.ppm -resize 30x20! -fuzz 40% -fill red -floodfill +5+5 gray50 out.pam
noise.ppm -resize 30x20! -fuzz 40% -fill '#f008' +floodfill +5+5 red out.pam
noise.ppm -resize 30x20! -fuzz 40% -floodfill +5+5 gray50 out.pam
noise.ppm -resize 30x20! -fuzz 90% -channel R -fill red -floodfill 0x0+5+5 gray50 out.pam
noise.ppm -resize 30x20! -fuzz 90% -tile gray.pgm -floodfill +5+5 gray50 out.pam
noise.ppm -floodfill +50+5 gray50 out.pam
noise.ppm -floodfill zz gray50 out.pam
noise.ppm -floodfill +0+0 nothing out.pam
noise.ppm -resize 30x20! -vignette 0x2 out.ppm
noise.ppm -resize 30x20! -background red -vignette 0x2+10%+5% out.ppm
gray.pgm -resize 30x20! -vignette 2+1+1 out.pgm
noise.ppm -vignette zz out.ppm`

// quoted returns the command lines of a text. An argument with spaces has quotation marks.
//
// Parameters:
//   - text: the command lines, with one in each line.
func quoted(text string) (list [][]string) {
	for line := range strings.Lines(text) {
		var args []string
		for i, part := range strings.Split(strings.TrimSpace(line), "'") {
			if i&1 == 0 {
				args = append(args, strings.Fields(part)...)
			} else {
				args = append(args, part)
			}
		}
		list = append(list, args)
	}
	return list
}

// init adds the command lines for the drawings.
func init() { lines = append(lines, quoted(drawLines)...) }

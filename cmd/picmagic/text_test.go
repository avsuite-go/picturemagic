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
	"io/fs"

	"github.com/avsuite-go/picturemagic/internal/testfonts"
)

// textLines are command lines for the options and formats that write texts. An argument with spaces has quotation marks.
const textLines = `noise.ppm -resize 60x40! -font truetype.ttf -annotate +5+20 Hamburg out.pam
noise.ppm -resize 60x40! -font opentype.otf -pointsize 20 -gravity center -fill yellow -stroke red -annotate 30x20+4+5 'AV %w\nof' out.pam
gray.pgm -resize 60x40! -font type1.pfb -undercolor pink -gravity southeast -annotate 0 'Ham burg' -format %[channels] -write info: out.pam
noise.ppm -resize 60x40! -font truetype.ttf -tile gray.pgm -annotate +5+20 Hamburg out.pam
noise.ppm -resize 60x40! -font truetype.ttf -kerning 3 -interword-spacing 5 -interline-spacing 4 -annotate +5+10 'A B\nC' out.pam
noise.ppm -resize 60x40! -font truetype.ttf -kerning 3 +kerning -undercolor red +undercolor -pointsize 20 +pointsize -annotate +5+10 'A B' out.pam
noise.ppm -resize 60x40! -font truetype.ttf -set type:hinting off -annotate +5+20 Hamburg out.pam
noise.ppm -resize 60x40! -font truetype.ttf +antialias -annotate +5+20 Hamburg out.pam
noise.ppm -resize 60x40! -font truetype.ttf -render -annotate +5+20 Hamburg out.pam
noise.ppm -resize 60x40! -font truetype.ttf +render -annotate +5+20 Hamburg out.pam
noise.ppm -resize 60x40! -font truetype.ttf -direction right-to-left -annotate +5+20 Hamburg out.pam
noise.ppm -resize 60x40! -font truetype.ttf -encoding Symbol -annotate +5+20 Hamburg out.pam
noise.ppm -resize 60x40! -font truetype.ttf -encoding AppleRoman -annotate +5+20 Hamburg out.pam
noise.ppm -resize 60x40! -font truetype.ttf -define text:max-glyphs=3 -annotate +5+20 Hamburg out.pam
noise.ppm -resize 60x40! -font truetype.ttf -define text:max-glyphs=3 -draw 'fill red point 3,3 text 5,20 Hamburg point 9,9' out.pam
noise.ppm -resize 60x40! -font red.ppm -annotate +5+20 Hamburg out.pam
noise.ppm -resize 60x40! -font truetype.ttf -annotate zz Hamburg out.pam
noise.ppm -resize 60x40! -font truetype.ttf -annotate 0 '' out.pam
noise.ppm -resize 60x40! -font truetype.ttf -annotate +5+20 @kernel.txt out.pam
noise.ppm -resize 60x40! -font nothing.ttf -font truetype.ttf -draw 'text 5,20 "Hamburg %w"' out.pam
noise.ppm -resize 60x40! -draw 'font truetype.ttf font-size 20 text 5,20 "Hamburg"' out.pam
pair.pam -font truetype.ttf -annotate +0+0 %s out.pam
-font truetype.ttf label:Hamburg out.pam
-font truetype.ttf -size 90x label:Hamburg -format '%[label] %[label:pointsize] %g' -write info: out.pam
-font truetype.ttf -size 90x40 -gravity east 'label:%w of %h' -format %[label] -write info: out.pam
-font truetype.ttf -background none -fill blue 'label:Ham\nburg' out.pam
-font truetype.ttf -style italic -weight 700 -label other -page 80x80+3+3 label:Hamburg -format '%[label] %g' -write info: out.pam
-font truetype.ttf label: out.pam
-font truetype.ttf label:@kernel.txt out.pam
-font truetype.ttf -size 60x 'caption:Hamburg of AVATAR' -format '%[caption] %[caption:pointsize] %[caption:lines] %g' -write info: out.pam
-font truetype.ttf -size 60x40 -precision 9 'caption:Hamburg of AVATAR' -format '%[caption:pointsize] %[caption:lines]' -write info: out.pam
-font truetype.ttf -size 60x40 -define caption:max-pointsize=9 -word-break break-word 'caption:Hamburg of AVATAR' out.pam
-font truetype.ttf -pointsize 14 -gravity center -size 60x60 'caption:Hamburg of AVATAR' out.pam
-font truetype.ttf -page 90x50+5+5 text:kernel.txt -format '%g %n' -write info: out.pam
-font truetype.ttf -page 90x50+5+5 -texture gray.pgm text:kernel.txt out.pam
-font truetype.ttf -page 90x50+5+5 -texture nothing.pgm text:kernel.txt out.pam
-font truetype.ttf -density 36 text:kernel.txt -format '%g %x' -write info: out.pam
truetype.ttf -format '%m %wx%h' -write info: out.pam
-background navy -fill yellow type1.pfb out.pam
ttf:nothing.ttf out.pam`

// init adds the command lines for the texts, and the fonts for them.
func init() {
	for _, name := range []string{testfonts.TrueType, testfonts.OpenType, testfonts.Type1} {
		data, err := fs.ReadFile(testfonts.Files, name)
		if err != nil {
			panic(err)
		}
		sources[name] = string(data)
	}
	lines = append(lines, quoted(textLines)...)
}

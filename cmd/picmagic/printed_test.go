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

// printed are the command lines for the formats that print an image or make a picture of its colors. The character ; is between two
// command lines.
const printed = `noise.ppm txt:;red.ppm out.txt;gray.pgm out.txt;pair.pam txt:;pair.pam +adjoin out%d.txt;pair.pam -precision 3 txt:-;noise.ppm -depth 16 txt:;
noise.ppm -colorspace cmyk txt:;noise.ppm -colorspace lab txt:;noise.ppm -colorspace hsl txt:;gray.pgm -colorspace lineargray txt:;
noise.ppm -channel G txt:;noise.ppm -channel RB txt:;pair.pam -channel A txt:;noise.ppm -set colorspace gray txt:;noise.ppm -type palette txt:;
noise.ppm -resize 3x3 -depth 16 txt:;xc:red txt:;xc:none txt:;noise.ppm out.sparse-color;noise.ppm sparse-color:;pair.pam sparse-color:;
gray.pgm sparse-color:;noise.ppm -colorspace cmyk sparse-color:;noise.ppm -resize 3x3 -precision 4 sparse-color:;
txt:kernel.txt info:;out.txt info:;
noise.ppm histogram:out.ppm;noise.ppm histogram:out.miff;gray.pgm histogram:out.pgm;gray.pgm histogram:out.ppm;pair.pam histogram:out.pam;
pair.pam[0] histogram:out.miff;red.ppm histogram:out;red.ppm histogram:out.histogram;red.ppm histogram:-;red.ppm out.histogram;
noise.ppm -density 300x20 histogram:out.ppm;noise.ppm -density 100x20 histogram:out.ppm;noise.ppm -density 100 histogram:out.ppm;
noise.ppm -density 0x0 histogram:out.ppm;noise.ppm -channel G histogram:out.ppm;noise.ppm -channel RB histogram:out.ppm;
noise.ppm -format %w histogram:out.ppm;noise.ppm -define histogram:unique-colors=true histogram:out.ppm;noise.ppm histogram:info:;
noise.ppm -resize 40x40 histogram:out.ppm;noise.ppm -resize 40x40 -define histogram:unique-colors=true histogram:out.ppm;
noise.ppm -resize 40x40 -define histogram:unique-colors=false histogram:out.miff;noise.ppm -colorspace cmyk histogram:out.pam;
noise.ppm -page 20x30+1+2 histogram:out.miff;noise.ppm -type palette histogram:out.ppm;noise.ppm -verbose histogram:out.ppm;
noise.ppm -precision 3 -depth 16 -resize 3x3 histogram:out.ppm;noise.ppm -write histogram:out.ppm info:;red.ppm gray.pgm histogram:out.ppm;
red.ppm gray.pgm histogram:out%d.ppm;red.ppm ppm:;red.ppm +repage out.miff;red.ppm -repage 0x0+3-4 out.miff;red.ppm out.hald;red.ppm out.r;
xc:red -verbose out.ppm;red.ppm red.ppm -verbose out%d.ppm;xc:red xc:blue -verbose out.pam;red.ppm -resize 3x3 -verbose out.ppm;red.ppm -verbose out.txt;red.ppm out.gradient`

// init adds the command lines for [printed] to the comparison with the C program.
func init() {
	for text := range strings.SplitSeq(printed, ";") {
		lines = append(lines, strings.Fields(text))
	}
}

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

// generated are the command lines for the images that the program makes. The character ; is between two command lines.
const generated = `-size 6x5 gradient: out.ppm;-size 6x5 gradient:red-blue out.ppm;-size 6x5 gradient:none-blue out.pam;-size 6x5 gradient:zork out.ppm;
-size 6x5 -define gradient:direction=east gradient:red-lime out.ppm;-size 6x5 -define gradient:angle=20 gradient:red-lime out.ppm;
-size 6x5 radial-gradient:red-rgba(1,2,3,0.4) out.pam;-size 6x5 -define gradient:extent=ellipse radial-gradient: out.pgm;gradient: info:;
-size 6x5 -seed 4 plasma:red-blue out.ppm;-size 9x9 -seed 4 plasma:fractal out.ppm;-size 9x9 -seed 0x fractal: out.ppm;
-size 6x5 gradient:red-blue -verbose info:;
-size 20x9 pattern:bricks out.ppm;-size 20x9 -background red pattern:CheckerBoard out.ppm;-size 20x9 -background none pattern:circles out.pam;
-size 20x9 -background rgba(1,2,3,0.5) pattern:gray50 out.pam;-size 20x9 -compose multiply -background red pattern:hexagons out.ppm;
-size 20x9 -tile-offset +3+2 pattern:octagons out.ppm;-size 20x9 -tile-offset -3-2 pattern:octagons out.ppm;pattern:zork info:;
pattern:left30 out.pbm;pattern:checkerboard out.ppm;-size 9x7 tile:noise.ppm out.ppm;-size 9x7 tile:gray.pgm out.pgm;-size 9x7 tile:pair.pam out.pam;
-size 9x7 -tile-offset +1+2 tile:noise.ppm out.ppm;-size 9x7 -tile-offset -1-9 tile:noise.ppm out.ppm;-size 9x7 -tile-offset +1+2 tile:pair.pam out.pam;
-size 9x7 -compose src tile:pair.pam[0] out.pam;-size 2x2 tile:noise.ppm out.ppm;-size 9x7 tile:pattern:bricks info:;-size 9x7 tile:xc:red info:;
-size 9x7 ( tile:gradient:red-blue ) out.ppm;-size 9x7 -compose copy tile:pair.pam out.pam;-size 9x7 -compose plus tile:noise.ppm out.ppm;
tile:noise.ppm info:;-size 9x7 tile: info:;-size 9x7 tile:tile:noise.ppm info:;-size 9x7 tile:no.ppm info:;-verbose -size 9x7 tile:noise.ppm null:;
hald:2 out.ppm;hald:3 -verbose info:;hald:7 out.ppm;hald: -format %wx%h info:;hald:1x info:;hald:257 info:;-scene 2 hald:5 out.ppm;-scene 2 hald:5 info:;
noise.ppm hald:4 -hald-clut out.ppm;red.ppm -tile-offset +2-3 -verbose info:`

// init adds the command lines for [generated] to the comparison with the C program.
func init() {
	for text := range strings.SplitSeq(generated, ";") {
		lines = append(lines, strings.Fields(text))
	}
}

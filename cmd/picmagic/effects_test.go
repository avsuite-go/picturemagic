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

// effectLines are command lines for the picture effects. The character | is between two command lines.
const effectLines = `noise.ppm -swirl 60 out.ppm|noise.ppm -swirl zz out.ppm|noise.ppm -swirl x3 out.ppm|noise.ppm -interpolate nearest -swirl 60 out.ppm|noise.ppm -background none -swirl 60 out.pam|
gray.pgm -implode 0.4 out.pgm|noise.ppm -implode zz out.ppm|noise.ppm -virtual-pixel black -implode -2 out.ppm|noise.ppm -wave 5x20 out.ppm|noise.ppm -wave 5 out.ppm|noise.ppm -wave zz out.ppm|
gray.pgm -background blue -wave 4x10 out.pam|noise.ppm -limit thread 1 -seed 3 -spread 2 out.ppm|noise.ppm -spread zz out.ppm|
noise.ppm -blue-shift 1.2 out.ppm|noise.ppm +blue-shift out.ppm|gray.pgm -blue-shift 2 out.pgm|noise.ppm -blue-shift zz out.ppm|
noise.ppm -charcoal 1 out.pgm|noise.ppm -charcoal 0x2 out.pgm|noise.ppm -charcoal zz out.pgm|noise.ppm -limit thread 1 -seed 3 -sketch 0x3+120 out.ppm|noise.ppm -sketch zz out.ppm|
noise.ppm -shade 30x30 out.ppm|noise.ppm +shade 30x30 out.ppm|noise.ppm -shade 30 out.ppm|noise.ppm -raise 1 out.ppm|noise.ppm -resize 20x20! +raise 3x5 out.ppm|noise.ppm -raise 3 out.ppm|noise.ppm +raise 3x5 out.ppm|noise.ppm -raise 1000 out.ppm|noise.ppm -raise zz out.ppm|
noise.ppm -raise 10% out.ppm|noise.ppm -paint 2 out.ppm|noise.ppm -paint x1 out.ppm|noise.ppm -paint zz out.ppm|noise.ppm -enhance out.ppm|pair.pam -enhance out.pam|
noise.ppm -motion-blur 0x4+30 out.ppm|noise.ppm -motion-blur 5 out.ppm|noise.ppm -motion-blur zz out.ppm|noise.ppm -rotational-blur 10 out.ppm|noise.ppm -rotational-blur zz out.ppm|
noise.ppm -shadow 80x2+3+5 -format %wx%h%O%W,%H -write info: out.pam|gray.pgm -background red -shadow 50 -format %wx%h%O%W,%H -write info: out.pam|noise.ppm -shadow zz out.ppm|noise.ppm -shadow x1 out.pam|
noise.ppm -selective-blur 0x1+20% out.ppm|noise.ppm -selective-blur 2 out.ppm|noise.ppm -selective-blur zz out.ppm|noise.ppm -bilateral-blur 3 out.ppm|noise.ppm -bilateral-blur 3x5+40+2 out.ppm|
noise.ppm -bilateral-blur zz out.ppm|noise.ppm -bilateral-blur -3 out.ppm|noise.ppm -despeckle out.ppm|gray.pgm -despeckle out.pgm|noise.ppm -kuwahara 2 out.ppm|noise.ppm -kuwahara 1x2 out.ppm|noise.ppm -kuwahara zz out.ppm|
noise.ppm -local-contrast 10x30 out.ppm|noise.ppm -local-contrast 200 out.ppm|noise.ppm -local-contrast zz out.ppm|noise.ppm -wavelet-denoise 5% out.ppm|noise.ppm -wavelet-denoise 3000x0.5 out.ppm|noise.ppm -wavelet-denoise zz out.ppm|
noise.ppm -perceptible 9000 out.ppm|noise.ppm -perceptible zz out.ppm|noise.ppm -channel G -perceptible 30000 out.ppm|noise.ppm -colors 5 -perceptible 30000 out.ppm|
noise.ppm -lat 3 out.ppm|noise.ppm -lat 3x4+5% out.ppm|noise.ppm -lat x3 out.ppm|noise.ppm -lat 0x3 out.ppm|noise.ppm -lat zz out.ppm|gray.pgm -lat 4x4-1000 out.pgm|noise.ppm -segment 1x1.5 out.ppm|noise.ppm -segment 1 out.ppm|noise.ppm -segment zz out.ppm|noise.ppm -verbose -segment 1x0.2 null:|gray.pgm -resize 300% -verbose -segment 1x0.2 null:`

// init adds the command lines for the picture effects.
func init() {
	for line := range strings.SplitSeq(effectLines, "|") {
		lines = append(lines, strings.Fields(line))
	}
}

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

// sequenceLines are command lines for the operations that find shapes, make new pixels or operate on a list of images. The character "
// is around an argument with spaces.
const sequenceLines = `noise.ppm -adaptive-blur 0x1 out.ppm
noise.ppm -adaptive-blur 2 out.ppm
noise.ppm -adaptive-blur zz out.ppm
noise.ppm -adaptive-sharpen x2 out.ppm
noise.ppm -adaptive-sharpen zz out.ppm
noise.ppm -integral out.ppm
gray.pgm +integral -auto-level out.pgm
noise.ppm -deskew 40% out.ppm
noise.ppm +deskew -format %[deskew:angle]%wx%h%O -write info: out.ppm
noise.ppm -deskew zz out.ppm
gray.pgm -resize 400% -rotate 3 -deskew 40% -format %[deskew:angle]%g -write info: out.pgm
noise.ppm -fuzz 30% -define deskew:auto-crop=true -deskew 50% -format %g -write info: out.ppm
noise.ppm -fuzz 100% -define deskew:auto-crop=2 -deskew 50% -format %g -write info: out.pam
noise.ppm -magnify out.ppm
noise.ppm -define magnify:method=hq2x -magnify out.ppm
noise.ppm -define magnify:method=zz -magnify out.ppm
noise.ppm -colors 4 -define magnify:method=eagle3x -magnify out.ppm
noise.ppm gray.pgm -morph 2 -format %wx%h,%s -write info: out.miff
noise.ppm -morph 3 -format %wx%h,%s -write info: null:
noise.ppm gray.pgm -morph zz null:
noise.ppm gray.pgm -morph 0 null:
noise.ppm gray.pgm pair.pam -shuffle ascending -format %f, info:
noise.ppm gray.pgm pair.pam noise.ppm -shuffle Descending -format %f,%s info:
noise.ppm gray.pgm pair.pam noise.ppm gray.pgm -seed 5 -shuffle random -format %f, info:
noise.ppm gray.pgm -shuffle zz null:
noise.ppm -shuffle ascending -format %f info:
noise.ppm noise.ppm -poly 0.5,1,0.25,2 out.ppm
noise.ppm gray.pgm -poly 0.5,1,0.5 out.ppm
noise.ppm -poly zz out.ppm
noise.ppm -poly 0.5 out.ppm
noise.ppm -sparse-color barycentric "0,0 red 5,1 #00ff00 2,4 rgb(1,2,250)" out.ppm
noise.ppm -sparse-color Voronoi "1,1,0.1,0.2,0.3 4,4 blue" out.ppm
noise.ppm -sparse-color shepards "0,0 red 5,5 blue" out.ppm
noise.ppm -define shepards:power=3 -sparse-color shepards "0,0 red 5,5 blue" out.ppm
noise.ppm -define shepards:power=-1 -sparse-color shepards "0,0 red" out.ppm
noise.ppm -sparse-color inverse "0,0 red 5,5 blue" out.ppm
noise.ppm -sparse-color manhattan "0,0 red 5,5 none" out.ppm
noise.ppm -sparse-color bilinear "0,0 red 5,5 blue" out.ppm
noise.ppm -sparse-color zz "0,0 red" out.ppm
noise.ppm -sparse-color voronoi "0,0" out.ppm
noise.ppm -sparse-color voronoi "red 0,0" out.ppm
noise.ppm -sparse-color voronoi "0,0 zzz" out.ppm
noise.ppm -sparse-color voronoi "" out.ppm
gray.pgm -channel B -sparse-color voronoi "0,0 red 5,5 lime" out.ppm
gray.pgm -sparse-color voronoi "0,0 red 5,5 lime" out.ppm
noise.ppm -channel R -sparse-color voronoi "0,0 red 5,5 0.3" out.ppm
noise.ppm -sparse-color barycentric "1,1 red 1,1 blue 1,1 lime" out.ppm
noise.ppm -connected-components 4 out.ppm
noise.ppm -connected-components zz out.ppm
noise.ppm -colors 4 -define connected-components:verbose=true -connected-components 8 -auto-level out.ppm
gray.pgm -threshold 50% -resize 300% -threshold 50% -define connected-components:verbose=true -define connected-components:area-threshold=20 -connected-components 4 null:
gray.pgm -threshold 50% -filter point -resize 500% -define connected-components:verbose=true -define connected-components:sort=x -define connected-components:exclude-ids=true -connected-components 4 null:
gray.pgm -threshold 50% -filter point -resize 500% -define connected-components:verbose=true -define connected-components:sort=area -define connected-components:sort-order=decreasing -define connected-components:exclude-header=true -connected-components 4 null:
gray.pgm -threshold 50% -filter point -resize 500% -define connected-components:verbose=true -define connected-components:sort=height -define connected-components:sort-order=decreasing -connected-components 4 null:
gray.pgm -threshold 50% -filter point -resize 500% -define connected-components:verbose=true -define connected-components:perimeter-threshold=1 -define connected-components:circularity-threshold=0.01-9 -define connected-components:diameter-threshold=1 -define connected-components:major-axis-threshold=1 -define connected-components:minor-axis-threshold=0.1 -define connected-components:eccentricity-threshold=0 -define connected-components:angle-threshold=0 -connected-components 4 null:
noise.ppm -colors 6 -define connected-components:verbose=true -define connected-components:keep-top=3 -define connected-components:mean-color=true -connected-components 8 out.ppm
noise.ppm -colors 6 -define connected-components:verbose=true -define connected-components:keep=0-2,-1 -connected-components 8 out.ppm
noise.ppm -colors 6 -define connected-components:verbose=true -define connected-components:remove-ids=1 -define connected-components:background-id=2 -connected-components 8 out.ppm
noise.ppm -threshold 50% -define connected-components:verbose=true -define connected-components:keep-colors=red;white -connected-components 8 out.ppm
noise.ppm -threshold 50% -define connected-components:verbose=true -define connected-components:remove-colors=black -connected-components 8 out.ppm`

// init adds the command lines.
func init() {
	for line := range strings.SplitSeq(sequenceLines, "\n") {
		var args []string
		for i, part := range strings.Split(line, `"`) {
			if i%2 == 1 {
				args = append(args, part)
			} else {
				args = append(args, strings.Fields(part)...)
			}
		}
		lines = append(lines, args)
	}
}

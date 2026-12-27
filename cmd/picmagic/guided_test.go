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

// guidedLines are command lines for "-guided-filter" and "-copy".
const guidedLines = `noise.ppm -guided-filter 2 out.ppm
noise.ppm -guided-filter 2x0.1 out.ppm
noise.ppm -guided-filter 2x0.1x2 out.ppm
noise.ppm -guided-filter 2x0.1+3 out.ppm
noise.ppm -guided-filter zz out.ppm
noise.ppm -guided-filter x3 out.ppm
noise.ppm -define guided-filter:guide=gray.pgm -guided-filter 2 out.ppm
noise.ppm -define guided-filter:guide=noise.ppm -guided-filter 2 out.ppm
noise.ppm -define guided-filter:guide=absent -guided-filter 2 out.ppm
noise.ppm -define guided-filter:mode=zz -guided-filter 2 out.ppm
noise.ppm -define guided-filter:mode=RGB -guided-filter 2 out.ppm
noise.ppm -copy 2x2+1+1 +2+0 out.ppm
noise.ppm -copy 2x2+1+1 +3+0 out.ppm
noise.ppm -copy 3x2+2+3 +1+1 out.ppm
noise.ppm -copy 2x2-1-1 -1+1 out.ppm
noise.ppm -copy zz +1+1 out.ppm
noise.ppm -copy 2x2 zz out.ppm
noise.ppm -copy 1 +1+1 out.ppm
noise.ppm gray.pgm -copy 2x2+1+1 +2+0 -format %wx%h info:
noise.ppm gray.pgm pair.pam -copy 2x2+1+1 +2+0 out.pam
pair.pam noise.ppm -channel GA -copy 2x2+1+1 +2+0 out.pam
gray.pgm noise.ppm -copy 2x2+1+1 +1+0 out.pam
noise.ppm -copy 50% +0+0 out.ppm`

// init adds the command lines.
func init() {
	for line := range strings.SplitSeq(guidedLines, "\n") {
		lines = append(lines, strings.Fields(line))
	}
}

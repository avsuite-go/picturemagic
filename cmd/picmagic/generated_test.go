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
-size 6x5 gradient:red-blue -verbose info:`

// init adds the command lines for [generated] to the comparison with the C program.
func init() {
	for text := range strings.SplitSeq(generated, ";") {
		lines = append(lines, strings.Fields(text))
	}
}

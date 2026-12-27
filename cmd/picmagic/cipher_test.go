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

// cipherLines are command lines for complex numbers, encryption, hidden images and "-reshape".
const cipherLines = `noise.ppm -reshape 2x8 out.ppm
noise.ppm -reshape 2x3 -format %wx%h%O -write info: out.ppm
noise.ppm -reshape 50% out.ppm
noise.ppm -reshape 9x9 out.ppm
noise.ppm -reshape zz out.ppm
noise.ppm -colors 3 -reshape 8x2 out.miff
noise.ppm -reshape 0x0 out.ppm
noise.ppm gray.pgm -complex add out.pam
noise.ppm gray.pgm -complex zz out.pam
noise.ppm -complex add out.pam
noise.ppm gray.pgm -complex mag -format %z%wx%h%s, info:
noise.ppm gray.pgm -define complex:snr=0.5 -complex Divide out.miff
noise.ppm noise.ppm gray.pgm pair.pam -virtual-pixel black -complex Multiply out.pam
noise.ppm -encipher gray.pgm -format %[cipher:type]%[cipher:mode]%[cipher:nonce] -write info: out.ppm
noise.ppm -encipher gray.pgm -decipher gray.pgm -format %[cipher:type]%z -write info: out.ppm
noise.ppm -encipher absent out.ppm
noise.ppm -decipher absent out.ppm
noise.ppm -colors 3 -encipher gray.pgm out.pam
pair.pam -encipher gray.pgm out.pam
-size 3x2 stegano:noise.ppm -format %z%r%k -write info: out.miff
-size 6x6+5 stegano:noise.ppm out.miff
-size 6x6+500 stegano:noise.ppm out.miff
stegano:noise.ppm out.miff
-size 9x9 stegano:gray.pgm -depth 16 out.pgm`

// init adds the command lines.
func init() {
	for line := range strings.SplitSeq(cipherLines, "\n") {
		lines = append(lines, strings.Fields(line))
	}
}

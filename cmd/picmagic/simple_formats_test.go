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

// simpleFormats are the command lines that write simple formats, and read them again. The character ; is between two command lines.
// The names of the files with source code become the names of the variables, and thus the test writes files with special names.
const simpleFormats = `noise.ppm out.tga;noise.ppm -compress rle out.tga;noise.ppm -depth 5 out.tga;noise.ppm -type truecolor out.vda;gray.pgm out.icb;
pair.pam out.tga;pair.pam -compress none out.vst;noise.ppm -type palette out.tga;noise.ppm -define tga:write-footer=true out.tga;noise.ppm -monochrome out.tga;
noise.ppm -orient bottom-right out.tga;noise.ppm out.pcx;pair.pam out.pcx;pair.pam out.dcx;gray.pgm out.pcx;noise.ppm -monochrome out.pcx;noise.ppm -type palette out.pcx;
noise.ppm -compress none out.pcx;noise.ppm out.sun;noise.ppm -compress none out.ras;gray.pgm out.ras;pair.pam out.sun;noise.ppm -monochrome out.sun;
noise.ppm out.sgi;noise.ppm -depth 16 out.sgi;pair.pam -compress rle out.sgi;gray.pgm out.sgi;noise.ppm -type grayscale out.sgi;noise.ppm -type truecolor out.sgi;
noise.ppm out.xbm;noise.ppm out-1.a.xbm;gray.pgm xbm:out*b;pair.pam out.xbm;noise.ppm out.xpm;noise.ppm -colors 3 out-a.xpm;gray.pgm out.b.pm;pair.pam out.xpm;
noise.ppm out.picon;gray.pgm out.picon;pair.pam out-3.picon;noise.ppm -type truecolor -modulate 100,0 out.picon;noise.ppm -resize 60x90! out.picon;
noise.ppm out.wbmp;gray.pgm out.wbmp;pair.pam out.wbmp;noise.ppm out.ff;noise.ppm out.farbfeld;pair.pam out.ff;noise.ppm out.qoi;pair.pam out.qoi;gray.pgm out.qoi;
noise.ppm out.aai;pair.pam out.aai;gray.pgm out.avs;pair.pam out.avs;noise.ppm out.palm;gray.pgm out.palm;pair.pam out.palm;noise.ppm -compress rle out.palm;
noise.ppm -compress fax out.palm;noise.ppm -monochrome out.palm;noise.ppm -colors 4 out.palm;noise.ppm -colors 16 out.palm;noise.ppm -type truecolor out.palm`

// init adds the command lines for [simpleFormats] to the comparison with the C program.
func init() {
	for text := range strings.SplitSeq(simpleFormats, ";") {
		lines = append(lines, strings.Fields(text))
	}
}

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

// init adds command lines for a CUT image, whose palette is in a different file, and for gray JPEG files, which have a palette.
func init() {
	sources["picture.cut"] = "\x04\x00\x02\x00\x00\x00\x06\x00\x04\x00\x01\x02\x03\x00\x06\x00\x84\x02\x00"
	sources["other.cut"] = sources["picture.cut"]
	sources["picture.PAL"] = "AH" + strings.Repeat("\x00", 10) + "\x03\x00\xff\x00\xff\x00\xff\x00" + strings.Repeat("\x00", 20) +
		"\x01\x00\x02\x00\x03\x00\x10\x00\x20\x00\x30\x00\x40\x00\x90\x00\xf0\x00\xff\x00\x80\x00\x00\x00"
	for _, line := range []string{
		"picture.cut out.ppm", "other.cut out.ppm", "CUT:picture.cut -negate out.ppm",
		"gray.pgm out.jpg", "gray.pgm -write mpr:x +delete mpr:x out.gif",
	} {
		lines = append(lines, strings.Fields(line))
	}
}

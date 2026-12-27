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

// init adds command lines for old options, and for the search with "-subimage".
func init() {
	for _, line := range []string{
		"noise.ppm ( +clone -crop 4x3+2+1 +repage ) -subimage -format %[subimage:*]\\n -write info: out.pam",
		"-define compare:virtual-pixels=true noise.ppm ( +clone -crop 4x3+2+1 +repage ) -metric rmse -metric mae -subimage -format %[subimage:*]\\n -write info: out.pam",
		// A result of this metric near 0 has rounding errors that change with the processor. Thus, the file has only 8 bits.
		"gray.pgm ( +clone -crop 4x3+2+1 +repage -negate ) -metric ncc -subimage -format %[subimage:*]\\n -write info: -depth 8 out.pam",
		"noise.ppm -subimage out.pam",
		"noise.ppm ( +clone -crop 4x3 +repage -resize 900% ) -subimage out.pam",
		"noise.ppm -mode 3 out.ppm", "noise.ppm -mode 3x1 out.ppm", "noise.ppm -mode x out.ppm",
		"noise.ppm -stretch normal out.ppm",
		"noise.ppm -unique -format %[identify:unique-colors] -write info: +unique out.ppm",
	} {
		lines = append(lines, strings.Fields(line))
	}
}

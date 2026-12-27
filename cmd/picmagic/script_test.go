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

import (
	"strings"
)

// scripts are the files for the option "-script".
var scripts = map[string]string{
	"plain":   "#!/usr/bin/env magick -script\n: comment\n@ comment\nnoise.ppm -negate # end\n -format \"%wx%h \\\"a\\\" \\n'b'\" -write info: -write out.ppm\n",
	"quotes":  "noise.ppm -format 'a \\n b\"c' -write info: -format \"x\\\ny\" -write info: -format a' b 'c\\ d\"e f\"\"\" -write info:",
	"returns": "noise.ppm\r\n-format \"a\rb\"\r\n-write info:\r-format c\\\r\nd -write info:",
	"exit":    "noise.ppm -exit -write out.ppm",
	"list":    "( noise.ppm",
	"brace":   "{ noise.ppm",
	"open":    "noise.ppm -format \"a",
	"binary":  "noise.ppm \x01 -write out.ppm",
	"empty":   "",
	"blank":   "noise.ppm -format \"\" -write info: -format x -write info:",
	"missing": "noise.ppm -format",
	"unknown": "noise.ppm -zzz",
	"bench":   "noise.ppm -bench 1 -write out.ppm",
	"nested":  "noise.ppm -script plain -write out.ppm",
	"absent":  "absent.ppm -write out.ppm",
	"error":   "noise.ppm -resize zz -write out.ppm",
	"two":     "noise.ppm gray.pgm -swap 0,1 +append -write out.ppm",
	"slash":   "noise.ppm -format a\\",
	"old":     "noise.ppm +bench 1 -write out.ppm",
	"stop":    "noise.ppm -write out.ppm -exit \"",
}

// init adds the scripts, and the command lines for them.
func init() {
	for name, text := range scripts {
		sources["script-"+name] = text
		lines = append(lines, []string{"-script", "script-" + name})
	}
	for _, line := range []string{
		"noise.ppm -negate -script script-two", "noise.ppm -script script-plain out.pam", "-script script-none", "noise.ppm -script",
		"-script -", "-script script-plain more arguments",
	} {
		lines = append(lines, strings.Fields(line))
	}
	for _, argument := range []string{"analyze", "Ana-lyze x y", "analyze=3", "=3", "other", "", "analyze;b"} {
		lines = append(lines, []string{"noise.ppm", "gray.pgm", "pair.pam", "-process", argument, "-format", "%[filter:*]\n", "-write",
			"info:", "-noop", "-append", "out.pam"})
	}
}

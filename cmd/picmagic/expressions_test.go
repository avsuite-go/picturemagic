// Copyright 1999 ImageMagick Studio LLC, a non-profit organization dedicated to making software imaging solutions freely
// available.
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

// init adds the command lines for the expressions of "-fx" to the comparison with the C program. The file has an expression.
func init() {
	sources["formula.txt"] = "u.r*0.25+0.1\n"
	lines = append(lines, [][]string{
		{"noise.ppm", "red.ppm", "-fx", "(u+v)/2", "out.ppm"},
		{"noise.ppm", "red.ppm", "+fx", "u*0.5+t/10", "out.ppm"},
		{"red.ppm", "noise.ppm", "gray.pgm", "+fx", "u[0].p{0,0}/2+u[-1].p{0,0}/4", "out.pam"},
		{"noise.ppm", "-fx", "", "out.ppm"}, {"noise.ppm", "-fx", "zork", "out.ppm"},
		{"noise.ppm", "-fx", "u;;u", "out.ppm"},
		{"noise.ppm", "-channel", "G", "-fx", "u.r*0.5", "out.ppm"},
		{"noise.ppm", "-virtual-pixel", "tile", "-interpolate", "nearest", "-fx", "p[-3.5,-2.7]", "out.ppm"},
		{"noise.ppm", "-seed", "3", "-fx", "rand()", "out.ppm"},
		{"noise.ppm", "-fx", "@formula.txt", "out.ppm"},
		{"noise.ppm", "-fx", "@nofile", "out.ppm"},
		{"noise.ppm", "-define", "foo=0.3", "-fx", "%[artifact:foo]*u", "out.ppm"},
		{"noise.ppm", "-fx", "debug(u)", "out.ppm"},
		{"noise.ppm", "-precision", "9", "-format", "%[fx:mean.g*w]|%[fx:u.r]|%[pixel:u]|%[hex:v]", "info:"},
		{"noise.ppm", "red.ppm", "-format", "%[fx:t]:%[fx:n]:%[pixel:v.p{1,1}]", "info:"},
		{"-size", "3x2", "xc:cmyk(1,2,3,4)", "-format", "%[pixel:u]|%[hex:u]", "info:"},
		{"red.ppm", "-set", "option:pixel:compliance", "svg", "-format", "%[pixel:u]", "info:"},
		{"red.ppm", "-format", "%[fx:zork]x", "-write", "info:", "-print", "abc", "null:"},
		{"red.ppm", "-resize", "%[fx:zork]x4", "-print", "%w", "null:"},
		{"red.ppm", "-set", "comment", "%[pixel:zork]", "-print", "%c", "null:"},
		{"red.ppm", "noise.ppm", "-resize", "%[fx:w*2+t]x4", "info:"},
		{"red.ppm", "-format", "%[fx:]a", "info:"},
		{"-define", "a:b=4", "red.ppm", "-format", "%[artifact:a:b]%[artifact:zz]", "info:"},
	}...)
}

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

// init adds the command lines for patterns, limits for colors, new colors, palettes and channels.
func init() {
	lines = append(lines, [][]string{
		{"noise.ppm", "-ordered-dither", "o8x8", "out.ppm"}, {"noise.ppm", "-ordered-dither", "8x8,8,8,4", "out.ppm"}, {"noise.ppm", "-ordered-dither", " H4x4A,3", "out.ppm"},
		{"noise.ppm", "-ordered-dither", "zz", "out.ppm"}, {"noise.ppm", "-ordered-dither", "checks,x", "out.ppm"}, {"noise.ppm", "-ordered-dither", "o2x2,5,", "out.ppm"},
		{"noise.ppm", "-ordered-dither", "c5x5w,0.5", "out.ppm"}, {"gray.pgm", "-ordered-dither", "h16x16o,-4", "out.pgm"},
		{"noise.ppm", "-seed", "5", "-random-threshold", "30x70%", "out.ppm"}, {"noise.ppm", "-random-threshold", "50%", "out.ppm"}, {"noise.ppm", "-random-threshold", "zz", "out.ppm"},
		{"noise.ppm", "-color-threshold", "black-gray50", "out.ppm"}, {"noise.ppm", "-color-threshold", "rgb(0,-3,0)-white", "out.ppm"}, {"noise.ppm", "-color-threshold", "red", "out.ppm"},
		{"noise.ppm", "-color-threshold", "zz-red", "out.ppm"}, {"noise.ppm", "+color-threshold", "out.ppm"}, {"noise.ppm", "-color-threshold", "-white", "out.ppm"},
		{"noise.ppm", "-fuzz", "40%", "-fill", "red", "-opaque", "gray", "out.ppm"}, {"noise.ppm", "-fuzz", "40%", "+opaque", "gray", "out.ppm"}, {"noise.ppm", "-opaque", "zz", "out.ppm"},
		{"red.ppm", "-fill", "blue", "-opaque", "red", "out.ppm"}, {"gray.pgm", "-fuzz", "30%", "-fill", "red", "-opaque", "gray", "out.ppm"},
		{"gray.pgm", "-background", "red", "-fuzz", "30%", "-fill", "red", "-opaque", "gray", "out.ppm"}, {"noise.ppm", "-fuzz", "20%", "-fill", "none", "-opaque", "gray", "out.pam"},
		{"noise.ppm", "-fuzz", "40%", "-transparent", "gray", "out.pam"}, {"noise.ppm", "-fuzz", "40%", "+transparent", "gray", "out.pam"}, {"noise.ppm", "-transparent", "zz", "out.pam"},
		{"noise.ppm", "-unique-colors", "out.ppm"}, {"pair.pam", "-unique-colors", "out.pam"}, {"gray.pgm", "-unique-colors", "out.pgm"}, {"noise.ppm", "-colors", "7", "-unique-colors", "out.ppm"},
		{"noise.ppm", "-colors", "7", "-cycle", "3", "out.ppm"}, {"noise.ppm", "-cycle", "-30", "out.ppm"}, {"noise.ppm", "-cycle", "zz", "out.ppm"},
		{"noise.ppm", "-sort-pixels", "out.ppm"}, {"noise.ppm", "-colors", "7", "-sort-pixels", "-cycle", "1", "out.ppm"},
		{"noise.ppm", "-separate", "out.pam"}, {"noise.ppm", "-channel", "RB", "-separate", "-negate", "out.pam"}, {"noise.ppm", "-separate", "-combine", "out.ppm"},
		{"noise.ppm", "-separate", "+combine", "HSL", "-colorspace", "sRGB", "out.ppm"}, {"noise.ppm", "-separate", "+combine", "zz", "out.ppm"},
		{"noise.ppm", "-colorspace", "HSL", "-separate", "-set", "colorspace", "HSL", "-combine", "-colorspace", "sRGB", "out.ppm"},
		{"noise.ppm", "gray.pgm", "+combine", "gray", "out.pam"}, {"noise.ppm", "-channel-fx", "red<=>blue", "out.ppm"}, {"noise.ppm", "-channel-fx", "red;green=>blue", "out.pam"},
		{"noise.ppm", "red.ppm", "-channel-fx", "| gray=>alpha", "out.pam"}, {"noise.ppm", "-channel-fx", "zz", "out.ppm"}, {"noise.ppm", "-channel-fx", "alpha", "out.ppm"},
	}...)
}

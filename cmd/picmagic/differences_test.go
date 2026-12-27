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

// init adds the command lines that measure and show the differences between images to the comparison with the C program.
func init() {
	lines = append(lines, [][]string{
		{"noise.ppm", "(", "+clone", "-evaluate", "add", "5", ")", "-compare", "-write", "out.pam", "-format", "%[distortion]|%wx%h|%g|%[colorspace]|%n", "info:"},
		{"noise.ppm", "red.ppm", "-compare", "-write", "out.pam", "-format", "%[distortion]|%wx%h|%g|%[colorspace]|%n", "info:"},
		{"red.ppm", "noise.ppm", "-compare", "-write", "out.pam", "-format", "%[distortion]|%wx%h|%g|%[colorspace]|%n", "info:"},
		{"noise.ppm", "gray.pgm", "-compare", "-write", "out.pam", "-format", "%[distortion]|%wx%h|%g|%[colorspace]|%n", "info:"},
		{"gray.pgm", "noise.ppm", "-compare", "-write", "out.pam", "-format", "%[distortion]|%wx%h|%g|%[colorspace]|%n", "info:"},
		{"pair.pam", "-compare", "-write", "out.pam", "-format", "%[distortion]|%wx%h|%g|%[colorspace]|%n", "info:"},
		{"noise.ppm", "red.ppm", "gray.pgm", "-compare", "-write", "out.pam", "-format", "%[distortion]|%wx%h|%g|%[colorspace]|%n", "info:"},
		{"noise.ppm", "red.ppm", "-metric", "AE", "-compare", "-write", "out.pam", "-format", "%[distortion]|%wx%h|%g|%[colorspace]|%n", "info:"},
		{"noise.ppm", "red.ppm", "-fuzz", "20%", "-metric", "pdc", "-compare", "-write", "out.pam", "-format", "%[distortion]|%wx%h|%g|%[colorspace]|%n", "info:"},
		{"noise.ppm", "gray.pgm", "-channel", "R", "-metric", "ncc", "-compare", "-write", "out.pam", "-format", "%[distortion]|%wx%h|%g|%[colorspace]|%n", "info:"},
		{"gray.pgm", "noise.ppm", "-background", "red", "-define", "compare:virtual-pixels=true", "-compare", "-write", "out.pam", "-format", "%[distortion]|%wx%h|%g|%[colorspace]|%n", "info:"},
		{"noise.ppm", "red.ppm", "-virtual-pixel", "tile", "-define", "compare:virtual-pixels=true", "-metric", "mae", "-compare", "-write", "out.pam", "-format", "%[distortion]|%wx%h|%g|%[colorspace]|%n", "info:"},
		{"noise.ppm", "red.ppm", "-highlight-color", "blue", "-lowlight-color", "none", "-compare", "-write", "out.pam", "-format", "%[distortion]|%wx%h|%g|%[colorspace]|%n", "info:"},
		{"noise.ppm", "red.ppm", "-highlight-color", "zork", "-compare", "-write", "out.pam", "-format", "%[distortion]|%wx%h|%g|%[colorspace]|%n", "info:"},
		{"noise.ppm", "red.ppm", "-compose", "src", "-compare", "-write", "out.pam", "-format", "%[distortion]|%wx%h|%g|%[colorspace]|%n", "info:"},
		{"noise.ppm", "red.ppm", "-compose", "multiply", "-compare", "-write", "out.pam", "-format", "%[distortion]|%wx%h|%g|%[colorspace]|%n", "info:"},
		{"pair.pam", "-compose", "plus", "-background", "blue", "-define", "compare:virtual-pixels=1", "-compare", "-write", "out.pam", "-format", "%[distortion]|%wx%h|%g|%[colorspace]|%n", "info:"},
		{"noise.ppm", "red.ppm", "-colorspace", "CMYK", "-metric", "PSNR", "-compare", "-write", "out.pam", "-format", "%[distortion]|%wx%h|%g|%[colorspace]|%n", "info:"},
		{"noise.ppm", "red.ppm", "-colorspace", "gray", "-metric", "PAE", "-compare", "-write", "out.pam", "-format", "%[distortion]|%wx%h|%g|%[colorspace]|%n", "info:"},
		{"noise.ppm", "red.ppm", "-precision", "12", "-metric", "rmse", "-compare", "-write", "out.pam", "-format", "%[distortion]|%wx%h|%g|%[colorspace]|%n", "info:"},
		{"noise.ppm", "-compare", "-write", "out.pam", "-format", "%[distortion]|%wx%h|%g|%[colorspace]|%n", "info:"},
		{"noise.ppm", "red.ppm", "-metric", "zork", "-compare", "-write", "out.pam", "-format", "%[distortion]|%wx%h|%g|%[colorspace]|%n", "info:"},
		{"-metric", "AE", "noise.ppm", "red.ppm", "-compare", "-write", "out.pam", "-format", "%[distortion]|%wx%h|%g|%[colorspace]|%n", "info:"},
		{"-define", "metric=mae", "noise.ppm", "red.ppm", "-compare", "-write", "out.pam", "-format", "%[distortion]|%wx%h|%g|%[colorspace]|%n", "info:"},
		{"-page", "+2+3", "noise.ppm", "-page", "9x9+1+1", "red.ppm", "-compare", "-write", "out.pam", "-format", "%[distortion]|%wx%h|%g|%[colorspace]|%n", "info:"},
		{"noise.ppm", "red.ppm", "-metric", "ssim", "-compare", "-write", "out.pam", "-format", "%[distortion]|%n", "info:"},
		{"noise.ppm", "red.ppm", "-metric", "dssim", "-compare", "-write", "out.pam", "-format", "%[distortion]|%n", "info:"},
		{"noise.ppm", "red.ppm", "-metric", "phase", "-compare", "-write", "out.pam", "-format", "%[distortion]|%n", "info:"},
		{"noise.ppm", "red.ppm", "-metric", "phash", "-compare", "-write", "out.pam", "-format", "%[distortion]|%n", "info:"},
		{"noise.ppm", "red.ppm", "-metric", "ssim", "-define", "compare:ssim-radius=2", "-define", "compare:ssim-sigma=0.8", "-define", "compare:ssim-k1=0.1", "-define", "compare:ssim-k2=0.2", "-compare", "-write", "out.pam", "-format", "%[distortion]|%n", "info:"},
		{"noise.ppm", "red.ppm", "-metric", "phash", "-define", "phash:colorspaces=sRGB,HCLp,foo,Lab", "-define", "phash:normalize=true", "-compare", "-write", "out.pam", "-format", "%[distortion]|%n", "info:"},
		{"noise.ppm", "red.ppm", "-metric", "phash", "-define", "phash:colorspaces=foo", "-compare", "-write", "out.pam", "-format", "%[distortion]|%n", "info:"},
	}...)
}

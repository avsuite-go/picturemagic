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

	"github.com/avsuite-go/picturemagic/internal/reftest"
)

// init adds the command lines for color profiles to the comparison with the C program.
func init() {
	for file, name := range map[string]string{
		"srgb.icc": "virtual/sRGB", "gray.icc": "virtual/Gray22", "lab.icc": "virtual/Lab4", "xyz.icc": "virtual/XYZ", "ink.icc": "test1",
		"screen.icc": "test5", "damaged.icc": "toosmall",
	} {
		sources[file] = string(reftest.Profile(name))
	}
	sources["exif.app1"] = "Exif\x00\x00MM\x00*\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01\x00\x06\x00\x00\x00\x00\x00\x00"
	sources["data.xmp"], sources["empty.iptc"] = "<x/>", ""
	sources["names.8bimtext"] = "8BIM#1028#nm=\"IPTC\"\n2#5#Image Name=\"a &amp; b&#65;&quot;\"\n2#80=\"x\"\n8BIM#1061=\"q\"\n"
	sources["small.jfif"] = "\xff\xd8\xff\xe0\x00\x04ab\xff\xed\x00\x04cd\xff\xda\x00\x02data"
	for _, line := range []string{
		// The formats.
		"srgb.icc -format %wx%h|%[channels]|%[pixel:p{0,0}]|%[profiles]|%m info:", "-background #10203080 ink.icc -format %[pixel:p{0,0}] info:",
		"-size 5x5 srgb.icc out.pam", "noise.ppm out.icc", "noise.ppm -profile ink.icc out.icm", "icm:gray.pgm out.icc",
		// The first profile, and conversions.
		"noise.ppm -profile srgb.icc -format %[profiles]|%[colorspace] -write info: out.pam",
		"noise.ppm -profile srgb.icc -profile ink.icc -strip -format %[type]|%[channels]|%[gamma] -write info: out.miff",
		"pair.pam -profile srgb.icc -profile ink.icc -strip out.miff", "gray.pgm -profile gray.icc -profile lab.icc -strip out.miff",
		"noise.ppm -profile srgb.icc -profile lab.icc -profile xyz.icc -profile gray.icc -strip -format %[type] -write info: out.pgm",
		"noise.ppm -profile screen.icc -profile srgb.icc out.ppm", "noise.ppm -colorspace HSL -profile srgb.icc -profile screen.icc out.ppm",
		"noise.ppm -intent absolute -profile srgb.icc -profile ink.icc -strip out.miff",
		"noise.ppm -colorspace CMYK -intent relative -black-point-compensation -profile ink.icc -profile srgb.icc out.ppm",
		"noise.ppm -colorspace CMYK -intent relative -black-point-compensation +black-point-compensation -profile ink.icc -profile srgb.icc out.ppm",
		"layers.psd -profile srgb.icc -profile screen.icc out.psd", "noise.ppm gray.pgm -profile srgb.icc -profile screen.icc -strip out.miff",
		// Files that have no profile, or a profile that is not correct.
		"noise.ppm -profile gray.pgm out.pam", "noise.ppm -profile no.icc out.pam", "noise.ppm -profile icc:gray.pgm -format %[profiles] -write info: out.pam",
		"noise.ppm -profile srgb.icc -profile damaged.icc out.pam",
		// The other options for profiles.
		"noise.ppm -profile srgb.icc +profile * -format %[profiles]| info:", "noise.ppm -profile srgb.icc +profile !icc,* -format %[profiles]| info:",
		"noise.ppm -profile srgb.icc +profile exif -format %[profiles]| info:", "noise.ppm -set profile ink.icc -format %[profiles]|%[colorspace] info:",
		"noise.ppm -profile srgb.icc -colorspace gray -format %[profiles]| info:",
		"noise.ppm -profile ink.icc -format %[profile:icc]|%[icc:description]|%[icc:copyright]|%[icc:model]|%[icc:*]| info:",
		// The other formats that have only a profile.
		"exif.app1 out.exif", "exif.app1 out.app1", "exif:exif.app1 -format %[profiles]|%m info:", "app1:noise.ppm out.app1",
		"exif.app1 -format %[profiles]|%[orientation]|%m info:", "data.xmp out.xmp", "iptcwtext:noise.ppm out.pam", "empty.iptc -format %[profiles] info:",
		"noise.ppm out.exif", "noise.ppm out.8bim", "noise.ppm out.iptctext", "names.8bimtext out.8bim", "names.8bimtext out.iptctext",
		"noise.ppm -profile data.xmp -format %[profiles] info:", "noise.ppm -profile exif.app1 -format %[profiles]|%[orientation] info:",
		"noise.ppm -profile exif:exif.app1 -format %[profiles]| info:", "noise.ppm -profile app1jpeg:small.jfif -format %[profiles]| info:",
		"noise.ppm -profile 8bimtext:empty.iptc -format %[profiles]| info:", "noise.ppm -profile names.8bimtext -write out.8bim -format %[profiles] info:",
		"names.8bimtext -profile app1jpeg:small.jfif -write out.app1 -format %[profiles] info:",
		// All color spaces have the usual primary colors in this format, except for gray and linear light.
		"noise.ppm -colorspace Lab -strip out.miff", "noise.ppm -colorspace XYZ -strip out.miff",
	} {
		lines = append(lines, strings.Fields(line))
	}
}

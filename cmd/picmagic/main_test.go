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
	"bytes"
	"errors"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/avsuite-go/picturemagic/command"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/internal/ledger"
	"github.com/avsuite-go/picturemagic/internal/reftest"
)

// result has everything that a command line does.
type result struct {
	Code   int
	Output string
	Files  map[string]string
}

// files returns the contents of the files in the current directory, and removes the files whose names start with "out".
func files(t *testing.T) map[string]string {
	t.Helper()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]string{}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "out") {
			data, err := os.ReadFile(e.Name())
			if err != nil {
				t.Fatal(err)
			}
			found[e.Name()] = string(data)
			os.Remove(e.Name())
		}
	}
	return found
}

// timing agrees with the times at the end of an information line, and in the dates. They are different for each run. It also agrees
// with the version, and with values that the C program does not round to 0 because it calculates with 80 bits.
var timing = regexp.MustCompile(`[0-9.]+u [0-9]+:[0-9.]+|[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9:+]+|` +
	`(Pixels per second|User time|Elapsed time|Version|pixelsPerSecond"?|userTime"?|elapsedTime"?): .*|` +
	`version"?: "?(Image|Picture)Magic.*|skewness"?: (0|-?[0-9.]+e-[12][0-9]),?\n`)

// hidden has the results of [hideTimes]. The tests are not parallel, thus no lock is necessary.
var hidden = map[string]string{}

// hideTimes replaces the parts of a text that agree with [timing]. The search is slow, and most files are the same for each command
// line. Thus the function keeps its results.
//
// Parameters:
//   - text: the output of a program or the contents of a file.
func hideTimes(text string) string {
	result, found := hidden[text]
	if !found {
		result = timing.ReplaceAllString(text, "TIME")
		hidden[text] = result
	}
	return result
}

// sources are the files for the tests.
var sources = map[string]string{
	"correct.cdl": "<a><ColorCorrection><SOPNode><Slope>1.1 0.9</Slope><Offset>0 0.1 -0.1</Offset></SOPNode><SATNode><Saturation>0.7</Saturation></SATNode></ColorCorrection></a>",
	"kernel.txt":  "3x1: 1 2 1;\n1x3: 1,2,1\n",
	"red.ppm":     "P3 4 3 255" + strings.Repeat(" 255 0 0", 12),
	"gray.pgm":    "P2 3 2 255 0 50 100 150 200 255",
	"noise.ppm":   "P3 4 4 255 200 13 77 9 44 180 91 91 5 250 251 3 0 0 0 128 7 66 31 99 240 17 230 60 88 12 190 140 140 140 5 80 20 222 33 111 70 160 210 255 255 255 45 3 9 180 200 100",
	"pair.pam":    "P7\nWIDTH 2\nHEIGHT 1\nDEPTH 4\nMAXVAL 255\nTUPLTYPE RGB_ALPHA\nENDHDR\nabcdefghP7\nWIDTH 1\nHEIGHT 1\nDEPTH 3\nMAXVAL 255\nTUPLTYPE RGB\nENDHDR\nxyz",
}

// lines are the command lines for the comparison. The names of the files that they write start with "out".
var lines = [][]string{
	// The names of files.
	{"red.ppm", "info:"}, {"pair.pam", "info:"}, {"pair.pam[1]", "info:-"}, {"pair.pam[1-0]", "info:"}, {"pair.pam[1,0,-1]", "info:"},
	{"pair.pam[5]", "info:"}, {"xc:red", "info:"}, {"ppm:red.ppm", "info:"}, {"./red.ppm", "+repage", "info:"}, {"*.p?m", "info:"},
	{"zork:red.ppm", "info:"}, {"no.ppm", "info:"}, {"pair.pam", "out.ppm"}, {"pair.pam", "out%d.ppm"}, {"pair.pam", "out-%03d.pam"},
	{"red.ppm", "out%d.ppm"}, {"red.ppm", "out.zork"}, {"pair.pam", "+adjoin", "out.pam"}, {"pair.pam", "-scene", "7", "out.ppm"},
	{"pair.pam", "-set", "comment", "%s", "out%[comment].pam"}, {"red.ppm", "-verbose", "pair.pam", "out.pam"}, {"red.ppm", "pgm:out"},
	{"red.ppm", "-write", "out.pgm", "-format", "%i|%M|%m", "info:out.txt"}, {"red.ppm", "-exit"}, {"red.ppm", "null:"},
	{"-size", "4x3", "xc:rgba(10,20,30,0.5)", "-background", "blue", "canvas:", "out.pam"},
	// Files with only samples, and the format of ImageMagick.
	{"-size", "4x3", "-depth", "8", "rgb:noise.ppm", "out.ppm"}, {"-size", "6x5+7", "-depth", "8", "gray:noise.ppm[3x2+1+2]", "-format", "%wx%h%g", "-write", "info:", "out.pgm"},
	{"-size", "6x5", "-depth", "8", "-extract", "3x2+1+2", "gray:noise.ppm", "out.pgm"}, {"rgb:noise.ppm", "out.ppm"}, {"-size", "90x90", "rgb:noise.ppm", "out.ppm"},
	{"noise.ppm", "out.rgb"}, {"noise.ppm", "-depth", "16", "-endian", "MSB", "out.rgba"}, {"noise.ppm", "-interlace", "plane", "out.bgr"},
	{"noise.ppm", "-sampling-factor", "2x1", "-interlace", "plane", "out.yuv"}, {"noise.ppm", "-define", "quantum:format=floating-point", "out.gray"},
	{"noise.ppm", "out.uyvy"}, {"noise.ppm", "out.cmyk"}, {"noise.ppm", "out.mono"}, {"noise.ppm", "out.map"},
	{"noise.ppm", "-strip", "out.miff"}, {"noise.ppm", "-strip", "-compress", "rle", "-comment", "a b", "out.miff"},
	// The images of an animation.
	{"red.ppm", "(", "gray.pgm", "-repage", "+1+1", "-set", "dispose", "background", ")", "pair.pam", "-coalesce", "out%d.pam"},
	// The percent escapes.
	{"red.ppm", "-format", "%b %B %c %d %e %f %g %h %i %k %l %m %n %o %p %q %r %s %t %u %w %x %y %z", "info:"},
	{"red.ppm", "-format", "%A %C %D %G %H %M %N %O %P %Q %S %T %U %W %X %Y %%", "info:"}, {"pair.pam", "-format", "%n %p %s %A %k %N|", "info:"},
	{"noise.ppm", "-format", "%@ %[bounding-box] %[channels] %[colors] %[colorspace] %[compose] %[compression] %[depth]", "info:"},
	{"noise.ppm", "-format", "%[basename] %[directory] %[extension] %[gamma] %[height] %[interlace] %[magick] %[opaque] %[orientation]", "info:"},
	{"noise.ppm", "-density", "72x96", "-format", "%[page] %[papersize:a4] %[printsize.x] %[printsize.y] %[quality] %[resolution.y] %[scenes] %[units] %[width]", "info:"},
	{"red.ppm", "-format", `5%w \n&lt;&amp;&zork; \%w \x %[zork]`, "info:"}, {"red.ppm", "-format", "%[w", "info:"}, {"red.ppm", "-format", "  ", "info:"},
	{"red.ppm", "-set", "foo", "bar", "-set", "option:zip", "zap", "-format", "%[foo] %[zip] %[option:z*] %[f*]", "info:"},
	{"red.ppm", "-format", "%[date:*]", "info:"}, {"red.ppm", "-print", `%w\n`, "null:"},
	// The order of the options, the settings and the lists.
	{"red.ppm", "(", "+clone", "-set", "comment", "x", ")", "pair.pam", "-format", "%s%c%m ", "info:"}, {"(", "(", "red.ppm", ")", "-clone", "0", ")", "info:"},
	{"red.ppm", "-duplicate", "2", "info:"}, {"pair.pam", "-duplicate", "2,0-1", "info:"}, {"pair.pam", "red.ppm", "-delete", "1", "info:"},
	{"pair.pam", "red.ppm", "-delete", "0--2", "info:"}, {"pair.pam", "-delete", "7", "info:"}, {"pair.pam", "red.ppm", "-insert", "1", "info:"},
	{"pair.pam", "red.ppm", "+insert", "info:"}, {"pair.pam", "red.ppm", "+swap", "info:"}, {"pair.pam", "red.ppm", "-swap", "0", "info:"},
	{"pair.pam", "red.ppm", "-reverse", "info:"}, {"red.ppm", "+swap", "info:"}, {"red.ppm", "-delete", "0", "info:"},
	{"red.ppm", "{", "-set", "option:a", "b", "}", "-format", "%[option:a]", "info:"},
	{"-respect-parentheses", "(", "-set", "option:a", "b", "red.ppm", ")", "-format", "%[option:a]", "info:"},
	{"red.ppm", "-define", "a:b=3", "-define", "a:c", "-format", "%[a:b]%[option:a:*]", "info:"}, {"red.ppm", "+define", "zork", "info:"},
	{"red.ppm", "-units", "pixelsperinch", "-density", "90", "-format", "%x %U", "info:"},
	{"-units", "pixelsperinch", "-density", "90", "red.ppm", "-units", "pixelspercentimeter", "-format", "%x %U", "info:"},
	{"red.ppm", "-page", "a4+3", "-format", "%g", "info:"}, {"-page", "+3+4", "red.ppm", "-format", "%g", "info:"}, {"-page", "20x30", "-page", "+3+4", "red.ppm", "info:"},
	{"red.ppm", "-repage", "9x8+7+6", "-repage", "1x1+1+1!", "info:"}, {"red.ppm", "+repage", "-repage", "+5+6", "info:"}, {"-delay", "5x20", "red.ppm", "-format", "%T", "info:"},
	{"red.ppm", "-orient", "left-top", "-interlace", "plane", "-compress", "zip", "-intent", "relative", "-quality", "7", "-format", "%[orientation] %[interlace] %C %Q", "info:"},
	{"-comment", "%w", "-label", "%m", "red.ppm", "-format", "%c %l", "info:"}, {"red.ppm", "-set", "size", "4", "info:"},
	{"red.ppm", "-set", "page", "9x9+1+2", "-set", "units", "PixelsPerInch", "-set", "density", "30", "-set", "dispose", "none", "-set", "delay", "9", "-format", "%g %x %U %D %T", "info:"},
	{"red.ppm", "-set", "comment", "x", "-strip", "-format", "[%c]", "info:"}, {"red.ppm", "-identify", "-format", "%m", "-identify", "null:"},
	{"red.ppm", "(", "null:"}, {"red.ppm", "-gravity", "zz", "null:"}, {"red.ppm", "-foo", "null:"}, {"red.ppm", "-resize", "null:"}, {"-repage", "5x5", "null:"},
	// All information.
	{"red.ppm", "-verbose", "info:"}, {"gray.pgm", "-verbose", "info:"}, {"pair.pam", "-verbose", "info:"}, {"noise.ppm", "-verbose", "-identify", "null:"},
	{"noise.ppm", "-colorspace", "CMYK", "-verbose", "info:"}, {"noise.ppm", "-channel", "RB", "-verbose", "info:"}, {"noise.ppm", "-colorspace", "HSL", "-verbose", "info:"}, {"noise.ppm", "-colorspace", "RGB", "-verbose", "info:"},
	{"noise.ppm", "-colorspace", "XYZ", "-verbose", "info:"}, {"noise.ppm", "-colorspace", "gray", "-verbose", "info:"}, {"noise.ppm", "-colors", "5", "-verbose", "info:"},
	{"noise.ppm", "-depth", "3", "-precision", "12", "-verbose", "info:"}, {"-size", "5x4", "xc:none", "-colors", "3", "-verbose", "info:"}, {"-size", "5x4", "xc:rgba(10,20,30,0.3)", "-verbose", "info:"},
	{"red.ppm", "-set", "registry:x", "y", "-quality", "40", "-delay", "5", "-bordercolor", "red", "-compose", "multiply", "-intensity", "Rec709Luma", "-set", "comment", "hi", "-set", "Zed", "1",
		"-background", "none", "-mattecolor", "#102030", "-transparent-color", "blue", "-density", "30x40", "-units", "PixelsPerInch", "-page", "9x9+1+2", "-loop", "1", "-verbose", "-identify", "null:"},
	{"noise.ppm", "-format", "%[type] %[bit-depth] %# %[min] %[maxima] %[mean] %[median] %[standard-deviation] %[entropy] %[kurtosis] %k", "-precision", "10", "info:"},
	// The operations for colors.
	{"noise.ppm", "-colors", "5", "out.ppm"}, {"noise.ppm", "-dither", "none", "-colors", "7", "out.ppm"}, {"noise.ppm", "-colorspace", "gray", "out.pgm"},
	{"noise.ppm", "-dither", "FloydSteinberg", "-define", "dither:diffusion-amount=60%", "-treedepth", "4", "-colors", "6", "out.ppm"},
	{"noise.ppm", "-quantize", "gray", "-colors", "4", "out.ppm"}, {"noise.ppm", "-colorspace", "HSL", "out.ppm"}, {"noise.ppm", "-colorspace", "lab", "+colorspace", "out.ppm"},
	{"noise.ppm", "-define", "color:illuminant=D50", "-colorspace", "lab", "-set", "colorspace", "srgb", "out.ppm"}, {"noise.ppm", "-set", "colorspace", "gray", "out.ppm"},
	{"noise.ppm", "-monochrome", "out.pbm"}, {"noise.ppm", "-type", "grayscale", "out.ppm"}, {"noise.ppm", "-depth", "3", "out.ppm"}, {"noise.ppm", "+depth", "out.ppm"},
	{"noise.ppm", "-normalize", "out.ppm"}, {"noise.ppm", "-contrast-stretch", "5%x10%", "out.ppm"}, {"noise.ppm", "-contrast-stretch", "2", "out.ppm"},
	{"noise.ppm", "-threshold", "40%", "out.ppm"}, {"noise.ppm", "+threshold", "out.ppm"}, {"noise.ppm", "-remap", "red.ppm", "-write", "info:", "out.ppm"}, {"noise.ppm", "red.ppm", "+remap", "out.pam"},
	// The color tables.
	{"noise.ppm", "gray.pgm", "-clut", "out.ppm"}, {"noise.ppm", "red.ppm", "gray.pgm", "-clut", "out.ppm"}, {"noise.ppm", "-clut", "out.ppm"},
	{"gray.pgm", "noise.ppm", "-interpolate", "catrom", "-virtual-pixel", "tile", "-clut", "out.ppm"}, {"noise.ppm", "-hald-clut", "out.ppm"},
	{"noise.ppm", "gray.pgm", "-channel", "G", "-interpolate", "integer", "-clut", "out.ppm"}, {"noise.ppm", "pair.pam", "-clut", "out%d.ppm"},
	{"gray.pgm", "red.ppm", "noise.ppm", "-interpolate", "nearest", "-hald-clut", "out.pam"}, {"noise.ppm", "gray.pgm", "+clut", "out.ppm"},
	// Noise, automatic limits, gray images and color corrections.
	{"noise.ppm", "-seed", "5", "+noise", "uniform", "out.ppm"}, {"noise.ppm", "-seed", "-5", "-attenuate", "0.4", "+noise", "Gauss", "out.ppm"},
	{"noise.ppm", "-seed", "4294967301", "+noise", "poisson", "+noise", "random", "out.ppm"}, {"noise.ppm", "+noise", "zz", "out.ppm"},
	{"noise.ppm", "-seed", "1e3", "-channel", "R", "-evaluate", "LaplacianNoise", "3", "out.ppm"},
	{"noise.ppm", "-auto-threshold", "otsu", "-format", "%[auto-threshold:threshold]", "-write", "info:", "out.ppm"}, {"noise.ppm", "-auto-threshold", "zz", "out.ppm"},
	{"noise.ppm", "-define", "auto-threshold:verbose=true", "-auto-threshold", "triangle", "out.ppm"}, {"noise.ppm", "-auto-threshold", "kapur,otsu", "out.ppm"},
	{"noise.ppm", "-grayscale", "rec601luminance", "out.ppm"}, {"noise.ppm", "+grayscale", "mean", "out.pgm"}, {"noise.ppm", "-grayscale", "zz", "out.pgm"},
	{"noise.ppm", "-cdl", "correct.cdl", "out.ppm"}, {"noise.ppm", "-colors", "5", "-cdl", "correct.cdl", "out.ppm"}, {"gray.pgm", "-cdl", "correct.cdl", "out.pgm"},
	{"noise.ppm", "-cdl", "no.cdl", "out.ppm"}, {"noise.ppm", "-cdl", "red.ppm", "out.ppm"},
	// Local contrast, groups of colors, and the method for the brightness.
	{"noise.ppm", "-clahe", "2x2+20+3", "out.ppm"}, {"noise.ppm", "-clahe", "50%", "out.ppm"}, {"noise.ppm", "-clahe", "0x0+0+2", "out.ppm"},
	{"noise.ppm", "-clahe", "zz", "out.ppm"}, {"noise.ppm", "-virtual-pixel", "mirror", "-clahe", "3x3+9+4", "out.ppm"},
	{"noise.ppm", "-kmeans", "4", "-format", "%k %[dominant-color]", "-write", "info:", "out.ppm"}, {"noise.ppm", "-kmeans", "x5", "out.ppm"},
	{"noise.ppm", "-kmeans", "3x2+1", "out.ppm"}, {"noise.ppm", "-kmeans", "zz", "out.ppm"}, {"noise.ppm", "-kmeans", "-4", "out.ppm"},
	{"noise.ppm", "-define", "kmeans:seed-colors=red;blue", "-kmeans", "2", "-format", "%[dominant-color]", "-write", "info:", "out.ppm"},
	{"noise.ppm", "-kmeans", "0", "out.ppm"}, {"noise.ppm", "-kmeans", "4x0", "out.ppm"},
	{"noise.ppm", "-intensity", "mean", "-threshold", "50%", "out.ppm"}, {"noise.ppm", "-intensity", "brightness", "+intensity", "-threshold", "50%", "out.ppm"},
	{"noise.ppm", "-intensity", "rms", "-auto-threshold", "otsu", "out.ppm"}, {"noise.ppm", "-set", "intensity", "lightness", "-equalize", "out.ppm"},
	// The operations with several pixels.
	{"noise.ppm", "-statistic", "median", "3", "out.ppm"}, {"noise.ppm", "-statistic", "nonpeak", "2x3", "out.ppm"}, {"noise.ppm", "-statistic", "rms", "3x0", "out.ppm"},
	{"noise.ppm", "-virtual-pixel", "tile", "-channel", "G", "-statistic", "standarddeviation", "3x1", "out.ppm"}, {"noise.ppm", "-statistic", "zz", "3", "out.ppm"},
	{"gray.pgm", "-background", "red", "-virtual-pixel", "background", "-statistic", "mean", "3", "out.pam"}, {"noise.ppm", "-statistic", "mode", "x3", "out.ppm"},
	{"red.ppm", "-virtual-pixel", "transparent", "-statistic", "maximum", "2", "out.pam"}, {"noise.ppm", "-statistic", "mean", "-3", "out.ppm"},
	{"noise.ppm", "-colors", "5", "-statistic", "minimum", "2", "out.ppm"}, {"noise.ppm", "-noise", "3", "out.ppm"}, {"noise.ppm", "-noise", "zz", "out.ppm"},
	{"noise.ppm", "red.ppm", "-evaluate-sequence", "mean", "out.ppm"}, {"gray.pgm", "noise.ppm", "red.ppm", "-evaluate-sequence", "max", "-format", "%f %wx%h", "-write", "info:", "out.ppm"},
	{"pair.pam", "noise.ppm", "-evaluate-sequence", "median", "out.pam"}, {"noise.ppm", "(", "red.ppm", "-channel", "R", ")", "-evaluate-sequence", "add", "out.ppm"},
	{"noise.ppm", "-evaluate-sequence", "zz", "out.ppm"}, {"noise.ppm", "gray.pgm", "-seed", "3", "-evaluate-sequence", "gaussiannoise", "out.ppm"},
	// The operations for the values of the pixels.
	{"noise.ppm", "-evaluate", "add", "10%", "out.ppm"},
	{"noise.ppm", "-evaluate", "sin", "3", "out.ppm"},
	{"noise.ppm", "-evaluate", "zz", "3", "out.ppm"},
	{"noise.ppm", "-define", "evaluate:clamp=true", "-evaluate", "multiply", "3", "out.ppm"},
	{"noise.ppm", "-function", "polynomial", "4,-4,1", "out.ppm"},
	{"noise.ppm", "-function", "arctan", "10 0.7", "out.ppm"},
	{"noise.ppm", "-function", "sinusoid", "x", "out.ppm"},
	{"noise.ppm", "-gamma", "1.5", "out.ppm"},
	{"noise.ppm", "+gamma", "1.5", "out.ppm"},
	{"noise.ppm", "-gamma", "x", "out.ppm"},
	{"noise.ppm", "-level", "10%,80%", "out.ppm"},
	{"noise.ppm", "-level", "20%", "out.ppm"},
	{"noise.ppm", "-level", "5000,60000,1.4", "out.ppm"},
	{"noise.ppm", "+level", "10%,80%", "out.ppm"},
	{"noise.ppm", "-level", "10%,80%!", "out.ppm"},
	{"noise.ppm", "-level-colors", "navy,yellow", "out.ppm"},
	{"noise.ppm", "+level-colors", "rgb(10,20,30),white", "out.ppm"},
	{"noise.ppm", "+level-colors", ",red", "out.ppm"},
	{"noise.ppm", "-level-colors", "gray", "out.ppm"},
	{"noise.ppm", "-auto-level", "out.ppm"},
	{"noise.ppm", "-auto-gamma", "out.ppm"},
	{"noise.ppm", "-equalize", "out.ppm"},
	{"noise.ppm", "-clamp", "out.ppm"},
	{"noise.ppm", "-linear-stretch", "5%x10%", "out.ppm"},
	{"noise.ppm", "-linear-stretch", "2", "out.ppm"},
	{"noise.ppm", "-brightness-contrast", "10x20", "out.ppm"},
	{"noise.ppm", "-brightness-contrast", "30", "out.ppm"},
	{"noise.ppm", "-sigmoidal-contrast", "5x40%", "out.ppm"},
	{"noise.ppm", "+sigmoidal-contrast", "5", "out.ppm"},
	{"noise.ppm", "-evaluate add 5", "out.ppm"},
	{"noise.ppm", "+negate", "out.ppm"},
	{"noise.ppm", "-solarize", "40%", "out.ppm"},
	{"noise.ppm", "-black-threshold", "40%", "out.ppm"},
	{"noise.ppm", "-white-threshold", "30%,60%", "out.ppm"},
	{"noise.ppm", "-range-threshold", "10%,20%,60%,70%", "out.ppm"},
	{"noise.ppm", "-range-threshold", "50%", "out.ppm"},
	{"noise.ppm", "-posterize", "3", "out.ppm"},
	{"noise.ppm", "+dither", "-posterize", "3", "out.ppm"},
	{"noise.ppm", "-contrast", "out.ppm"},
	{"noise.ppm", "+contrast", "out.ppm"},
	{"noise.ppm", "-sepia-tone", "70%", "out.ppm"},
	{"noise.ppm", "-white-balance", "out.ppm"},
	{"noise.ppm", "-color-matrix", "0.5,0.2,0.3,0.1,1.2,0,0,0,0.7", "out.ppm"},
	{"noise.ppm", "-color-matrix", "2x2:1,0 0,1", "out.ppm"},
	{"noise.ppm", "-color-matrix", "1,2", "out.ppm"},
	{"noise.ppm", "-fill", "red", "-colorize", "40", "out.ppm"},
	{"noise.ppm", "-fill", "blue", "-colorize", "10,20,30", "out.ppm"},
	{"noise.ppm", "-fill", "green", "-tint", "60", "out.ppm"},
	{"noise.ppm", "-modulate", "120", "out.ppm"},
	{"noise.ppm", "-modulate", "90,120,30", "out.ppm"},
	{"noise.ppm", "-define", "modulate:colorspace=hsb", "-modulate", "90,120,30", "out.ppm"},
	{"noise.ppm", "-channel", "RB", "-evaluate add 5", "out.ppm"},
	{"noise.ppm", "-channel", "G", "-evaluate", "set", "50%", "out.ppm"},
	{"noise.ppm", "-channel", "R", "-gamma", "2", "+channel", "-evaluate add 5", "out.ppm"},
	{"noise.ppm", "-channel", "zz", "-evaluate add 5", "out.ppm"},
	{"noise.ppm", "-channel", "red,blue", "-normalize", "out.ppm"},
	{"noise.ppm", "-channel", "G", "-threshold", "50%", "out.ppm"},
}

// transforms are the options for the comparison of the operations that change the size and the shape. The character ; is between two
// command lines. Each command line operates on more than one file.
const transforms = `-resize 7x5!;-resize 50%;-resize 200%x100%;-resize 9;-resize x9;-resize 9x9>;-resize 2x2<;-resize 5x9^;-resize 20@;-resize 0x0;-resize 3:2;-resize foo;
-filter Mitchell -resize 9x9;-filter point -resize 9x9;-filter cubic -define filter:b=0.2 -define filter:c=0.5 -resize 9x9;-define filter:filter=Gaussian -define filter:sigma=0.7 -resize 2x2;
-define filter:window=Kaiser -define filter:alpha=3 -define filter:kaiser-alpha=2 -resize 9x9;-define filter:lobes=2 -define filter:blur=0.9 -filter Lanczos -resize 9x9;-set option:filter:support 1.5 -resize 9x9;
-define filter:win-support=2 -filter Hann -resize 9x9;-filter MagicKernelSharp2021 -define filter:sharp-grid=output -resize 9x9;
-sample 9x9;-sample 2x3!;-define sample:offset=0 -sample 2x2;-define sample:offset=80x20 -sample 2x2;-scale 9x2!;-scale 50%;-adaptive-resize 9x9;-interpolate Catrom -interpolative-resize 9x9;-interpolative-resize 9x9;
-density 72 -resample 144;-density 72 -resample 100x36;-resample foo;-page 8x9+1+2 -resize 200%;-thumbnail 2x2;-thumbnail 9x9 -format %[Thumb::URI],%[Thumb::Size],%[Thumb::Image::Width]x%[Thumb::Image::Height],%[Thumb::Document::Pages],%[Thumb::MTime] -write info:out.txt;
-flip;-flop;-transpose;-transverse;-orient RightTop -auto-orient;-orient BottomLeft -auto-orient;
-crop 2x2+1+1;-crop 2x3;-crop 2x2@;-crop 2x2+1+1@;-crop 3x1-1+1@!;-crop 50x50%+1+0;-gravity center -crop 2x2+0+0;-gravity southeast -crop 50%;-crop 2x2+1+1!;-crop 0x0+1+1;-crop 5x5+50+50;-crop 9x9;-crop x;-repage 9x9+3+3 -crop 4x4;-crop 2:1;
-chop 1x1;-chop 1x1+1+1;-gravity east -chop 1x0;-chop 50x50;-shave 1;-shave 1x0;-shave 25%;-shave 50;-roll +1+2;-roll -1-1;-roll +50+50%;-roll 5;
-extent 6x6;-background red -gravity center -extent 6x6;-extent 6x6-1-1;-extent 0x6;-extent 3x3+1+1;-extent x;-extent 200%;
-splice 2x1;-splice 2x1+1+1;-background red -gravity west -splice 2x1;-gravity center -splice 2x2;-gravity southeast -splice 1x2;-gravity north -splice 3x1+1;-gravity east -splice 1x2;-gravity southwest -splice 1x2;
-trim;-fuzz 30% -trim;-bordercolor red -background blue -extent 9x9-2-2 -trim;-background blue -extent 9x9-2-2 -define trim:edges=north,west -trim;-background blue -extent 9x9-2-2 -define trim:edges=zork -trim;
-background blue -extent 9x9-2-2 -define trim:minSize=6x7 -gravity center -trim;-background blue -extent 9x9-2-2 -define trim:percent-background=50% -trim;-extent 9x9-2-2 -define trim:percent-background=100 -define trim:background-color=red -trim;
-rotate 90;-rotate -180;-rotate 30;-background red -rotate -100;-rotate 90>;-rotate 90<;-rotate 45x;-rotate foo;-shear 10;-shear 10x20;-shear 0x20;-shear 90;-shear foo;-background blue -shear 30x-10;
-distort SRT 30;+distort SRT 30;-distort ScaleRotateTranslate 1.5,20;-distort srt 1,1,0.5,10;+distort Perspective 0,0,1,1,4,0,4,0,0,4,0,5,4,4,3,3;-distort Affine 0,0,1,1;-distort Affine 1,2;-distort Zork 1;-distort SRT x;-distort Arc 60;+distort Polar 0;
-virtual-pixel tile -distort SRT 30;-virtual-pixel none +distort SRT 0.5,30;-virtual-pixel mirror -distort Barrel 0.2,0,0;-virtual-pixel checker-tile -background red -distort SRT 0.4,10;-interpolate nearest -filter point -distort SRT 30;
-mattecolor blue -distort PerspectiveProjection 1,0,0,0,1,0,0.4,0.3;-define distort:viewport=6x6-1-1 -distort SRT 30;-define distort:viewport=zz -distort SRT 30;-define distort:scale=2 -distort SRT 30;-define distort:scale=0 -distort SRT 30;
-distort Resize 7x7!;-distort Resize 200%;-distort Resize foo;-define shepards:power=3 -distort Shepards 0,0,1,1,3,3,2,3;-distort Affine 1,1,1,1,1,1,1,1,2,2,2,2;-distort DePolar 0;-distort BilinearForward 0,0,0,0,4,0,4,1,4,4,4,4,0,4,1,4`

// compositions are the command lines for the options that put images on other images. The character ; is between two command lines.
const compositions = `noise.ppm red.ppm -composite;noise.ppm pair.pam -composite;noise.ppm -composite;red.ppm gray.pgm -geometry +1+2 -composite;gray.pgm noise.ppm -geometry +1 -composite;
noise.ppm ( gray.pgm -geometry 2x2-1+1 ) -composite;noise.ppm ( gray.pgm -geometry 200%-1+1 ) -composite;noise.ppm gray.pgm -geometry 5x5 -composite;noise.ppm gray.pgm -geometry +1+1 +geometry -composite;noise.ppm -geometry foo;
noise.ppm gray.pgm -gravity center -composite;noise.ppm gray.pgm -gravity southeast -geometry +1 -composite;noise.ppm gray.pgm -gravity west -geometry 2x2+1+1 -composite;noise.ppm gray.pgm -gravity south -compose multiply -composite;
noise.ppm red.ppm -compose dst-in -composite;noise.ppm gray.pgm -compose src -composite;noise.ppm gray.pgm -compose src -define compose:clip-to-self=true -composite;noise.ppm gray.pgm -compose src -define compose:outside-overlay=false -composite;
noise.ppm red.ppm -compose blend -define compose:args=30x50 -composite;noise.ppm red.ppm -compose dissolve -set option:compose:args 30 -composite;noise.ppm red.ppm -compose mathematics -define compose:args=0.5,0.2,0.1,0 -composite;
noise.ppm red.ppm -compose hue -define compose:colorspace=HSL -composite;noise.ppm red.ppm -compose luminize -define compose:illuminant=D50 -define compose:colorspace=LCHuv -composite;noise.ppm red.ppm -compose zork -composite;
noise.ppm red.ppm -compose plus -define compose:clamp=off -composite;noise.ppm red.ppm -channel G -compose screen -composite;noise.ppm gray.pgm -fuzz 40% -compose change-mask -composite;noise.ppm gray.pgm -intensity average -compose bumpmap -composite;
noise.ppm gray.pgm -compose blur -define compose:args=2 -composite;noise.ppm gray.pgm -compose blur -composite;noise.ppm gray.pgm -virtual-pixel tile -interpolate integer -compose displace -define compose:args=3 -composite;
noise.ppm red.ppm gray.pgm -composite;noise.ppm red.ppm gray.pgm -geometry +1+0 -composite;noise.ppm red.ppm gray.pgm noise.ppm red.ppm -composite;noise.ppm red.ppm gray.pgm -compose multiply -composite;noise.ppm red.ppm gray.pgm -compose dst-out -composite;
noise.ppm red.ppm gray.pgm -compose blend -define compose:args=30 -composite;noise.ppm red.ppm gray.pgm -compose displace -define compose:args=2x3 -composite;noise.ppm gray.pgm gray.pgm -compose distort -define compose:args=2x3 -composite;
noise.ppm red.ppm gray.pgm -compose seamless-blend -define compose:args=5 -composite;noise.ppm red.ppm gray.pgm -compose saliency-blend -define compose:args=5 -composite;pair.pam noise.ppm gray.pgm -composite;
noise.ppm red.ppm +composite;noise.ppm -flatten;noise.ppm ( gray.pgm -repage +2+3 ) -flatten;pair.pam -flatten;-background red pair.pam -flatten;-background none noise.ppm -repage 6x7+1+1 -flatten;gray.pgm -background red -repage 6x7+1+1 -flatten;
noise.ppm ( gray.pgm -repage +2+3 ) -mosaic;noise.ppm ( gray.pgm -repage -1-1 ) -mosaic;noise.ppm -repage 9x2 ( gray.pgm -repage +7+3 ) -mosaic;noise.ppm ( gray.pgm -repage -1-1 ) -layers merge;( noise.ppm -repage +2+3 ) ( gray.pgm -repage +1+4 ) -layers merge;
noise.ppm ( gray.pgm -repage -1-1 ) ( red.ppm -repage -2+3 ) -layers trim-bounds;noise.ppm ( gray.pgm -repage +1+1 -set compose multiply ) red.ppm -layers flatten;noise.ppm ( gray.pgm -repage +1+1 ) -compose multiply -flatten;noise.ppm gray.pgm -layers coalesce;
noise.ppm null: gray.pgm -layers composite;noise.ppm null: gray.pgm red.ppm -layers composite;noise.ppm red.ppm null: gray.pgm -layers composite;noise.ppm red.ppm null: gray.pgm pair.pam -layers composite;noise.ppm gray.pgm -layers composite;
noise.ppm red.ppm red.ppm null: gray.pgm noise.ppm -gravity center -geometry +1+0 -compose multiply -layers composite;noise.ppm null: ( gray.pgm -set delay 7 ) ( red.ppm -set delay 9 -repage +1+1 ) -layers composite;noise.ppm -layers zork;
noise.ppm -compose multiply -background gray -extent 6x6-1-1;noise.ppm -compose src -background red -gravity center -extent 6x3;pair.pam -compose copy -background red -extent 3x3-1-1;gray.pgm -compose xor -background red -extent 5x5`

// compositionLines returns the command lines for [compositions].
func compositionLines() [][]string {
	var lines [][]string
	for text := range strings.SplitSeq(compositions, ";") {
		lines = append(lines, append(strings.Fields(text), "-write", "out%d.pam", "-format", "%wx%h %g %x %T %[colorspace] %[channels]|", "info:"))
	}
	return lines
}

// alphas are the command lines for the option -alpha. Each one gets a color image, a gray image and an image with alpha.
const alphas = `-alpha activate;-alpha associate;-alpha copy;-alpha deactivate;-alpha discrete;-alpha disassociate;-alpha extract;-alpha off;-alpha off-if-opaque;-alpha on;-alpha opaque;
-alpha set;-alpha reset;-alpha shape;-alpha transparent;-alpha zork;-background red -alpha remove;-background none -alpha remove;-background #20406080 -alpha background;-background red -alpha shape;
-alpha off -alpha on;-channel R -alpha extract;-intensity average -alpha copy;-colorspace gray -alpha copy;-alpha copy -negate;-alpha copy -flatten;-alpha discrete -evaluate multiply 0.5;
-alpha deactivate -negate;-alpha deactivate -channel A -negate;-alpha deactivate -resize 5x3;-alpha deactivate -posterize 3;-alpha deactivate -alpha off;-alpha deactivate -alpha activate -negate;
-alpha associate -gamma 2 -alpha disassociate;-alpha associate -level 10%;-alpha associate -normalize;-alpha associate -colorspace CMYK;-alpha associate -fill red -colorize 30;-alpha associate -flatten`

// alphaLines returns the command lines for [alphas].
func alphaLines() [][]string {
	var lines [][]string
	for text := range strings.SplitSeq(alphas, ";") {
		for _, input := range []string{"noise.ppm", "gray.pgm", "pair.pam"} {
			lines = append(lines, slices.Concat([]string{input}, strings.Fields(text), []string{"-write", "out%d.pam", "-format", "%A %r|", "info:"}))
		}
	}
	return lines
}

// transformLines returns the command lines for [transforms]. The result has the samples and the information of each image.
func transformLines() [][]string {
	var lines [][]string
	for text := range strings.SplitSeq(transforms, ";") {
		for _, input := range []string{"noise.ppm", "gray.pgm", "pair.pam"} {
			lines = append(lines, slices.Concat([]string{input}, strings.Fields(text), []string{"-write", "out.pam", "-format", "%wx%h %g %x %[colorspace]|", "info:"}))
		}
	}
	return append(lines, []string{"noise.ppm[2x2+1+1]", "out.ppm"}, []string{"noise.ppm[9x9]", "out.ppm"}, []string{"-extract", "2x2+1+0", "noise.ppm", "out.ppm"})
}

// TestReference compares the results of command lines with those of the C program. The messages can be different.
func TestReference(t *testing.T) {
	compareAll(t, slices.Concat(lines, transformLines(), compositionLines(), alphaLines(), neighborLines()))
}

// compareAll compares the results of command lines with those of the C program.
//
// Parameters:
//   - lines: the arguments of each command line.
func compareAll(t *testing.T, lines [][]string) {
	t.Helper()
	program := reftest.Find(t)
	t.Chdir(t.TempDir())
	for name, data := range sources {
		if err := os.WriteFile(name, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range lines {
		var want, got result
		output, err := program.Try(nil, args...)
		if e, failed := err.(*exec.ExitError); failed {
			want.Code = e.ExitCode()
		} else if err != nil {
			t.Fatal(err)
		}
		want.Output, want.Files = hideTimes(string(output)), files(t)

		var stdout, stderr bytes.Buffer
		got.Code = run(args, strings.NewReader(""), &stdout, &stderr)
		got.Output, got.Files = hideTimes(stdout.String()), files(t)
		if got.Code != want.Code || got.Output != want.Output {
			t.Errorf("%q:\nthe result is %d, %q\nand not       %d, %q\nmessages: %s", args, got.Code, got.Output, want.Code, want.Output, &stderr)
		}
		if len(got.Files) != len(want.Files) {
			t.Errorf("%q: the number of files is %d, not %d", args, len(got.Files), len(want.Files))
		}
		for name, data := range want.Files {
			if hideTimes(got.Files[name]) != hideTimes(data) {
				t.Errorf("%q: the file %s is %.200q\nand not %.200q", args, name, got.Files[name], data)
			}
		}
	}
}

// toolLines are the command lines for the tools with their own rules. The character ; is between two command lines.
const toolLines = `identify red.ppm noise.ppm;identify pair.pam;identify -format %f:%n:%s:%p:%w: pair.pam red.ppm;identify -verbose pair.pam;
identify -foo red.ppm;identify red.ppm -resize 50%;identify red.ppm -format %w noise.ppm;identify -format;
identify -verbose -format %w red.ppm;identify -list compose;identify -evaluate add 5 -format %[mean] red.ppm;identify -colorspace gray red.ppm;
identify -strip -set comment hi -format %c red.ppm;identify *.pgm;identify -depth 8 -precision 3 -verbose red.ppm noise.ppm;
mogrify red.ppm;mogrify -flip noise.ppm;mogrify -flip red.ppm nofile noise.ppm;mogrify -flop red.ppm -flip noise.ppm;mogrify -format pam noise.ppm;
mogrify -path sub -evaluate add 5 noise.ppm pair.pam;mogrify -path sub -format pgm pair.pam;mogrify -foo red.ppm;mogrify -path nodir red.ppm;mogrify -resize 50%;
mogrify -flop +remap pair.pam;mogrify -format ppm pair.pam;mogrify ppm:noise.ppm;mogrify -format pgm ppm:noise.ppm;mogrify -flip wrong.pam;
mogrify -depth 8 -size 3x2 -crop 2x2+1+0 noise.ppm red.ppm;mogrify -flip -- noise.ppm;mogrify -format;mogrify -set comment %w noise.ppm;
mogrify -flip many%d.ppm;mogrify -colors 3 -flip -colorspace gray noise.ppm;mogrify -write out.ppm -flip noise.ppm;mogrify -flip *.ppm;
convert noise.ppm -set comment %w -format %c info:;convert noise.ppm -resize 50% out.pam`

// inDirectory runs a program in a new directory with the files for the tests. It returns the output, the exit code and all files.
//
// Parameters:
//   - program: runs the program and returns its output and exit code.
func inDirectory(t *testing.T, program func() (string, int)) result {
	t.Helper()
	t.Chdir(t.TempDir())
	names := map[string]string{"wrong.pam": sources["noise.ppm"], "many%d.ppm": sources["noise.ppm"]}
	maps.Copy(names, sources)
	for name, data := range names {
		if err := os.WriteFile(name, []byte(data), 0o640); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir("sub", 0o755); err != nil {
		t.Fatal(err)
	}
	r := result{Files: map[string]string{}}
	r.Output, r.Code = program()
	r.Output = hideTimes(r.Output)
	err := filepath.WalkDir(".", func(path string, e fs.DirEntry, err error) error {
		if err != nil || !e.Type().IsRegular() {
			return err
		}
		info, err := e.Info()
		if err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		r.Files[path] = info.Mode().String() + hideTimes(string(data))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// TestTools compares the tools with the C program.
func TestTools(t *testing.T) {
	program := reftest.Find(t)
	for line := range strings.SplitSeq(toolLines, ";") {
		compareResults(t, program, strings.Fields(line), func() {}, func(text string) string { return text })
	}
}

// compareResults compares the output, the exit code and the files of a command line with those of the C program.
//
// Parameters:
//   - program: the C program.
//   - args: the arguments.
//   - prepare: makes more files in the current directory.
//   - clean: removes the text from the output that is different for each installation.
func compareResults(t *testing.T, program reftest.Program, args []string, prepare func(), clean func(string) string) {
	t.Helper()
	want := inDirectory(t, func() (string, int) {
		prepare()
		output, err := program.Try(nil, args...)
		if e, failed := err.(*exec.ExitError); failed {
			return clean(string(output)), e.ExitCode()
		}
		return clean(string(output)), 0
	})
	var stderr bytes.Buffer
	got := inDirectory(t, func() (string, int) {
		prepare()
		var stdout bytes.Buffer
		code := run(args, strings.NewReader(""), &stdout, &stderr)
		return clean(stdout.String()), code
	})
	if got.Code != want.Code || got.Output != want.Output {
		t.Errorf("%q:\nthe result is %d, %q\nand not       %d, %q\nmessages: %s", args, got.Code, got.Output, want.Code, want.Output, &stderr)
	}
	for name := range want.Files {
		if got.Files[name] != want.Files[name] {
			t.Errorf("%q: the file %s is %.200q\nand not %.200q", args, name, got.Files[name], want.Files[name])
		}
	}
	if len(got.Files) != len(want.Files) {
		t.Errorf("%q: the number of files is %d, not %d", args, len(got.Files), len(want.Files))
	}
}

// rules is a policy file for the tests.
const rules = `<?xml version="1.0"?>
<!DOCTYPE policymap [ <!ELEMENT policymap (policy)*> ]>
<policymap>
  <!-- <policy domain="path" rights="none" pattern="*"/> -->
  <policy domain="resource" name="width" value="0.1KP"/>
  <policy domain="Resource" name="time" value="1 hour"/>
  <policy domain="resource" name="throttle" value="5"/>
  <policy domain="cache" name="shared-secret" value="x" stealth="true"/>
  <policy domain="coder" rights="none" pattern="{PPM,PAM,XC}"/>
  <policy domain="coder" rights="read | write" pattern="PNM"/>
  <policy domain="coder" rights="read" pattern="PBM"/>
  <policy domain="path" rights="none" pattern="*/secret/*"/>
  <policy domain="path" rights="read" pattern="*/fixed/*"/>
  <policy domain="path" rights="none" pattern="-"/>
  <policy domain="system" name="symlink" rights="none" pattern="follow"/>
  <policy domain="system" name="precision" value="3"/>
  <policy domain="system" name="filename:literal" value="true"/>
</policymap>`

// policyLines are the command lines for the security rules and for the limits. The character ; is between two command lines.
const policyLines = `-list policy;a.pgm b.pgm;a.pgm b.ppm;a.pgm b.pnm;a.pgm b.pbm;a.pbm b.pgm;a.ppm b.pgm;a.pgm secret/b.pgm;secret/a.pgm b.pgm;
fixed/a.pgm b.pgm;a.pgm fixed/b.pgm;link/a.pgm b.pgm;a.pgm link/b.pgm;fixed/../secret/a.pgm b.pgm;a.pgm pgm:-;pgm:- b.pgm;a.pgm b%d.pgm;canvas:red b.pgm;
xc:red b.pgm;a.pgm null:;a.pgm -format %[mean] info:b.txt;a.pgm -resize 101x1! b.pgm;a.pgm -resize 100x1! b.pgm;a.pgm -limit width 1KP -resize 101x1! b.pgm;
a.pgm -limit width 2 -resize 3x1! b.pgm;mogrify -flip a.pgm;mogrify -flip fixed/a.pgm;identify secret/a.pgm;-limit throttle 3 -limit file 3 -limit thread 1 -limit time 2hours -list resource null:`

// limitLines are the command lines for the limits without a policy file. The character ; is between two command lines.
const limitLines = `-limit width 8KP -limit height 1KB -limit area 32MP -limit list-length 1000 -limit memory 512MiB -limit map 1e9 -limit file 77 -limit thread 1 -limit time 2hours -list resource null:;
-limit thread 1 -limit file 3 -list resource null:;-limit list-length 12345678 -limit time 90 -limit thread 0 -limit file 3 -cache 2GiB -limit throttle unlimited -list resource null:;
-limit width 3 -size 4x1 xc:red info:;-limit width 4 -size 4x1 xc:red info:;-limit height 1 xc:red -resize 200% info:;-limit zork 3 xc:red info:;-limit width -3 xc:red info:;
-limit width 1e30 xc:red info:;-limit width abc xc:red info:;-cache abc xc:red info:;+limit xc:red info:;-limit memory 10 -limit map 10 -limit disk 0 -size 100x100 xc:red info:;
-limit area 10 -limit disk 0 -size 100x100 xc:red info:;-limit list-length 3 many.pgm info:;-limit list-length 4 many.pgm info:;-limit list-length 1 xc:red info:;
-limit list-length 2 xc:red xc:red info:;-limit width unlimited xc:red info:`

// TestModules compares the groups of the formats with the C program. The security rules use them.
func TestModules(t *testing.T) {
	want := map[string]string{}
	for line := range strings.Lines(string(reftest.Find(t).Run(t, nil, "-list", "coder"))) {
		if f := strings.Fields(line); len(f) == 2 {
			want[f[0]] = f[1]
		}
	}
	for _, f := range format.All() {
		if f.Module == "JBIG" || f.Module == "WMF" {
			continue // The reference build does not have the libraries for these modules.
		}
		group, found := want[f.Name]
		if !found {
			group = f.Name
		}
		if f.Group() != group {
			t.Errorf("%s has the module %s, not %s", f.Name, f.Group(), group)
		}
	}
}

// TestPolicy compares the effect of a policy file and of the limits with the C program.
func TestPolicy(t *testing.T) {
	program := reftest.Find(t)
	image := "P2 3 2 9 1 2 3 4 5 6\n"
	t.Setenv("HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	configuration := t.TempDir()
	if err := os.WriteFile(filepath.Join(configuration, "policy.xml"), []byte(rules), 0o644); err != nil {
		t.Fatal(err)
	}
	// The C program also shows the rules of its own installation.
	installed := regexp.MustCompile(`(?s)Path: [^\[\n]*/etc/.*?\n\n`)
	for path, lines := range map[string]string{configuration: policyLines, "": limitLines} {
		t.Setenv("MAGICK_CONFIGURE_PATH", path)
		for line := range strings.SplitSeq(lines, ";") {
			args := strings.Fields(line)
			compareResults(t, program.With("MAGICK_CONFIGURE_PATH="+path), args, func() {
				for _, name := range []string{"secret", "fixed"} {
					if err := errors.Join(os.Mkdir(name, 0o755), os.WriteFile(name+"/a.pgm", []byte(image), 0o644)); err != nil {
						t.Fatal(err)
					}
				}
				for name, data := range map[string]string{"a.pgm": image, "a.pbm": "P1 1 1 0\n", "a.ppm": "P3 1 1 9 1 2 3\n",
					"many.pgm": strings.Repeat("P5 1 1 255\n1", 3)} {
					if err := os.WriteFile(name, []byte(data), 0o644); err != nil {
						t.Fatal(err)
					}
				}
				if err := os.Symlink("fixed", "link"); err != nil {
					t.Skip(err)
				}
			}, func(text string) string { return installed.ReplaceAllString(text, "") })
		}
	}
	t.Setenv("MAGICK_CONFIGURE_PATH", configuration)
	if err := os.WriteFile(filepath.Join(configuration, "policy.xml"), []byte("<policymap><policy domain='zork'/>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := run([]string{"xc:red", "null:"}, nil, io.Discard, io.Discard); code != 1 {
		t.Errorf("the code for an incorrect policy file is %d", code)
	}
}

// TestStreams reads the standard input and writes the standard output.
func TestStreams(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"-", "-compress", "None", "pgm:-"}, strings.NewReader("P2 2 1 255 1 2\n"), &stdout, &stderr); code != 0 || stdout.String() != "P2\n2 1\n255\n1 2\n" {
		t.Errorf("the result is %d, %q, %s", code, &stdout, &stderr)
	}
}

// TestInformation examines the arguments that show information about the program.
func TestInformation(t *testing.T) {
	for _, test := range []struct {
		args, stdout, stderr string
		code                 int
	}{
		{"-version", "Version: PictureMagic", "", 0}, {"--help", "Usage: picmagic", "", 0}, {"-list format", "PPM  rw+   Portable", "", 0},
		{"-list gravity", "None\nCenter\n", "", 0}, {"-list zork", "", "unrecognized list type", 1}, {"", "", "Usage: picmagic", 1},
		{"a.ppm", "", "invalid argument 'a.ppm'", 1}, {"a.ppm -foo b.ppm", "", "unable to open image", 1},
	} {
		var stdout, stderr bytes.Buffer
		code := run(strings.Fields(test.args), nil, &stdout, &stderr)
		if code != test.code || !strings.Contains(stdout.String(), test.stdout) || !strings.Contains(stderr.String(), test.stderr) {
			t.Errorf("%q gives %d, %q, %q", test.args, code, &stdout, &stderr)
		}
	}
}

// TestLedger compares the states of the options in the ledger with the program.
func TestLedger(t *testing.T) {
	entries, err := ledger.Read()
	if err != nil {
		t.Fatal(err)
	}
	ported := []ledger.State{ledger.Done, ledger.Partial}
	for _, e := range entries {
		if e.Kind != "command" || strings.Contains(strings.ToLower(e.Note), "only in the library") {
			continue
		}
		o := command.FindOption(e.Name)
		if o == nil {
			t.Errorf("the option %s is not known", e.Name)
			continue
		}
		if o.Flags&command.Other != 0 {
			continue // Only a tool has the option.
		}
		if o.Supported() != slices.Contains(ported, e.State) {
			t.Errorf("%s: the state is %q, but the program has the option: %v", e.Name, e.State, o.Supported())
		}
	}
}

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

import (
	"slices"
	"strings"
)

// masks are the options that set the masks for the tests. The character ; is between two items. The file gray.pgm is smaller or larger
// than some images, thus these masks also have a part outside of their file.
const masks = `-region 3x2+1+1;-gravity center -region 50%x50%;-write-mask gray.pgm;-clip-mask noise.ppm;-read-mask gray.pgm;
-read-mask gray.pgm -write-mask noise.ppm;-region 3x2+1+1 +region;-region 9x9-7-7`

// maskedOperations are the operations for each item of [masks]. The character _ is a space in an argument.
const maskedOperations = `-negate;-channel R -negate;-channel RA -evaluate multiply 0.5;-modulate 50,120;-gamma 2;-level 10%,80%;-colorspace gray;-colorspace HSL;
-blur 0x1;-morphology smooth square;-emboss 1;-unsharp 0x1;-charcoal 1;-statistic median 3x3;-kuwahara 1;-paint 1;-edge 1;-motion-blur 0x2+30;
-sepia-tone 80%;-solarize 50%;-threshold 50%;-ordered-dither o2x2;-tint 50;-fill red -opaque white;-fuzz 30% -transparent red;-swirl 90;-implode 0.3;
-fx u/2;-alpha transparent;-alpha copy;-alpha opaque;-alpha extract;-color-matrix 0.5;-function polynomial 2,0;-normalize;-auto-gamma;-auto-level;
-flip -negate;-flop -negate;-transpose -negate;-reshape 2x2 -negate;-rotate 90 -negate;-crop 2x2+1+1 -negate;-shave 1x1 -negate;-chop 1x1 -negate;-trim -negate;
-sample 6x6! -negate;-resize 6x6! -negate;-scale 6x6! -negate;-border 1 -negate;-extent 6x6 -negate;-shear 10 -negate;-roll +1+1 -negate;-draw rectangle_0,0,1,1 -negate;-draw circle_2,2,2,3;-fill blue -draw color_1,1,floodfill;-fuzz 20% -fill blue -floodfill +1+1 red;-vignette 0x1+0+0 -negate;-adaptive-blur 0x1;red.ppm -clut;red.ppm -hald-clut;
red.ppm -composite;red.ppm -compose multiply -composite;red.ppm -compose copy -composite;-separate -negate;red.ppm -append -negate;red.ppm +append -negate;red.ppm -flatten -negate;
-channel-fx red=>green;-channel-fx red=>write-mask;-channel-fx red=>read-mask;-channel-fx write-mask=>red;-channel-fx read-mask=>blue;-channel-fx red=0.5`

// readMasked are command lines that use the pixels that a read mask accepts.
const readMasked = `( noise.ppm -read-mask gray.pgm ) red.ppm -compose copy -composite;red.ppm ( noise.ppm -read-mask gray.pgm ) -compose copy -composite;
red.ppm ( noise.ppm -read-mask gray.pgm ) -compose intensity -composite;red.ppm ( noise.ppm -read-mask gray.pgm ) -composite;
( noise.ppm -read-mask gray.pgm ) ( noise.ppm -flip ) -metric RMSE -compare;noise.ppm ( noise.ppm -flip -read-mask gray.pgm ) -metric RMSE -compare`

// init adds the command lines for the masks to the comparison with the C program.
func init() {
	const values = "%[mean] %[standard-deviation] %[fx:minima] %[fx:maxima.g] %[min] %[max] %#|"
	for operation := range strings.SplitSeq(maskedOperations, ";") {
		arguments := strings.Fields(operation)
		for i, text := range arguments {
			arguments[i] = strings.ReplaceAll(text, "_", " ")
		}
		for mask := range strings.SplitSeq(masks, ";") {
			for _, input := range []string{"noise.ppm", "gray.pgm"} {
				lines = append(lines, slices.Concat([]string{input}, strings.Fields(mask), arguments, []string{"out.pam"}))
			}
		}
	}
	for mask := range strings.SplitSeq(masks, ";") {
		lines = append(lines, slices.Concat([]string{"noise.ppm", "gray.pgm"}, strings.Fields(mask), []string{"-precision", "5", "-format", values, "info:"}))
	}
	for line := range strings.SplitSeq(readMasked, ";") {
		lines = append(lines, append(strings.Fields(line), "out.pam"))
	}
	for metric := range strings.FieldsSeq("AE DPC DSSIM Fuzz MAE MEPP MSE NCC PAE PDC PHASE PHASH PSNR RMSE SSIM") {
		lines = append(lines, strings.Fields("( noise.ppm -read-mask gray.pgm ) ( noise.ppm -flip ) -precision 5 -metric "+metric+" -compare -format %[distortion] info:"))
	}
	for line := range strings.SplitSeq("-mask gray.pgm;+mask;-region foo;-write-mask nofile;-clip;-clip-path a;+clip-path a;+clip;+clip-mask;+write-mask;+read-mask;-write-mask gray.pgm +read-mask -negate +write-mask;-read-mask gray.pgm -flip +region", ";") {
		lines = append(lines, slices.Concat([]string{"noise.ppm"}, strings.Fields(line), []string{"-write", "out.pam", "-format", "%[channels]", "info:"}))
	}
}

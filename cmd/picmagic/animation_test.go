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

// animated are the images of an animation for the tests. The character ; is between two animations.
const animated = `noise.ppm ( noise.ppm -crop 2x2+1+1 -evaluate set 30% -set delay 7 ) ( red.ppm -set dispose previous -repage 4x4+1+2 -set delay 3x50 ) noise.ppm;
noise.ppm noise.ppm ( noise.ppm -transparent #1f63f0 -set delay 20 ) noise.ppm noise.ppm ( noise.ppm -flip -set delay 5 );
( red.ppm -repage 9x8+2+3 -set dispose background ) ( noise.ppm -repage 9x8+3+1 -set dispose previous ) ( noise.ppm -alpha copy -repage 9x8-1+6 -set delay 9 ) ( gray.pgm -repage 9x8+7+1 );
( noise.ppm -alpha copy ) ( noise.ppm -flop -alpha copy -set delay 9 -set dispose background ) ( noise.ppm -negate -alpha copy ) ( noise.ppm -alpha transparent ) ( noise.ppm -alpha copy );
( noise.ppm -alpha copy -threshold 50% ) ( noise.ppm -alpha copy -flip -channel A -threshold 40% ) ( noise.ppm -alpha copy -flop -channel A -threshold 40% ) ( noise.ppm -alpha copy -channel A -threshold 60% );
noise.ppm ( noise.ppm -alpha copy -alpha off ) ( noise.ppm -alpha copy -alpha on -set dispose background );( noise.ppm -alpha copy -alpha off ) ( red.ppm -alpha off ) noise.ppm;gray.pgm ( gray.pgm -flip ) ( gray.pgm -flip -alpha copy ) ( gray.pgm -alpha copy );noise.ppm;pair.pam;red.ppm ( red.ppm -set delay 3 ) ( red.ppm -set delay 5 )
( noise.ppm -set delay 5 );( red.ppm -set delay 0 ) ( gray.pgm -set delay 4 ) ( noise.ppm -set delay 0 );( red.ppm -loop 3 -set delay 13x1000 ) ( red.ppm -set delay 17x1000 -set dispose previous )`

// animationMethods are the options for each animation in the tests.
const animationMethods = `-coalesce;-layers coalesce;-layers dispose;-deconstruct;-layers compare-any;-layers compare-clear;-layers compare-overlay;-layers optimize-frame;
-layers optimize-plus;-layers optimize-transparency;-layers optimize;-layers remove-dups;-layers remove-zero;-fuzz 30% -layers compare-any;-fuzz 30% -layers optimize-frame;
-fuzz 30% -layers optimize-transparency;-fuzz 30% -layers remove-dups;-coalesce -layers optimize-frame;-coalesce -layers optimize-plus;-coalesce -layers optimize-transparency;
-coalesce -fuzz 30% -layers optimize-plus;-coalesce -layers optimize-plus -layers dispose;-coalesce -fuzz 20% -layers optimize-frame -coalesce;
-channel R -layers optimize-transparency;-colors 5 -layers optimize;-dither none -layers optimize;-colorspace CMYK -layers dispose;-colorspace CMYK -coalesce -layers optimize-frame;-background red -layers dispose;-colorspace CMYK -layers optimize;-colorspace HSL -layers compare-any`

// init adds the command lines for [animated] to the comparison with the C program.
func init() {
	for animation := range strings.SplitSeq(animated, ";") {
		for method := range strings.SplitSeq(animationMethods, ";") {
			lines = append(lines, slices.Concat(strings.Fields(animation), strings.Fields(method),
				[]string{"-write", "out%d.pam", "-format", "%wx%h %g %D %T %f|", "info:"}))
		}
	}
}

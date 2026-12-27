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

// neighbors are the options for the comparison of the operations that use the pixels around each pixel. The character | is between two
// command lines. Each command line operates on more than one file.
const neighbors = `-blur 0x1|-blur 1|-blur 2x0.8|-blur x2|-blur 0|-blur 0x0|-blur foo|-blur 0x-1|-blur 50%|-gaussian-blur 0x1|-gaussian-blur 1x3|-gaussian-blur foo|
-sharpen 0x1|-sharpen 2|-sharpen 0x0|-sharpen foo|-sharpen 1x1000000|-edge 1|-edge 0|-edge x3|-edge foo|-emboss 0x1|-emboss 1|-emboss 0x0|-emboss foo|-emboss 1x1000000|
-unsharp 0x1|-unsharp 1|-unsharp 0x1+2+0|-unsharp 0x1+0.5+0.2|-unsharp 0x1+0+0|-unsharp foo|-channel R -blur 0x1|-channel RA -unsharp 0x1|-channel G -emboss 0x1|
-convolve 1,2,3,4,5,6,7,8,9|-convolve 3x1:1,0,-1|-convolve 1,2|-convolve 1|-convolve foo|-convolve 1,2,1;Disk:1|-convolve Sobel|-convolve 3x1:1,-,1|-convolve @kernel.txt|-convolve @nofile|
-virtual-pixel black -blur 0x1|-virtual-pixel none -blur 0x1|-virtual-pixel background -background blue -edge 1|-virtual-pixel tile -morphology Dilate Disk:2|
-bias 20% -convolve Sobel|-bias 1000 -blur 0x1|-define convolve:bias=foo -convolve Sobel|-define convolve:scale=50%,200% -convolve Sobel|-define convolve:scale=! -blur 0x1|
-define convolve:scale=^ -convolve Sobel|-define convolve:scale=2,1 -edge 1|-define convolve:scale=foo -edge 1|-define convolve:scale=-1 -morphology Convolve Sobel:>|
-define convolve:scale=2! -morphology Dilate Disk|-bias 50% -morphology Erode Disk|
-morphology Erode Disk|-morphology dilate:2 Diamond|-morphology Open,2 Square|-morphology Open:-1 Square:1|-morphology Dilate:0 Square|-morphology Dilate: Square|
-morphology Dilate:x Square|-morphology Dilate::2 Square|-morphology Zork Square|-morphology Undefined Square|-morphology Dilate Zork|-morphology Dilate 3x3:1,1|
-morphology Hit-And-Miss Edges|-morphology HMT Corners|-morphology Thinning:-1 Skeleton|-morphology Thicken:3 LineEnds|-morphology Distance Euclidean|
-morphology Correlate:2 3x1:0.2,0.3,0.4|-morphology smooth Octagon|-morphology EdgeOut Plus|-morphology Edge Cross|-morphology BottomHat Disk:1|-morphology CloseI Disk:1|
-intensity Brightness -morphology DilateI Disk:1|-define morphology:compose=Plus -morphology Dilate Disk:1;Plus:2|-define morphology:compose=None -morphology HMT Corners|
-define morphology:compose=Darken -morphology Edge Disk:1;Plus:2|-define morphology:compose=zork -morphology Dilate Disk:1;Plus:2|-define morphology:showkernel=1 -morphology Dilate Disk|
-alpha copy -blur 0x1|-alpha discrete -blur 0x1|-alpha associate -blur 0x1|-alpha deactivate -blur 0x1|-alpha discrete -unsharp 0x1|-alpha copy -morphology Dilate Disk:1|
-alpha discrete -morphology Dilate Disk:1|-alpha deactivate -morphology Edge Disk:1|-alpha discrete -morphology HMT Corners|-alpha deactivate -morphology Distance Chebyshev|
-alpha deactivate -morphology Voronoi Chebyshev|-alpha discrete -morphology Voronoi Chebyshev|-morphology Voronoi Chebyshev -blur 0x1`

// neighborLines returns the command lines for [neighbors]. The result has the samples of each image.
func neighborLines() [][]string {
	// These arguments contain a space.
	list := [][]string{{"-morphology", "Dilate 2", "Square"}, {"-morphology", "Dilate : 2", "Square"}, {"-morphology", " Dilate:2 ", " Disk:1 ; Plus"}}
	for text := range strings.SplitSeq(neighbors, "|") {
		list = append(list, strings.Fields(text))
	}
	var lines [][]string
	for _, args := range list {
		for _, input := range []string{"noise.ppm", "gray.pgm", "pair.pam"} {
			lines = append(lines, slices.Concat([]string{input}, args, []string{"-write", "out.pam", "-format", "%wx%h %x %[colorspace]|", "info:"}))
		}
	}
	return lines
}

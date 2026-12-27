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

package morphology

import (
	"regexp"
	"strings"
	"testing"

	"github.com/avsuite-go/picturemagic/internal/reftest"
)

// kernelTexts are kernels for the comparison with the C program. The character | is between two of them.
const kernelTexts = `Unity|Unity:3|Gaussian:0x2|Gaussian:3x1.5|Gaussian:0x20|DoG:0,1,2|DoG:0x2+0|DoG:0,0,3|LoG:0x1.3|LoG:2x0|Blur:0x3|Blur:0x3+90|
Blur:3x1>|Blur:0x100|Comet:0x4|Comet:5x2+90|Comet:5x2+180|Comet:0x2+270|Binomial|Binomial:10|Binomial:11|Laplacian:0|Laplacian:1|Laplacian:2|
Laplacian:3|Laplacian:4|Laplacian:5|Laplacian:7|Laplacian:15|Laplacian:19|Sobel|Sobel:45|Sobel:90|Sobel:135|Sobel:180|Sobel:225|Sobel:-90|Sobel:315|
Sobel>|Sobel:>|Sobel:@|Sobel:<|Roberts:@|Prewitt:45|Compass:90|Kirsch:@|FreiChen|FreiChen:1|FreiChen:2|FreiChen:10|FreiChen:12,90|FreiChen:45|
FreiChen:15|FreiChen:-1|Diamond|Diamond:3|Diamond:2,5|Square:1.5|Square:2x0.5|Rectangle:5x3|Rectangle:4x2+1+1|Rectangle|Rectangle:3x3-1+0|Octagon|
Octagon:3|Disk|Disk:2.5|Disk:-3|Disk:1,3|Plus|Cross:3|Ring|Ring:2,3.5|Ring:3.5,2,7|Peaks|Peaks:1.5,3|Edges|Corners|Diagonals|Diagonals:1|
Diagonals:2,90|LineEnds|LineEnds:1|LineEnds:2>|LineEnds:3|LineEnds:4,45|LineJunctions|LineJunctions:3|LineJunctions:4|LineJunctions:5|Ridges|Ridges:2|
ConvexHull|Skeleton|Skeleton:2|Skeleton:3|ThinSE:41|ThinSE:823|ThinSE:87x90|ThinSE:7|Chebyshev|Manhattan:2|Octagonal|Octagonal:3x10%|Euclidean:4x100|
Euclidean:2,20!|euclidean:2x5000|1,2,3,4,5,6,7,8,9|3x3:1,2,3 4,5,6 7,8,9|3x3+0+0:1,2,3 4,5,6 7,8,-@|3x3+0+0@:1,2,3 4,5,6 7,8,-|
3x2+2+1>:1,2,nan,4,5,6|3+0+1<:1,2,3 4,5,6 7,8,9|'1,2,3,4'|1,2,3|1,2,3,4,5|2:1,2,3|2:-,-,-,-|foo|1;2;Disk:1;|5x1>:1,2,3,4,5|1x5@:1,2,3,4,5|
Disk:1;;Square||Undefined|2:1,a,3,4|2: 1 2 3 4 5|2:5%,1e1,.5,-2;`

// noise matches the lines that the C program shows for a rotation that is not possible.
var noise = regexp.MustCompile("(?m)^Unable to rotate.*\n")

// TestKernels compares the values and the errors with the C program.
func TestKernels(t *testing.T) {
	reference := reftest.Find(t)
	for text := range strings.SplitSeq(kernelTexts, "|") {
		text = strings.TrimPrefix(text, "\n")
		for precision, digits := range map[int]string{6: "6", 17: "17"} {
			want, failure := reference.Messages("xc:", "-precision", digits, "-define", "morphology:showKernel=1", "-morphology", "Dilate", text, "null:")
			kernels, err := ParseKernels(text)
			if (err != nil) != (failure != nil) {
				t.Errorf("%q: the error is %v, but the C program gives %v", text, err, failure)
				continue
			}
			if err != nil {
				continue
			}
			got := strings.Split(Describe(kernels, precision), "\n")
			for i, line := range strings.Split(noise.ReplaceAllString(want, ""), "\n") {
				if i >= len(got) || got[i] != line {
					t.Errorf("%q: line %d is different, want %s", text, i, line)
					break
				}
			}
		}
	}
}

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
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/avsuite-go/picturemagic/internal/reftest"
)

// shapeLines are the command lines for the moments and the textures. Each line of the text is one command line.
const shapeLines = `
noise.ppm -moments -verbose info:
smooth.ppm -moments -verbose info:
palette.miff -moments -verbose info:
alpha.miff -moments -verbose info:
gray.pgm -precision 9 -moments -verbose info:
ink.miff -moments -verbose info:
smooth.ppm -channel RB -moments -verbose info:
alpha.miff -channel A -moments -verbose info:
smooth.ppm -virtual-pixel black -define phash:colorspaces=lab,rgb,zork,hsl -moments -verbose info:
smooth.ppm -moments +moments -verbose info:
noise.ppm -features 1 -verbose info:
palette.miff -features 1 -verbose info:
alpha.miff -features 2 -verbose info:
gray.pgm -features 3 -verbose info:
ink.miff -features 1 -verbose info:
smooth.ppm -features 0 -verbose info:
smooth.ppm -features 9 -verbose info:
smooth.ppm -features 10 -verbose info:
smooth.ppm -features -1 -verbose info:
smooth.ppm -features zz -verbose info:
smooth.ppm -features 1 +features -verbose info:
smooth.ppm -channel G -features 1 -verbose info:
smooth.ppm -colorspace lab -features 1 -verbose info:
smooth.ppm -virtual-pixel tile -features 1 -verbose info:
smooth.ppm -virtual-pixel black -precision 9 -features 1 -verbose info:
smooth.ppm -define identify:moments=1 -define identify:features=2 -verbose info:
smooth.ppm -posterize 3 -features 1 -verbose info:
-size 5x4 xc:red -features 1 -verbose info:
identify -verbose -define identify:features=1 smooth.ppm
`

// TestShapes compares the moments, the perceptual hashes and the textures in the information with the C program.
func TestShapes(t *testing.T) {
	program := reftest.Find(t)
	prepare := func() {
		for _, line := range []string{
			"-seed 3 -size 12x10 xc:gray +noise random -depth 8 noise.ppm",
			"noise.ppm -blur 0x2 -depth 8 smooth.ppm",
			"noise.ppm -colors 5 palette.miff",
			"noise.ppm -colorspace gray -depth 8 gray.pgm",
			"smooth.ppm -colorspace cmyk ink.miff",
			"smooth.ppm gray.pgm -alpha off -compose copyopacity -composite alpha.miff",
		} {
			program.Run(t, nil, strings.Fields(line)...)
		}
	}
	for line := range strings.Lines(strings.TrimSpace(shapeLines)) {
		args := strings.Fields(line)
		output := func(run func() string) []string {
			text := inDirectory(t, func() (string, int) {
				prepare()
				return run(), 0
			}).Output
			return strings.FieldsFunc(text, func(r rune) bool { return strings.ContainsRune(" ,()\n", r) })
		}
		want := output(func() string { text, _ := program.Try(nil, args...); return string(text) })
		got := output(func() string {
			var stdout, stderr strings.Builder
			run(args, strings.NewReader(""), &stdout, &stderr)
			return stdout.String()
		})
		if len(got) != len(want) || len(want) < 100 {
			t.Errorf("%q gives %d words, not %d", args, len(got), len(want))
			continue
		}
		for i := range want {
			if !sameNumber(got[i], want[i]) {
				t.Errorf("%q: the word %d after %q is %s, not %s", args, i, got[max(i-8, 0):i], got[i], want[i])
				break
			}
		}
	}
}

// sameNumber tells if two words are equal, or if they are almost the same number. The last digits are not the same for each processor.
func sameNumber(got, want string) bool {
	if got == strings.TrimPrefix(want, "-") {
		return got == want || got == "nan" // The C program can show a sign.
	}
	a, err := strconv.ParseFloat(got, 64)
	b, wrong := strconv.ParseFloat(want, 64)
	return got == want || err == nil && wrong == nil && math.Abs(a-b) <= 2e-5*math.Abs(b)
}

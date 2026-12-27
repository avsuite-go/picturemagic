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

package gradient

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/gradient"
	"github.com/avsuite-go/picturemagic/internal/reftest"
)

// cases has the names of images and the settings for them. A setting without the character ":" is an option.
var cases = []string{
	"gradient: size=1x1", "gradient: size=7x10", "gradient: size=9x1", "gradient:red-blue size=5x8", "gradient:-red size=5x8",
	"gradient:gray(50%)-red size=5x8", "gradient:red-gray(50%) size=5x8", "gradient:gray(20%)-gray(90%) size=4x9",
	"gradient:rgba(255,0,0,0.5)-blue size=5x8", "gradient:red-none size=5x8", "gradient:none-red size=5x8",
	"gradient:cmyk(10%,20%,30%,40%)-cmyk(90%,20%,0%,10%) size=5x8", "gradient:cmyk(10%,20%,30%,40%)-red size=5x8",
	"gradient:red-cmyk(10%,20%,30%,40%) size=5x8", "gradient:hsl(10,50%,50%)-hsl(200,50%,50%) size=5x8",
	"gradient:red-blue size=9x8 gradient:direction=northwest", "gradient:red-blue size=9x8 gradient:direction=north",
	"gradient:red-blue size=9x8 gradient:direction=northeast", "gradient:red-blue size=9x8 gradient:direction=west",
	"gradient:red-blue size=9x8 gradient:direction=east", "gradient:red-blue size=9x8 gradient:direction=southwest",
	"gradient:red-blue size=9x8 gradient:direction=south", "gradient:red-blue size=9x8 gradient:direction=southeast",
	"gradient:red-blue size=9x8 gradient:direction=center", "gradient:red-blue size=9x8 gradient:angle=30",
	"gradient:red-blue size=9x8 gradient:angle=-145.5", "gradient:red-blue size=9x8 gradient:vector=2,1,6,5",
	"gradient:red-blue size=9x8 gradient:vector=6.5,5,2.25", "gradient:red-blue size=9x8 gradient:vector=3,3,3,3",
	"gradient:red-blue size=9x8 gradient:bounding-box=4x5+2+1", "gradient:red-blue size=9x8 gradient:extent=circle",
	"radial-gradient: size=1x1", "radial-gradient: size=9x7", "radial-gradient:red-blue size=12x7", "radial-gradient:none-blue size=12x7",
	"radial-gradient:red-blue size=12x7 gradient:extent=diagonal", "radial-gradient:red-blue size=12x7 gradient:extent=ellipse",
	"radial-gradient:red-blue size=12x7 gradient:extent=minimum", "radial-gradient:red-blue size=12x7 gradient:extent=maximum",
	"radial-gradient:red-blue size=12x7 gradient:center=2,3 gradient:radii=5,3 gradient:angle=30",
	"radial-gradient:red-blue size=12x7 gradient:radii=4 gradient:angle=77",
	"plasma: size=1x1 seed=1", "plasma: size=2x1 seed=1", "plasma: size=1x5 seed=1", "plasma: size=16x16 seed=42", "plasma: size=33x7 seed=5",
	"plasma:fractal size=21x30 seed=7", "fractal: size=9x9 seed=7", "plasma:red-blue size=30x21 seed=9", "plasma:none-blue size=14x9 seed=9",
	"plasma:gray(20%)-gray(60%) size=14x9 seed=9", "plasma:cmyk(10%,20%,30%,40%)-red size=5x8 seed=3",
}

// TestReference compares the images with those of the C program.
func TestReference(t *testing.T) {
	program := reftest.Find(t)
	for _, test := range cases {
		t.Run(test, func(t *testing.T) {
			settings := strings.Fields(test)
			o := &format.DecodeOptions{}
			var args []string
			for _, setting := range settings[1:] {
				name, value, _ := strings.Cut(setting, "=")
				o.Defines.Set(name, value)
				if strings.Contains(name, ":") {
					args = append(args, "-define", setting)
				} else {
					args = append(args, "-"+name, value)
				}
			}
			name, text, _ := strings.Cut(settings[0], ":")
			images, err := format.Find(name).Make(text, o)
			if err != nil {
				t.Fatal(err)
			}
			images[0].Depth = 32 // The C program gives this depth for the file with 64 bits.
			file := program.Run(t, nil, slices.Concat(args, []string{settings[0], "-depth", "64", "-define", "quantum:format=floating-point", "miff:-"})...)
			reftest.Same(t, images, program.Read(t, file, "miff"), 0)
		})
	}
}

// TestErrors examines colors, areas and sizes that are not permitted.
func TestErrors(t *testing.T) {
	for _, test := range []struct {
		text, setting, value string
		want                 error
	}{
		{"nothing", "", "", colors.ErrUnknown},
		{"red-nothing", "", "", colors.ErrUnknown},
		{"", "size", "11x1", format.ErrLimit},
		{"", "gradient:bounding-box", "2x2+0+0", gradient.ErrBounds},
	} {
		o := &format.DecodeOptions{Limits: &format.Limits{Width: 10}}
		if test.setting != "" {
			o.Defines.Set(test.setting, test.value)
		}
		for _, name := range []string{"GRADIENT", "RADIAL-GRADIENT", "PLASMA"} {
			if _, err := format.Find(name).Make(test.text, o); !errors.Is(err, test.want) {
				t.Errorf("%s:%s: the error is %v", name, test.text, err)
			}
		}
	}
}

// Benchmark measures images with one million pixels.
func Benchmark(b *testing.B) {
	o := &format.DecodeOptions{}
	o.Defines.Set("size", "1000x1000")
	for _, name := range []string{"GRADIENT", "RADIAL-GRADIENT", "PLASMA"} {
		b.Run(name, func(b *testing.B) {
			for b.Loop() {
				if _, err := format.Find(name).Make("red-blue", o); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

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

package composite

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"testing"

	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// picture makes a test image. Some of its samples are 0, half or full intensity, because many methods have a special rule for them.
//
// Parameters:
//   - width, height: the size.
//   - seed: selects the samples.
//   - space: the color space.
//   - alpha: the image has an alpha channel.
func picture(t testing.TB, width, height, seed int, space raster.Colorspace, alpha bool) *raster.Image {
	t.Helper()
	var more []raster.Channel
	if alpha {
		more = []raster.Channel{raster.Alpha}
	}
	m := reftest.Noise(t, width, height+seed, space, more...)
	result := reftest.Noise(t, width, height, space, more...)
	copy(result.Pix, m.Pix[len(m.Pix)-len(result.Pix):]) // Other rows of the same noise.
	for i, v := range result.Pix {
		switch (i*7 + seed) % 23 {
		case 3, 11:
			result.Pix[i] = 0
		case 5, 13:
			result.Pix[i] = raster.Max
		case 7:
			result.Pix[i] = raster.Max / 2.0
		default:
			result.Pix[i] = v
		}
	}
	return result
}

// arguments returns the arguments of the C program for a comparison.
//
// Parameters:
//   - method, o: the parameters of [Apply].
func arguments(method Method, o Options) []string {
	args := []string{"-compose", method.String(), "-geometry", fmt.Sprintf("%+d%+d", o.X, o.Y)}
	define := func(name, value string) { args = append(args, "-define", name+"="+value) }
	if o.Area != UsualArea {
		define("compose:clip-to-self", strconv.FormatBool(o.Area == SourceArea))
	}
	if o.Args != "" {
		define("compose:args", o.Args)
	}
	if o.NoClamp {
		define("compose:clamp", "off")
	}
	if o.Separate {
		define("compose:sync", "off")
	}
	if o.Space != raster.SRGB {
		define("compose:colorspace", o.Space.String())
	}
	if o.Virtual != transform.VirtualUnknown {
		args = append(args, "-virtual-pixel", o.Virtual.String())
	}
	if o.Interpolation != transform.InterpolateUnknown {
		args = append(args, "-interpolate", o.Interpolation.String())
	}
	if o.Fuzz != 0 {
		args = append(args, "-fuzz", fmt.Sprint(o.Fuzz))
	}
	if o.Channels != 0 {
		var letters string
		for i, letter := range "RGBKA" {
			if o.Channels.Has(raster.Channel(i)) {
				letters += string(letter)
			}
		}
		args = append(args, "-channel", letters)
	}
	return append(args, "-composite")
}

// compare examines the result of one method.
//
// Parameters:
//   - program: the C program.
//   - canvas, source, method, o: the parameters of [Apply].
//   - settings: more arguments for the C program.
func compare(t *testing.T, program reftest.Program, canvas, source *raster.Image, method Method, o Options, settings ...string) {
	t.Helper()
	before := [][]float32{slices.Clone(canvas.Pix), slices.Clone(source.Pix)}
	got, err := Apply(canvas, source, method, o)
	if err != nil {
		t.Fatal(err)
	}
	args := append(settings, arguments(method, o)...)
	want := program.ApplyList(t, []*raster.Image{canvas, source}, args...)
	if len(want) != 1 {
		t.Fatalf("the C program has %d images", len(want))
	}
	if g, w := got.Space.String(), want[0].Space; g != w || got.Has(raster.Alpha) != want[0].Alpha {
		t.Errorf("%s with alpha %v, the C program has %s with alpha %v", g, got.Has(raster.Alpha), w, want[0].Alpha)
	}
	reftest.SamePixels(t, got, want[0], 0)
	if !slices.Equal(before[0], canvas.Pix) || !slices.Equal(before[1], source.Pix) {
		t.Error("the function changed an image")
	}
	if t.Failed() {
		t.Logf("arguments: %q", args)
	}
}

// special returns true for the methods that calculate a new source image. They have separate tests.
func special(m Method) bool {
	switch m {
	case Blur, Displace, Distort, SaliencyBlend, SeamlessBlend:
		return true
	}
	return false
}

// all returns the methods that have no separate test.
func all() []Method {
	var list []Method
	for m := range methodCount {
		if m != Undefined && !special(m) {
			list = append(list, m)
		}
	}
	return list
}

// TestMethods compares all methods for images with and without alpha.
func TestMethods(t *testing.T) {
	program := reftest.Find(t)
	for _, method := range all() {
		t.Run(method.String(), func(t *testing.T) {
			t.Parallel()
			for _, o := range []Options{{X: 3, Y: 2}, {X: -4, Y: 11}, {Area: SourceArea, X: 9, Y: -3}, {Area: CanvasArea, X: 2, Y: 3}, {Separate: true, X: 2}, {NoClamp: true, Y: 1}} {
				for alphas := range 4 {
					canvas := picture(t, 23, 19, 1, raster.SRGB, alphas&1 != 0)
					source := picture(t, 17, 13, 2, raster.SRGB, alphas&2 != 0)
					t.Run(fmt.Sprintf("%+v %d", o, alphas), func(t *testing.T) { compare(t, program, canvas, source, method, o) })
				}
			}
		})
	}
}

// TestSpaces compares all methods for gray images, for images with inks, and for images with different color spaces.
func TestSpaces(t *testing.T) {
	program := reftest.Find(t)
	for _, method := range all() {
		t.Run(method.String(), func(t *testing.T) {
			t.Parallel()
			for _, spaces := range [][2]raster.Colorspace{{raster.GRAY, raster.GRAY}, {raster.CMYK, raster.CMYK}, {raster.SRGB, raster.GRAY},
				{raster.GRAY, raster.SRGB}, {raster.CMYK, raster.SRGB}, {raster.SRGB, raster.CMYK}, {raster.RGB, raster.Lab}} {
				for alphas := range 4 {
					canvas := picture(t, 9, 14, 1, spaces[0], alphas&1 != 0)
					source := picture(t, 8, 9, 2, spaces[1], alphas&2 != 0)
					t.Run(fmt.Sprint(spaces, alphas), func(t *testing.T) { compare(t, program, canvas, source, method, Options{X: 2, Y: 1}) })
				}
			}
		})
	}
}

// TestOptions compares the settings that only some methods use, and the selection of channels.
func TestOptions(t *testing.T) {
	program := reftest.Find(t)
	some := raster.Select(raster.Red, raster.Blue)
	tests := map[Method][]Options{
		Blend:       {{Args: "30"}, {Args: "30x50"}, {Args: "120x-20"}, {Args: "40x80", Area: CanvasArea}, {Args: "x50"}},
		Dissolve:    {{Args: "30"}, {Args: "30x50"}, {Args: "130"}, {Args: "40x80", Area: CanvasArea}},
		Mathematics: {{Args: "1,0,0,0"}, {Args: "0.5,-0.3,0.7,0.1"}, {Args: "0,1,-1,0.5", Separate: true}, {Args: "-1,2,1,-0.5", NoClamp: true}},
		Modulate:    {{Args: "50"}, {Args: "150x40"}, {Args: "80x120", Space: raster.HSL}},
		Threshold:   {{Args: "0.3"}, {Args: "1.5x0.4"}, {Args: "2x0"}},
		ChangeMask:  {{Fuzz: 9000}, {Fuzz: 30000}, {Fuzz: 9000, Channels: some}},
		Colorize:    {{Space: raster.HSL}, {Space: raster.LCHab}},
		Hue:         {{Space: raster.HSB}, {Space: raster.HCLp}, {Space: raster.HWB}},
		Luminize:    {{Space: raster.LCHuv}, {Space: raster.HSI}},
		Saturate:    {{Space: raster.HSV}, {Space: raster.YCbCr}},

		Copy:      {{X: 8, Y: -4}, {X: 100}, {Channels: some}, {Channels: some, Area: CanvasArea}, {NoClamp: true, X: -2}},
		Intensity: {{X: 8, Y: -4}, {Channels: some}},
		Over:      {{X: 8, Y: -4}, {X: -1000, Y: 5}, {Channels: some}, {Channels: raster.Select(raster.Alpha)}},
		Src:       {{X: 100}, {Y: -50}, {Channels: some}, {Virtual: transform.VirtualTile}, {Virtual: transform.VirtualMirror}, {Virtual: transform.VirtualBackground}},
		Screen:    {{Channels: some}, {Channels: some, Separate: true}},
		In:        {{X: 100, Y: 100}, {Channels: some}},
	}
	for method, list := range tests {
		t.Run(method.String(), func(t *testing.T) {
			t.Parallel()
			for _, o := range list {
				for alphas := range 4 {
					canvas := picture(t, 21, 17, 1, raster.SRGB, alphas&1 != 0)
					source := picture(t, 15, 11, 2, raster.SRGB, alphas&2 != 0)
					t.Run(fmt.Sprintf("%+v %d", o, alphas), func(t *testing.T) { compare(t, program, canvas, source, method, o) })
				}
			}
		})
	}
}

// TestIntensity compares the methods that use the brightness of the pixels.
func TestIntensity(t *testing.T) {
	program := reftest.Find(t)
	for _, method := range []Method{Bumpmap, CopyAlpha, Intensity, LightenIntensity, Modulate} {
		for _, intensity := range []raster.Intensity{raster.Rec709Luma, raster.Average, raster.MeanSquare, raster.Rec601Luminance, raster.RootMeanSquare} {
			for alphas := range 4 {
				for _, space := range []raster.Colorspace{raster.SRGB, raster.RGB, raster.GRAY, raster.LinearGRAY} {
					canvas := picture(t, 21, 17, 1, space, alphas&1 != 0)
					source := picture(t, 15, 11, 2, space, alphas&2 != 0)
					canvas.Intensity, source.Intensity = intensity, intensity
					t.Run(fmt.Sprint(method, intensity, space, alphas), func(t *testing.T) {
						compare(t, program, canvas, source, method, Options{}, "-intensity", intensity.String())
					})
				}
			}
		}
	}
}

// TestSpecial compares the methods that calculate a new source image.
func TestSpecial(t *testing.T) {
	program := reftest.Find(t)
	some, tile := raster.Select(raster.Red, raster.Blue), transform.VirtualTile
	moves := []Options{{}, {Args: "7"}, {Args: "7x-3"}, {Args: "30%x40%"}, {Args: "5x5+3+2"}, {Args: "5x5+3+2!"}, {Args: "50x20%!"}, {Args: "4", Virtual: tile},
		{Args: "4", Interpolation: transform.InterpolateCatrom}, {Args: "9", X: -5, Y: 9}, {Args: "9", Channels: some}, {Args: "9", Area: CanvasArea}}
	relaxed := []Options{{}, {Args: "2", Channels: raster.Select(raster.Black)}, {Args: "1"}, {Args: "3"}, {Args: "9x0.01", X: 4, Y: 2}, {Args: "3", X: -5, Y: 9}, {Args: "3", X: 12, Y: 9, Virtual: tile}, {Args: "3", Channels: some}, {Args: "3", Virtual: tile}, {Args: "2", X: 100}}
	tests := map[Method][]Options{
		Blur: {{Args: "2"}, {Args: "3x1"}, {Args: "3x1+30"}, {Args: "3x1+0+90"}, {Args: "0.5"}, {Args: "2", X: 5, Y: -3}, {Args: "2", Virtual: tile},
			{Args: "2", Channels: some}},
		Displace: moves, Distort: moves, SaliencyBlend: relaxed, SeamlessBlend: relaxed,
	}
	for method, list := range tests {
		t.Run(method.String(), func(t *testing.T) {
			t.Parallel()
			for _, spaces := range [][2]raster.Colorspace{{raster.SRGB, raster.SRGB}, {raster.GRAY, raster.GRAY}, {raster.SRGB, raster.GRAY},
				{raster.GRAY, raster.SRGB}, {raster.CMYK, raster.CMYK}, {raster.CMYK, raster.SRGB}} {
				for _, o := range list {
					for alphas := range 4 {
						canvas := picture(t, 21, 17, 1, spaces[0], alphas&1 != 0)
						source := picture(t, 15, 11, 2, spaces[1], alphas&2 != 0)
						t.Run(fmt.Sprintf("%v %+v %d", spaces, o, alphas), func(t *testing.T) { compare(t, program, canvas, source, method, o) })
					}
				}
			}
		})
	}
}

// TestParseMethod examines the names, and the methods that are not available.
func TestParseMethod(t *testing.T) {
	for m := range methodCount {
		if got, found := ParseMethod(m.String()); !found || got != m {
			t.Errorf("%v: got %v, %v", m, got, found)
		}
	}
	for text, want := range map[string]Method{"copy-opacity": CopyAlpha, "Src_Over": SrcOver, "minus": MinusDst} {
		if got, found := ParseMethod(text); !found || got != want {
			t.Errorf("%s: got %v, %v", text, got, found)
		}
	}
	if _, found := ParseMethod("other"); found {
		t.Error("found a method with the name other")
	}
	m := picture(t, 3, 3, 1, raster.SRGB, true)
	if _, err := Apply(m, m, methodCount, Options{}); !errors.Is(err, ErrMethod) {
		t.Errorf("got the error %v", err)
	}
}

// BenchmarkApply measures one method of each group with two color images of 1920×1080 pixels.
func BenchmarkApply(b *testing.B) {
	for _, alpha := range []bool{false, true} {
		canvas, source := picture(b, 1920, 1080, 1, raster.SRGB, alpha), picture(b, 1920, 1080, 2, raster.SRGB, alpha)
		for _, method := range []Method{Over, Copy, Multiply, SoftLight, DstIn, Dissolve, Difference, Luminize} {
			b.Run(fmt.Sprintf("%v/alpha=%v", method, alpha), func(b *testing.B) {
				for b.Loop() {
					if _, err := Apply(canvas, source, method, Options{}); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
	for method, args := range map[Method]string{Blur: "5", Displace: "30", SeamlessBlend: "20x0", SaliencyBlend: "20x0"} {
		canvas, source := picture(b, 1920, 1080, 1, raster.SRGB, true), picture(b, 1920, 1080, 2, raster.SRGB, true)
		b.Run(method.String(), func(b *testing.B) {
			for b.Loop() {
				if _, err := Apply(canvas, source, method, Options{Args: args}); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

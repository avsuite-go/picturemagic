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

package statistics

import (
	"fmt"
	"testing"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// TestCombine compares all operators with the C program, for lists of images with different sizes and channels.
func TestCombine(t *testing.T) {
	program := reftest.Find(t)
	kinds := reftest.Kinds(t, 9, 7)
	color, gray, alpha := kinds["color"], kinds["gray"], kinds["color alpha"]
	color.Page = raster.Page{Width: 20, Height: 30, X: 4, Y: -3}
	few := reftest.Noise(t, 30, 7, raster.SRGB)
	few.Map(0, func(v float32) float32 { return raster.FromRange(raster.ToRange(v, 3), 3) }) // The sums of the channels are often equal.
	turned, err := transform.Flop(few)
	if err != nil {
		t.Fatal(err)
	}
	flipped, err := transform.Flip(few)
	if err != nil {
		t.Fatal(err)
	}
	lists := map[string][]*raster.Image{
		"one": {color}, "two": {color, reftest.Noise(t, 12, 5, raster.SRGB)}, "gray first": {gray, color}, "gray last": {color, gray},
		"alpha": {color, alpha, gray, kinds["gray alpha"]}, "equal": {few, turned, flipped, few, turned},
		"ink": {alpha, reftest.Noise(t, 9, 7, raster.CMYK), reftest.Noise(t, 4, 4, raster.CMYK, raster.Alpha)},
	}
	seed := uint64(42)
	for name, list := range lists {
		for operator := colors.OperatorUnknown; operator <= colors.OpUniformNoise; operator++ {
			if len(list) > 2 && (operator == colors.OpCosine || operator == colors.OpSine) {
				continue // Each step makes the difference between the functions of C and Go more than 100,000 times larger.
			}
			for _, channels := range []string{"default", "GA"} {
				t.Run(fmt.Sprintf("%s/%v/%s", name, operator, channels), func(t *testing.T) {
					t.Parallel()
					var layers []Layer
					selection, _ := raster.ParseSelection(channels)
					for _, m := range list {
						layers = append(layers, Layer{m, FilterOptions{Channels: selection, Virtual: transform.VirtualTile}})
					}
					got, _, err := Combine(layers, operator, &seed)
					if err != nil {
						t.Fatal(err)
					}
					want := program.ApplyList(t, list, "-limit", "thread", "1", "-seed", "42", "-virtual-pixel", "tile", "-channel", channels,
						"-evaluate-sequence", operator.String(), "+channel")
					// The C program does not write the channels that are not in the selection. They contain old memory.
					n := len(got.Channels())
					for i := range want[0].Pix {
						c := raster.Channel(i % 5)
						if !selection.Has(c) {
							want[0].Pix[i] = 0
							if at := got.Offset(c); at >= 0 {
								if v := got.Pix[i/5*n+at]; v != 0 {
									t.Fatalf("a channel that is not in the selection has the sample %v", v)
								}
							} else if c == raster.Alpha {
								want[0].Pix[i] = raster.Max
							}
						}
					}
					reftest.Same(t, []*raster.Image{got}, want, 1e-7)
				})
			}
		}
	}
}

// TestPolynomial compares the sums of images with the C program.
func TestPolynomial(t *testing.T) {
	program := reftest.Find(t)
	kinds := reftest.Kinds(t, 9, 7)
	small, ink := reftest.Noise(t, 5, 12, raster.SRGB), reftest.Noise(t, 9, 7, raster.CMYK, raster.Alpha)
	for name, list := range map[string][]*raster.Image{
		"one": {kinds["color"]}, "two": {kinds["color"], small}, "alpha": {kinds["color alpha"], kinds["color"], kinds["gray alpha"]},
		"gray": {kinds["gray"], kinds["gray alpha"], kinds["gray"]}, "mixed": {kinds["gray alpha"], kinds["color"]}, "ink": {small, ink},
	} {
		for text, terms := range map[string][]Term{
			"0.5,1,0.25,2,0.1,0.5": {{0.5, 1}, {0.25, 2}, {0.1, 0.5}}, "1.5,3": {{1.5, 3}}, "0.2,0,-0.3,1": {{0.2, 0}, {-0.3, 1}},
		} {
			t.Run(name+"/"+text, func(t *testing.T) {
				t.Parallel()
				var layers []Layer
				for _, m := range list {
					layers = append(layers, Layer{Image: m})
				}
				got, _, err := Polynomial(layers, terms)
				if err != nil {
					t.Fatal(err)
				}
				reftest.Same(t, []*raster.Image{got}, program.ApplyList(t, list, "-poly", text), 1e-6)
			})
		}
	}
}

// BenchmarkCombine measures some operators with five color images.
func BenchmarkCombine(b *testing.B) {
	m := reftest.Noise(b, 1920, 1080, raster.SRGB)
	flipped, err := transform.Flip(m)
	if err != nil {
		b.Fatal(err)
	}
	var layers []Layer
	for _, l := range []*raster.Image{m, flipped, m, flipped, m} {
		layers = append(layers, Layer{Image: l})
	}
	for _, operator := range []colors.Operator{colors.OpMean, colors.OpMax, colors.OpMedian} {
		b.Run(operator.String(), func(b *testing.B) {
			for b.Loop() {
				if _, _, err := Combine(layers, operator, nil); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

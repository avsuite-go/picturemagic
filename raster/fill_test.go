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

package raster

import (
	"errors"
	"math"
	"slices"
	"testing"
)

// image makes an image with one row, or stops the test.
//
// Parameters:
//   - space: the color space.
//   - more: the channels after the color channels.
//   - pix: the samples.
func image(t testing.TB, space Colorspace, more []Channel, pix ...float32) *Image {
	t.Helper()
	m, err := New(len(pix)/(len(space.Channels())+len(more)), 1, space, more...)
	if err != nil {
		t.Fatal(err)
	}
	copy(m.Pix, pix)
	return m
}

// TestMatch examines colors at the limit, transparent colors and samples that are not numbers.
func TestMatch(t *testing.T) {
	nan := float32(math.NaN())
	alpha := []Channel{Alpha}
	for i, c := range []struct {
		space Colorspace
		more  []Channel
		a, b  []float32
		fuzz  float64
		want  bool
	}{
		{SRGB, nil, []float32{1, 2, 3}, []float32{1, 2, 3}, 0, true},
		{SRGB, nil, []float32{1, 2, 3}, []float32{1, 2, 3.001}, 0, false},
		{SRGB, nil, []float32{0, 0, 0}, []float32{100, 100, 100}, 71, true}, // The limit is 2·3·fuzz².
		{SRGB, nil, []float32{0, 0, 0}, []float32{100, 100, 100}, 70, false},
		{SRGB, nil, []float32{0, 0, 0}, []float32{0, nan, 0}, Max, false},
		{SRGB, alpha, []float32{Max, 0, 0, 0}, []float32{0, Max, 0, 0}, 0, true}, // The two colors are not visible.
		{SRGB, alpha, []float32{5, 5, 5, Max}, []float32{5, 5, 5, 0}, 0, false},
		{GRAY, nil, []float32{7}, []float32{7}, 0, true},
		{GRAY, alpha, []float32{7, Max}, []float32{8, Max}, 0, false},
		{CMYK, nil, []float32{1, 2, 3, Max}, []float32{9, 9, 9, Max}, 0, true}, // Full black hides the other components.
		{CMYK, nil, []float32{1, 2, 3, 4}, []float32{1, 2, 3, 5}, 0, false},
	} {
		m := image(t, c.space, c.more, slices.Concat(c.a, c.b)...)
		k := NewMatcher(m, m.ColorAt(0, 0), c.fuzz, c.fuzz)
		if got := k.Match(m.Pix[len(c.a):]); got != c.want {
			t.Errorf("case %d: %v and %v give %v", i, c.a, c.b, got)
		}
	}
}

// TestDirect adds channels and removes a palette.
func TestDirect(t *testing.T) {
	gray := image(t, GRAY, []Channel{Index}, 10, 1, 20, 2)
	gray.Palette = []Color{{}, {}, {}}
	for _, c := range []struct {
		alpha, color bool
		want         []float32
	}{
		{false, false, []float32{10, 20}},
		{true, false, []float32{10, Max, 20, Max}},
		{false, true, []float32{10, 10, 10, 20, 20, 20}},
		{true, true, []float32{10, 10, 10, Max, 20, 20, 20, Max}},
	} {
		got, err := gray.Direct(c.alpha, c.color)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got.Pix, c.want) || got.Palette != nil || got.Has(Index) || got.Has(Alpha) != c.alpha {
			t.Errorf("%v, %v: %v", c.alpha, c.color, got.Pix)
		}
	}
	color := image(t, SRGB, nil, 1, 2, 3)
	if got, _ := color.Direct(false, true); got != color {
		t.Error("the function made a copy without a reason")
	}
	if _, err := image(t, LinearGRAY, nil, 1).Direct(false, true); !errors.Is(err, ErrConversion) {
		t.Errorf("the error is %v", err)
	}
}

// TestNewFilled makes sure that the color selects the channels.
func TestNewFilled(t *testing.T) {
	gray := image(t, GRAY, nil, 1)
	for _, c := range []struct {
		color Color
		want  []float32
	}{
		{White, []float32{Max, Max, Max}},
		{Color{}, []float32{0, 0, 0, 0, 0, 0}},
		{Color{Red: 1, Alpha: Max}, []float32{1, 0, 0, 1, 0, 0, 1, 0, 0}},
	} {
		got, err := gray.NewFilled(3, 1, c.color)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got.Pix, c.want) {
			t.Errorf("%v gives %v", c.color, got.Pix)
		}
	}
	if got, err := image(t, CMYK, nil, 0, 0, 0, 0).NewFilled(1, 1, Color{1, 2, 3, 4, Max}); err != nil || !slices.Equal(got.Pix, []float32{1, 2, 3, 4}) {
		t.Errorf("CMYK gives %v and %v", got, err)
	}
	if _, err := image(t, LinearGRAY, nil, 0).NewFilled(1, 1, Color{Red: 1, Alpha: Max}); !errors.Is(err, ErrConversion) {
		t.Errorf("the error is %v", err)
	}
}

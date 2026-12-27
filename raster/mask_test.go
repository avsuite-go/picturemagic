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
	"slices"
	"testing"
)

// invert is a simple operation for the tests.
func invert(m *Image) (*Image, error) {
	result := m.Clone()
	result.Map(0, func(v float32) float32 { return Max - v })
	return result, nil
}

// TestProtect examines a pixel for each type of mask value, with and without alpha.
func TestProtect(t *testing.T) {
	const half = Max / 2.0
	for i, c := range []struct {
		more     []Channel
		mask     []float32
		pix      []float32
		want     []float32
		selected Selection
	}{
		{nil, []float32{0, Max, half}, []float32{0, 0, 0}, []float32{Max, 0, half}, 0},
		{nil, []float32{0, Max, half}, []float32{0, 0, 0}, []float32{Max, Max, Max}, Select(Alpha)},
		{[]Channel{Alpha}, []float32{0, Max}, []float32{0, Max, 0, Max}, []float32{Max, 0, 0, Max}, 0},
	} {
		before := image(t, GRAY, c.more, c.pix...).SetMasks(nil, c.mask)
		after, err := before.Steps(c.selected, invert)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(after.Pix, c.want) || after.WriteMask == nil {
			t.Errorf("%d: the samples are %v, not %v", i, after.Pix, c.want)
		}
	}
}

// TestTogether examines that the masks move with the pixels.
func TestTogether(t *testing.T) {
	m := image(t, SRGB, []Channel{Alpha}, 1, 2, 3, 4, 5, 6, 7, 8).SetMasks([]float32{10, 20}, []float32{30, 40})
	swapped, err := m.Together(func(m *Image) (*Image, error) {
		result, n := m.Clone(), len(m.Channels())
		copy(result.Pix, m.Pix[n:])
		copy(result.Pix[n:], m.Pix[:n])
		return result, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(swapped.Pix, []float32{5, 6, 7, 8, 1, 2, 3, 4}) || !slices.Equal(swapped.ReadMask, []float32{20, 10}) ||
		!slices.Equal(swapped.WriteMask, []float32{40, 30}) {
		t.Errorf("the result is %v, %v, %v", swapped.Pix, swapped.ReadMask, swapped.WriteMask)
	}
}

// TestVisible examines the pixels that a read mask accepts.
func TestVisible(t *testing.T) {
	m := image(t, GRAY, nil, 1, 2, 3)
	if m.Visible() != m {
		t.Error("an image without a mask does not stay the same")
	}
	if got := m.SetMasks([]float32{Max, Max / 2, Max}, nil).Visible(); !slices.Equal(got.Pix, []float32{1, 3}) || got.Width() != 2 {
		t.Errorf("the samples are %v", got.Pix)
	}
	if got := m.SetMasks(make([]float32, 3), nil).Visible(); got.Width() != 0 {
		t.Errorf("the width is %d", got.Width())
	}
}

// BenchmarkProtect measures the work after an operation on an image with 1920×1080 pixels.
func BenchmarkProtect(b *testing.B) {
	before, err := New(1920, 1080, SRGB)
	if err != nil {
		b.Fatal(err)
	}
	after := before.Clone()
	for name, mask := range map[string][]float32{"without": nil, "white": slices.Repeat([]float32{Max}, 1920*1080)} {
		b.Run(name, func(b *testing.B) {
			from := before.SetMasks(nil, mask)
			for b.Loop() {
				if _, err := after.Protect(from, 0); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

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
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
)

// TestSetAlpha compares the changes of the alpha channel with those of the C program.
func TestSetAlpha(t *testing.T) {
	program := reftest.Find(t)
	backgrounds := map[string]raster.Color{
		"#ffffff":   raster.White,
		"#ff8000":   {Red: raster.Max, Green: 0x8080, Alpha: raster.Max},
		"#20408060": {Red: 0x2020, Green: 0x4040, Blue: 0x8080, Alpha: 0x6060},
	}
	for _, space := range []raster.Colorspace{raster.SRGB, raster.GRAY, raster.LinearGRAY, raster.CMYK, raster.RGB} {
		for _, alpha := range []bool{false, true} {
			for change := AlphaActivate; change <= AlphaTransparent; change++ {
				for name, color := range backgrounds {
					for _, letters := range []string{"", "R", "RGB", "GA"} {
						if letters != "" && name != "#ffffff" {
							continue // The selection and the background have no effect on each other.
						}
						t.Run(fmt.Sprint(space, alpha, change, name, letters), func(t *testing.T) {
							m := picture(t, 13, 9, 1, space, alpha)
							m.Background = color
							args := []string{"-background", name}
							var channels raster.Selection
							if letters != "" {
								args = append(args, "-channel", letters)
								channels, _ = raster.ParseSelection(letters)
							}
							compareAlpha(t, program, m, channels, args, change)
						})
					}
				}
			}
		}
	}
}

// TestAlphaMode compares pairs of changes. The first change can set the mode, which has an effect on the second.
func TestAlphaMode(t *testing.T) {
	program := reftest.Find(t)
	for _, first := range []AlphaChange{AlphaAssociate, AlphaCopy, AlphaDeactivate, AlphaDiscrete, AlphaOff} {
		for second := AlphaActivate; second <= AlphaTransparent; second++ {
			t.Run(first.String()+second.String(), func(t *testing.T) {
				compareAlpha(t, program, picture(t, 13, 9, 1, raster.SRGB, true), 0, nil, first, second)
			})
		}
	}
}

// compareAlpha examines the result of some changes.
//
// Parameters:
//   - program: the C program.
//   - m: the image.
//   - channels: the channels that change.
//   - args: the settings for the C program.
//   - changes: the changes.
func compareAlpha(t *testing.T, program reftest.Program, m *raster.Image, channels raster.Selection, args []string, changes ...AlphaChange) {
	t.Helper()
	got, before := m, slices.Clone(m.Pix)
	for _, change := range changes {
		var err error
		if got, err = SetAlpha(got, change, channels); err != nil {
			t.Fatal(err)
		}
		args = append(args, "-alpha", change.String())
	}
	want := program.Apply(t, m, args...)[0]
	if g, w := got.Space.String(), want.Space; g != w || got.Has(raster.Alpha) != want.Alpha {
		t.Fatalf("%s with alpha %v, the C program has %s with alpha %v", g, got.Has(raster.Alpha), w, want.Alpha)
	}
	tolerance := 0.0
	if m.Space == raster.CMYK && changes[0] == AlphaRemove {
		tolerance = 0.01 // The background in inks has 32 bits here, and 64 bits in the C program.
	}
	reftest.SamePixels(t, got, want, tolerance)
	if !slices.Equal(before, m.Pix) {
		t.Error("the function changed the image")
	}
}

// TestParseAlphaChange examines the names.
func TestParseAlphaChange(t *testing.T) {
	for change := AlphaUndefined; change <= AlphaTransparent; change++ {
		if got, known := ParseAlphaChange(strings.ToLower(change.String())); got != change || !known {
			t.Errorf("%v: %v, %v", change, got, known)
		}
	}
	if got, known := ParseAlphaChange("reset"); got != AlphaReset || !known {
		t.Errorf("reset: %v, %v", got, known)
	}
	if _, known := ParseAlphaChange("zork"); known {
		t.Error("the name zork is known")
	}
}

// BenchmarkSetAlpha measures the changes that have different loops.
func BenchmarkSetAlpha(b *testing.B) {
	m := picture(b, 1920, 1080, 1, raster.SRGB, true)
	for _, change := range []AlphaChange{AlphaOff, AlphaOpaque, AlphaCopy, AlphaExtract, AlphaAssociate, AlphaDisassociate, AlphaBackground, AlphaRemove, AlphaShape} {
		b.Run(change.String(), func(b *testing.B) {
			for b.Loop() {
				if _, err := SetAlpha(m, change, 0); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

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
	_ "embed"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
)

// spreads has the samples that the function GradientImage of the C program calculates. The command line has no option for the spread.
// Each line has the kind, the spread, and the samples of an image with 24×2 pixels.
//
//go:embed testdata/spread.txt
var spreads string

// stops returns stops that are not at the ends of the gradient.
func stops(t testing.TB) []Stop {
	t.Helper()
	var list []Stop
	for _, s := range []struct {
		offset float64
		name   string
	}{{0.9, "blue"}, {0.1, "red"}, {0.4, "lime"}} { // The order must not have an effect.
		color, err := colors.Parse(s.name)
		if err != nil {
			t.Fatal(err)
		}
		list = append(list, Stop{s.offset, color})
	}
	return list
}

// TestSpread compares all kinds of gradients with [spreads].
func TestSpread(t *testing.T) {
	var settings raster.Properties
	settings.Set("gradient:vector", "5,0,11,1")
	settings.Set("gradient:center", "7,0")
	settings.Set("gradient:radii", "6,5")
	for line := range strings.Lines(spreads) {
		fields := strings.Fields(line)
		var kind Kind
		var spread Spread
		fmt.Sscan(line, &kind, &spread)
		g := New(kind, 24, 2, &settings)
		g.Spread, g.Stops = spread, stops(t)
		m, err := raster.New(24, 2, raster.SRGB)
		if err != nil {
			t.Fatal(err)
		}
		if err := g.Paint(m); err != nil {
			t.Fatal(err)
		}
		for i, v := range m.Pix {
			if want, _ := number.Parse(fields[i+2]); v != float32(want) {
				t.Errorf("kind %d, spread %d, sample %d: %v, the C program has %v", kind, spread, i, v, want)
				break
			}
		}
	}
}

// TestPaint examines the area of a gradient, and the errors.
func TestPaint(t *testing.T) {
	m := reftest.Noise(t, 5, 5, raster.GRAY, raster.Alpha)
	before := m.Clone()
	g := New(Radial, 5, 5, &raster.Properties{})
	if err := g.Paint(m); !errors.Is(err, ErrStops) {
		t.Errorf("the error is %v", err)
	}
	g.Stops, g.Bounds = stops(t), geometry.Rect{Width: 2, Height: 3, X: 1, Y: 2}
	if err := g.Paint(m); err != nil {
		t.Fatal(err)
	}
	for y := range 5 {
		for x := range 5 {
			inside := x >= 1 && x < 3 && y >= 2
			if changed := m.Row(y)[2*x+1] != before.Row(y)[2*x+1]; changed != inside {
				t.Errorf("pixel (%d,%d) changed: %v", x, y, changed)
			}
		}
	}
	for _, r := range []geometry.Rect{{Width: 6, Height: 1}, {Width: 1, Height: 1, X: -1}, {Width: 1, Height: 2, Y: 4}} {
		if g.Bounds = r; !errors.Is(g.Paint(m), ErrBounds) {
			t.Errorf("no error for %v", r)
		}
	}
}

// TestOver puts colors over a pixel with and without alpha.
func TestOver(t *testing.T) {
	red := Color{raster.Max, 0, 0, 0, raster.Max}
	pixel := []float32{0, 0, raster.Max, 0}
	Over(pixel, []raster.Channel{raster.Red, raster.Green, raster.Blue, raster.Alpha}, &red, raster.Max/2.0, 0)
	if pixel[0] != raster.Max || pixel[2] != 0 || pixel[3] != raster.Max/2.0 {
		t.Errorf("a color over a transparent pixel gives %v", pixel)
	}
	gray := []float32{0}
	Over(gray, []raster.Channel{raster.Gray}, &red, raster.Max/2.0, raster.Max)
	if gray[0] != raster.Max/2.0 {
		t.Errorf("a color over a black pixel gives %v", gray)
	}
}

// Benchmark measures the spreads for one million pixels.
func Benchmark(b *testing.B) {
	m, err := raster.New(1000, 1000, raster.SRGB, raster.Alpha)
	if err != nil {
		b.Fatal(err)
	}
	for kind, name := range []string{"linear", "radial"} {
		for spread, method := range []string{"pad", "reflect", "repeat"} {
			g := New(Kind(kind), 1000, 1000, &raster.Properties{})
			g.Spread, g.Stops = Spread(spread), stops(b)
			b.Run(name+" "+method, func(b *testing.B) {
				for b.Loop() {
					if err := g.Paint(m); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}

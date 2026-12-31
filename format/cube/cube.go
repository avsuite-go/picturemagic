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

// Changed: ported to Go from coders/cube.c in ImageMagick 7.1.2-39.

// Package cube reads the color tables of programs for films, which have the extension ".cube". The result is a picture that the option
// -hald-clut can use. Its level is 8, or the value of the setting "scene" in [format.DecodeOptions.Defines].
//
// A file has a line with the size, and then a line with red, green and blue for each color of the table.
package cube

import (
	"fmt"
	"math"
	"strings"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/internal/token"
	"github.com/avsuite-go/picturemagic/raster"
)

// These are the levels of the picture, and the limits for the number of colors in one direction of a table.
const (
	usualLevel = 8
	minLevel   = 2
	maxLevel   = 256
	maxCurve   = 65536
)

// init registers the name.
func init() {
	format.Register(&format.Format{Name: "CUBE", Description: "Cube LUT", Single: true, Decode: decode})
}

// color has red, green and blue from 0 to 1.
type color [3]float32

// mix returns a color between two colors.
//
// Parameters:
//   - a, b: the colors.
//   - t: the position. The value 0 gives the first color.
func mix(a, b color, t float32) color {
	for i := range a {
		a[i] += float32(t * (b[i] - a[i]))
	}
	return a
}

// table has the colors of a file. Red changes first.
type table struct {
	size   int
	curves bool // There is one table for each component. If it is false, there is a color for each mix of the components.
	colors []color
}

// invalid returns the error for a damaged part of a file.
func invalid(part string) error { return fmt.Errorf("%s: %w", part, format.ErrCorrupt) }

// parse reads a file. The second result is the title.
//
// Parameters:
//   - text: the file.
func parse(text string) (*table, string, error) {
	t, title := &table{}, ""
	count := 0 // The number of colors in the table.
	for line := range strings.Lines(text) {
		words := token.Reader{Rest: line}
		switch word := strings.ToUpper(words.Next()); {
		case (word == "LUT_1D_SIZE" || word == "LUT_3D_SIZE") && count == 0:
			t.size, t.curves = number.ParseInteger(words.Next()), word == "LUT_1D_SIZE"
			if t.size < minLevel || t.curves && t.size > maxCurve || !t.curves && t.size > maxLevel {
				return nil, "", invalid("size")
			}
			if count = t.size; !t.curves {
				count *= t.size * t.size
			}
			if count > len(text)/len("0 0 0\n") {
				return nil, "", invalid("number of colors")
			}
			t.colors = make([]color, 0, count)
		case word == "TITLE":
			title = words.Next()
		case word != "" && strings.Contains("0123456789+-.", word[:1]):
			if len(t.colors) == count {
				if count == 0 {
					return nil, "", invalid("header")
				}
				return t, title, nil
			}
			var c color
			for i, rest := 0, line; i < len(c); i++ {
				v, n := number.Parse(rest)
				if rest = rest[n:]; !math.IsNaN(v) {
					c[i] = float32(v)
				}
			}
			t.colors = append(t.colors, c)
		}
	}
	if count == 0 || len(t.colors) < count {
		return nil, "", invalid("table")
	}
	return t, title, nil
}

// position returns the numbers of the two adjacent colors in one direction, and the position between them.
//
// Parameters:
//   - v: the position in the table.
func (t *table) position(v float64) (low, high int, part float32) {
	low = min(int(v), t.size-1)
	return low, min(low+1, t.size-1), float32(v - float64(low))
}

// at returns the color for a position in the table.
//
// Parameters:
//   - r, g, b: the position, from 0 to the size.
func (t *table) at(r, g, b float64) color {
	if t.curves {
		var result color
		for i, v := range [3]float64{r, g, b} {
			low, high, part := t.position(v)
			result[i] = mix(t.colors[low], t.colors[high], part)[i]
		}
		return result
	}
	r0, r1, red := t.position(r)
	g0, g1, green := t.position(g)
	b0, b1, blue := t.position(b)
	row := func(g, b int) color {
		start := (b*t.size + g) * t.size
		return mix(t.colors[start+r0], t.colors[start+r1], red)
	}
	return mix(mix(row(g0, b0), row(g1, b0), green), mix(row(g0, b1), row(g1, b1), green), blue)
}

// decode makes a picture from the table. It is the function [format.Format.Decode].
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	t, title, err := parse(string(s.Next(s.Left())))
	if err != nil {
		return nil, err
	}
	scene, _ := o.Defines.Get("scene")
	level := number.ParseInteger(scene)
	if level < minLevel || level > maxLevel {
		level = usualLevel
	}
	steps := level * level // The number of values of each component.
	m, err := o.NewImage(steps*level, steps*level, raster.SRGB)
	if err != nil {
		return nil, err
	}
	if title != "" {
		m.Properties.Set("title", title)
	}
	scale := float64(t.size-1) / float64(steps-1)
	parallel.Rows(m.Height(), func(y, end int) {
		for ; y < end; y++ {
			row := m.Row(y)
			for x := range m.Width() {
				i := y*m.Width() + x
				c := t.at(scale*float64(i%steps), scale*float64(i/steps%steps), scale*float64(i/steps/steps))
				for j, v := range c {
					row[x*len(c)+j] = float32(raster.Max * float64(v))
				}
			}
		}
	})
	return []*raster.Image{m}, nil
}

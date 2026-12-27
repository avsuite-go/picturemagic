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

// Changed: ported to Go from GetDrawInfo in MagickCore/draw.c in ImageMagick 7.1.2-39.

package draw

import (
	"math"
	"strings"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/raster"
)

// ReadSettings makes the settings of a drawing from the settings of the command line, such as "strokewidth". A setting that is not there
// or not correct has its usual value. The error is about the setting "affine", and the other settings are also correct in this case.
//
// Parameters:
//   - from: the settings of the command line.
func ReadSettings(from *raster.Properties) (Settings, error) {
	text := func(name string) string {
		v, _ := from.Get(name)
		return v
	}
	value := func(name string, usual float64) float64 {
		if v, found := from.Get(name); found {
			usual, _ = number.Parse(v)
		}
		return usual
	}
	color := func(name string, usual raster.Color) raster.Color {
		if c, err := colors.Parse(text(name)); err == nil && text(name) != "" {
			return c.Color
		}
		return usual
	}
	s := NewSettings()
	s.Fill, s.Stroke = color("fill", s.Fill), color("stroke", s.Stroke)
	s.BorderColor = color("bordercolor", s.BorderColor)
	s.StrokeWidth = value("strokewidth", 1)
	s.Gravity, _ = geometry.ParseGravity(text("gravity"))
	s.Jagged = text("antialias") == "false"
	s.Text = TextSettings{
		Font: text("font"), Family: text("family"), Style: simplify(text("style")), Stretch: simplify(text("stretch")),
		Size: value("pointsize", 12), Weight: ParseWeight(text("weight")), Direction: simplify(text("direction")),
		Kerning: value("kerning", 0), LineSpace: value("interline-spacing", 0), WordSpace: value("interword-spacing", 0),
		Undercolor: color("undercolor", raster.Color{}), Density: text("density"), Encoding: text("encoding"), Jagged: s.Jagged,
		Hidden:    text("render") == "true", // The C program has the option in the opposite sense.
		WordBreak: simplify(text("word-break")),
	}
	s.Text.MaxLetters = ParseMaxLetters(text("text:max-glyphs"))
	var err error
	if matrix, found := from.Get("affine"); found {
		s.Affine, err = ParseAffine(matrix)
	}
	return s, err
}

// ParseMaxLetters reads the largest number of letters of a text for [TextSettings.MaxLetters].
//
// Parameters:
//   - text: a number that can have a prefix such as "K", or "unlimited". An empty text selects the usual limit.
func ParseMaxLetters(text string) int {
	switch {
	case text == "":
		return 0
	case strings.EqualFold(text, "unlimited"):
		return math.MaxInt
	}
	return int(max(1, min(number.ParseSize(text), 1<<40)))
}

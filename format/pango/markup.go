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

// Changed: ported to Go from coders/pango.c in ImageMagick 7.1.2-39, with the markup of the library Pango.

package pango

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/raster"
)

// line is the type of a line below, through or above a text.
type line uint8

// These are the types of lines.
const (
	noLine line = iota
	single
	double
	low
	wave
)

// lines has the names of the types.
var lines = map[string]line{"none": noLine, "single": single, "double": double, "low": low, "error": wave,
	"single-line": single, "double-line": double, "error-line": wave}

// rule is a line with its color. The usual color is that of the text.
type rule struct {
	line
	color *raster.Color
}

// style has the properties of a part of a text.
type style struct {
	family, slant, stretch      string
	weight                      int
	size                        float64 // In points.
	scale                       float64 // The factor for the size.
	rise                        float64 // The distance above the usual line, in points.
	spacing                     float64 // The additional distance between two letters, in points.
	raised                      float64 // The distance above the usual line, as a part of the size. It is for superscript and subscript.
	color, background           *raster.Color
	underline, strike, overline rule
}

// piece is a part of a text whose letters have the same properties.
type piece struct {
	text  string
	style *style
}

// errMarkup tells that a text is not correct markup.
var errMarkup = errors.New("the markup is not correct")

// step is the factor between two sizes such as "large" and "x-large".
const step = 1.2

// These are the size and the distances of superscript and subscript, as parts of the usual size. Most fonts have these values.
const (
	script = 0.7
	above  = 0.48
	below  = 0.14
)

// scales has the names of the sizes.
var scales = map[string]float64{"xx-small": 1 / (step * step * step), "x-small": 1 / (step * step), "small": 1 / step, "medium": 1,
	"large": step, "x-large": step * step, "xx-large": step * step * step}

// weights has the names of the thicknesses.
var weights = map[string]int{"thin": 100, "ultralight": 200, "ultra-light": 200, "extra-light": 200, "light": 300, "semilight": 350,
	"semi-light": 350, "demi-light": 350, "book": 380, "normal": 400, "regular": 400, "medium": 500, "semibold": 600, "semi-bold": 600,
	"demi-bold": 600, "bold": 700, "ultrabold": 800, "ultra-bold": 800, "extra-bold": 800, "heavy": 900, "black": 900,
	"ultraheavy": 900, "ultra-heavy": 900, "ultra-black": 900, "extra-black": 900}

// stretches has the names of the widths in the form for the settings of a text.
var stretches = map[string]string{"ultracondensed": "ultracondensed", "extracondensed": "extracondensed", "condensed": "condensed",
	"semicondensed": "semicondensed", "normal": "normal", "semiexpanded": "semiexpanded", "expanded": "expanded",
	"extraexpanded": "extraexpanded", "ultraexpanded": "ultraexpanded"}

// tags changes the style for the simple elements.
var tags = map[string]func(s *style){
	"markup": func(*style) {}, "span": func(*style) {},
	"b":     func(s *style) { s.weight = 700 },
	"i":     func(s *style) { s.slant = "italic" },
	"u":     func(s *style) { s.underline.line = single },
	"s":     func(s *style) { s.strike.line = single },
	"tt":    func(s *style) { s.family = "monospace" },
	"big":   func(s *style) { s.scale *= step },
	"small": func(s *style) { s.scale /= step },
	"sup":   func(s *style) { s.raised, s.scale = s.raised+above*s.scale, s.scale*script },
	"sub":   func(s *style) { s.raised, s.scale = s.raised-below*s.scale, s.scale*script },
}

// parse reads a text with markup.
//
// Parameters:
//   - text: the markup.
//   - base: the usual style.
func parse(text string, base style) ([]piece, error) {
	decoder := xml.NewDecoder(strings.NewReader("<markup>" + text + "</markup>"))
	styles := []*style{&base}
	var pieces []piece
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			return pieces, nil
		}
		if err != nil {
			return nil, fmt.Errorf("%w: %w", errMarkup, err)
		}
		switch t := token.(type) {
		case xml.StartElement:
			change, found := tags[t.Name.Local]
			if !found || t.Name.Local != "span" && len(t.Attr) > 0 {
				return nil, fmt.Errorf("%w: the element %s", errMarkup, t.Name.Local)
			}
			s := *styles[len(styles)-1]
			change(&s)
			if err := s.set(t.Attr, &base); err != nil {
				return nil, err
			}
			styles = append(styles, &s)
		case xml.EndElement:
			styles = styles[:len(styles)-1]
		case xml.CharData:
			pieces = append(pieces, piece{string(t), styles[len(styles)-1]})
		}
	}
}

// set changes a style with the attributes of an element.
//
// Parameters:
//   - attributes: the attributes.
//   - base: the usual style, for sizes in percent.
func (s *style) set(attributes []xml.Attr, base *style) error {
	attributes = slices.Clone(attributes)
	isFont := func(name string) bool { return name == "font" || name == "font_desc" }
	slices.SortStableFunc(attributes, func(a, b xml.Attr) int { // The other attributes have priority over the font.
		switch {
		case isFont(a.Name.Local) == isFont(b.Name.Local):
			return 0
		case isFont(a.Name.Local):
			return -1
		}
		return 1
	})
	alpha, backgroundAlpha := float32(-1), float32(-1)
	for _, a := range attributes {
		var err error
		switch v := strings.TrimSpace(a.Value); strings.ReplaceAll(a.Name.Local, "-", "_") {
		case "font", "font_desc":
			s.describe(v)
		case "face", "font_family":
			s.family = v
		case "size", "font_size":
			err = s.resize(v, base)
		case "font_scale":
			switch v {
			case "superscript", "subscript":
				s.scale *= script
			case "small-caps", "none":
			default:
				err = errMarkup
			}
		case "style", "font_style":
			if v != "normal" && v != "oblique" && v != "italic" {
				err = errMarkup
			}
			s.slant = v
		case "weight", "font_weight":
			s.weight, err = choose(weights, v)
			if n, failed := strconv.Atoi(v); failed == nil {
				s.weight, err = min(max(n, 100), 900), nil
			}
		case "stretch", "font_stretch":
			s.stretch, err = choose(stretches, v)
		case "foreground", "fgcolor", "color":
			s.color, err = parseColor(v)
		case "background", "bgcolor":
			s.background, err = parseColor(v)
		case "alpha", "fgalpha":
			alpha, err = parseAlpha(v)
		case "background_alpha", "bgalpha":
			backgroundAlpha, err = parseAlpha(v)
		case "underline":
			s.underline.line, err = choose(lines, v)
		case "underline_color":
			s.underline.color, err = parseColor(v)
		case "overline":
			s.overline.line, err = choose(lines, v)
		case "overline_color":
			s.overline.color, err = parseColor(v)
		case "strikethrough":
			s.strike.line = noLine
			if v == "true" || v == "yes" || v == "t" || v == "y" {
				s.strike.line = single
			}
		case "strikethrough_color":
			s.strike.color, err = parseColor(v)
		case "rise":
			s.rise, err = parseLength(v)
		case "baseline_shift":
			switch v {
			case "superscript":
				s.raised += above * s.scale
			case "subscript":
				s.raised -= below * s.scale
			case "none":
				s.raised, s.rise = 0, 0
			default:
				s.rise, err = parseLength(v)
			}
		case "letter_spacing":
			s.spacing, err = parseLength(v)
		case "variant", "font_variant", "font_features", "lang", "fallback", "gravity", "gravity_hint", "show", "insert_hyphens",
			"allow_breaks", "line_height", "text_transform", "segment": // These have no effect.
		default:
			err = errMarkup
		}
		if err != nil {
			return fmt.Errorf("%w: the attribute %s", errMarkup, a.Name.Local)
		}
	}
	if alpha >= 0 {
		c := raster.Color{}
		if s.color != nil {
			c = *s.color
		}
		c.Alpha = alpha
		s.color = &c
	}
	if backgroundAlpha >= 0 && s.background != nil {
		c := *s.background
		c.Alpha = backgroundAlpha
		s.background = &c
	}
	return nil
}

// choose returns the value for a name, or an error.
//
// Parameters:
//   - values: all values.
//   - name: the name.
func choose[T any](values map[string]T, name string) (T, error) {
	v, found := values[strings.ToLower(name)]
	if !found {
		return v, errMarkup
	}
	return v, nil
}

// parseColor reads a color, such as "red" or "#ff0000".
func parseColor(text string) (*raster.Color, error) {
	spec, err := colors.Parse(text)
	if err != nil {
		return nil, err
	}
	return &spec.Color, nil
}

// parseAlpha reads an alpha value from 1 to 65535, or in percent.
func parseAlpha(text string) (float32, error) {
	number, percent := strings.CutSuffix(text, "%")
	v, err := strconv.ParseFloat(number, 32)
	if percent {
		v *= raster.Max / 100
	}
	if err != nil || v < 0 || v > raster.Max {
		return 0, errMarkup
	}
	return float32(v), nil
}

// unit is the number of the units of Pango in a point.
const unit = 1024

// parseLength reads a length in points. A number without a unit is in 1/1024 point.
func parseLength(text string) (float64, error) {
	number, points := strings.CutSuffix(text, "pt")
	v, err := strconv.ParseFloat(number, 64)
	if err != nil || v > 1e9 || v < -1e9 || v != v {
		return 0, errMarkup
	}
	if points {
		return v, nil
	}
	return v / unit, nil
}

// resize changes the size of the letters.
//
// Parameters:
//   - text: a name, a length, or a value in percent.
//   - base: the usual style.
func (s *style) resize(text string, base *style) error {
	if scale, found := scales[text]; found {
		s.scale = scale
		return nil
	}
	switch text {
	case "smaller":
		s.scale /= step
		return nil
	case "larger":
		s.scale *= step
		return nil
	}
	if number, percent := strings.CutSuffix(text, "%"); percent {
		v, err := strconv.ParseFloat(number, 64)
		if err != nil || !(v > 0 && v < 1e6) {
			return errMarkup
		}
		s.scale = base.scale * v / 100
		return nil
	}
	v, err := parseLength(text)
	if err != nil || v < 0 {
		return errMarkup
	}
	s.size = v
	return nil
}

// describe reads a font such as "DejaVu Sans, Arial Bold Italic 20".
func (s *style) describe(text string) {
	words := strings.Fields(text)
	if n := len(words); n > 0 {
		number, pixels := strings.CutSuffix(words[n-1], "px")
		if v, err := strconv.ParseFloat(number, 64); err == nil && v > 0 && v < 1e6 {
			if pixels {
				v = v * pointsInInch / usualDensity
			}
			s.size, words = v, words[:n-1]
		}
	}
	for ; len(words) > 0; words = words[:len(words)-1] {
		word := strings.ToLower(words[len(words)-1])
		if strings.HasSuffix(word, ",") {
			break
		}
		if weight, found := weights[word]; found {
			if word != "normal" && word != "regular" {
				s.weight = weight
			}
		} else if stretch, found := stretches[strings.ReplaceAll(word, "-", "")]; found {
			s.stretch = stretch
		} else if word == "italic" || word == "oblique" {
			s.slant = word
		} else if word != "roman" && word != "small-caps" {
			break
		}
	}
	if family := strings.Trim(strings.Join(words, " "), " ,"); family != "" {
		s.family = family
	}
}

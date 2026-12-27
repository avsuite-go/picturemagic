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

// Changed: ported to Go from MagickCore/color.c in ImageMagick 7.1.2-39.

// Package colors has the names of the colors, and the text form of colors.
package colors

import (
	_ "embed"
	"errors"
	"fmt"
	"iter"
	"math"
	"strconv"
	"strings"

	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/raster"
)

const epsilon = 1e-12 // Values with a smaller difference are equal.

// These errors tell why [Parse] cannot read a color.
var (
	ErrUnknown = errors.New("the color is not known")
	ErrSpace   = errors.New("the port does not support colors in this color space yet")
)

// Spec is a color with the information that its text contains.
type Spec struct {
	raster.Color
	Space    raster.Colorspace
	Depth    int  // The number of bits of a component in the text.
	HasAlpha bool // The text has an alpha value.
}

// At returns the color of a pixel.
//
// Parameters:
//   - m: the image.
//   - x, y: the position of the pixel.
func At(m *raster.Image, x, y int) Spec {
	p := m.Row(y)[x*len(m.Channels()):]
	r, g, b := m.ColorOffsets()
	s := Spec{Color: raster.Color{Red: p[r], Green: p[g], Blue: p[b], Alpha: raster.Max}, Space: m.Space, Depth: m.Depth}
	if m.Has(raster.Black) {
		s.Black = p[m.Offset(raster.Black)]
	}
	if s.HasAlpha = m.Has(raster.Alpha); s.HasAlpha {
		s.Alpha = p[m.Offset(raster.Alpha)]
	}
	return s
}

// Standard is a set of the standards that define the name of a color.
type Standard uint8

// These are the values of [Standard].
const (
	SVG Standard = 1 << iota
	X11
	XPM
)

// Named is a color with a name.
type Named struct {
	Name      string
	Standards Standard
	Spec
}

// table has one line for each name, with the color and the standards. The order is the same as in ImageMagick, because the first
// name of a color has priority.
//
//go:embed names.txt
var table string

// byName has the colors by the name in small letters.
var byName = func() map[string]Named {
	m := map[string]Named{}
	for n := range All() {
		if key := strings.ToLower(n.Name); m[key].Name == "" {
			m[key] = n
		}
	}
	return m
}()

// All returns all colors with a name. The order is the same as in ImageMagick.
func All() iter.Seq[Named] {
	return func(yield func(Named) bool) {
		for line := range strings.Lines(table) {
			f := strings.Fields(line)
			v, _ := strconv.ParseUint(f[1], 16, 32)
			n := Named{Name: f[0], Spec: Spec{Depth: 8}}
			n.Color = raster.Color{Red: raster.From8(uint8(v >> 16)), Green: raster.From8(uint8(v >> 8)), Blue: raster.From8(uint8(v)), Alpha: raster.Max}
			for i, letter := range "SXP" {
				if strings.ContainsRune(f[2], letter) {
					n.Standards |= 1 << i
				}
			}
			switch n.Name {
			case "none", "freeze", "matte", "transparent":
				n.Alpha, n.HasAlpha = 0, true
			}
			if !yield(n) {
				return
			}
		}
	}
}

// Parse reads a color, such as "red", "#FF0000", "rgb(255,0,0)" or "cmyk(0%,100%,100%,0%)". An empty text is white.
//
// If the text is not correct, the result is black.
func Parse(text string) (Spec, error) {
	black := Spec{Color: raster.Color{Alpha: raster.Max}, Depth: 16}
	text = strings.TrimLeft(text, " \t\n\v\f\r")
	if text == "" {
		text = "white"
	}
	if strings.HasPrefix(text, "#") {
		if s, ok := parseHex(text[1:]); ok {
			return s, nil
		}
		return black, fmt.Errorf("%q: %w", text, ErrUnknown)
	}
	if strings.Contains(text, "(") {
		s, err := parseFunction(text)
		if err != nil {
			return black, fmt.Errorf("%q: %w", text, err)
		}
		return s, nil
	}
	n, found := byName[strings.ToLower(strings.Join(strings.Fields(text), ""))]
	if !found {
		return black, fmt.Errorf("%q: %w", text, ErrUnknown)
	}
	if prefix := strings.ToLower(text[:min(4, len(text))]); prefix == "gray" || prefix == "grey" {
		n.Space = raster.GRAY
	}
	return n.Spec, nil
}

// parseHex reads a color with hexadecimal digits. The number of the digits tells if there is an alpha value.
//
// Parameters:
//   - text: the digits. The function ignores the text after the digits.
func parseHex(text string) (Spec, bool) {
	n := len(text) - len(strings.TrimLeft(text, "0123456789abcdefABCDEF"))
	s := Spec{Color: raster.Color{Alpha: raster.Max}}
	parts := []*float32{&s.Red, &s.Green, &s.Blue}
	switch n {
	case 3, 6, 9, 12, 24, 48:
	case 4, 8, 16, 32, 64:
		parts, s.HasAlpha = append(parts, &s.Alpha), true
	default:
		return s, false
	}
	size := n / len(parts)
	s.Depth = 4 * size
	for i, part := range parts {
		v, _ := strconv.ParseUint(text[i*size:(i+1)*size], 16, 64)
		*part = raster.FromRange(v, raster.DepthMax(s.Depth))
	}
	return s, true
}

// spaces has the color spaces that a color can have.
var spaces = map[string]raster.Colorspace{"srgb": raster.SRGB, "rgb": raster.RGB, "gray": raster.GRAY,
	"lineargray": raster.LinearGRAY, "cmyk": raster.CMYK}

// others has the names of the color spaces that the port does not have yet.
const others = " adobe98 cat02lms cielab cmy displayp3 hclp hsi jzazbz lab lch lchab lchuv lms log luv ohta oklab oklch prophoto rec601ycbcr rec709ycbcr scrgb transparent undefined xyy xyz ycbcr ydbdr ycc yiq ypbpr yuv "

// parseFunction reads a color with the name of a color space and its components.
func parseFunction(text string) (Spec, error) {
	name, arguments, _ := strings.Cut(text, "(")
	scale, icc := 257.0, false
	if device, found := strings.CutPrefix(strings.ToLower(name), "device-"); found {
		if name, icc = device, true; !strings.Contains(text, "%") {
			scale = raster.Max
		}
	}
	if name = strings.ToLower(name); name == "color" || name == "icc-color" {
		// The color space is the first argument.
		end := strings.IndexAny(arguments, " ,")
		if end < 0 {
			end = len(arguments)
		}
		name, arguments = strings.ToLower(arguments[:end]), arguments[min(end+1, len(arguments)):]
		scale, icc = raster.Max, true
	}
	s := Spec{Color: raster.Color{Alpha: raster.Max}, Depth: 16}
	if short, found := strings.CutSuffix(name, "a"); found && short != "" {
		name, s.HasAlpha = short, true
	}
	// The program ignores the text after a space, and the characters "-" and "_".
	word, _, _ := strings.Cut(strings.NewReplacer("-", "", "_", "").Replace(name), " ")
	convert, space := hueToRGB[name], raster.SRGB
	if convert == nil {
		var known bool
		if space, known = spaces[word]; !known {
			if strings.Contains(others, " "+word+" ") {
				return s, ErrSpace
			}
			return s, ErrUnknown
		}
	}
	if s.Space = space; !icc && space == raster.RGB {
		s.Space, s.Depth = raster.SRGB, 8 // The standard SVG makes this rule.
	}
	c := parseComponents(arguments)
	if c.count == 0 {
		// The text is a name, such as in "rgb(red)".
		arguments = strings.NewReplacer("(", "", ")", "").Replace(arguments)
		if arguments == "" || strings.EqualFold(arguments, text) {
			return s, ErrUnknown
		}
		named, err := Parse(arguments)
		named.Space = s.Space
		return named, err
	}
	for i, part := range []*float32{&s.Red, &s.Green, &s.Blue}[:min(3, c.count)] {
		*part = float32(scale * c.values[i])
	}
	s.HasAlpha = s.HasAlpha || c.slash
	if c.count > 3 {
		switch {
		case s.Space == raster.CMYK:
			s.Black = float32(scale * c.values[3])
		case c.slash:
			s.Alpha = float32(scale * c.values[3])
		case s.HasAlpha:
			s.Alpha = float32(raster.Max * c.values[3])
		}
	}
	if c.count > 4 && s.HasAlpha {
		s.Alpha = float32(raster.Max * c.values[4])
	}
	if name == "gray" || name == "lineargray" {
		s.Green, s.Blue = s.Red, s.Red
		if c.count > 1 && s.HasAlpha {
			s.Alpha = float32(raster.Max * c.values[1])
		}
	}
	if convert != nil {
		hue := math.Mod(math.Mod(c.values[0], 360)+360, 360) / 360
		r, g, b := convert(hue, c.values[1]*(1.0/255), c.values[2]*(1.0/255))
		s.Red, s.Green, s.Blue = float32(raster.Max*r), float32(raster.Max*g), float32(raster.Max*b)
	}
	return s, nil
}

// components has the numbers of a color.
type components struct {
	values [5]float64
	count  int
	slash  bool // There is a "/" after one of the numbers. The number after it is alpha.
}

// hundredth is a variable, because the compiler calculates constants with more precision than C.
var hundredth = 0.01

// percent is the value of one percent of 255.
var percent = hundredth * 255

// parseComponents reads the numbers of a color. A percentage is relative to 255.
//
// Parameters:
//   - text: the numbers, with commas or spaces between them. The function stops at the first text that is not a number.
func parseComponents(text string) components {
	c := components{}
	text = strings.TrimPrefix(text, "(")
	for c.count < len(c.values) && text != "" && text[0] != ')' {
		v, n := number.Parse(text)
		if n == 0 {
			break
		}
		v, text = float64(float32(v)), text[n:]
		if strings.HasPrefix(text, "%") {
			v, text = v*percent, text[1:]
		}
		if c.count == 0 && len(text) >= 3 && strings.EqualFold(text[:3], "deg") {
			text = text[3:]
		}
		c.values[c.count] = v
		c.count++
		text = strings.TrimPrefix(strings.TrimLeft(text, " \t\n\v\f\r"), ",")
		if strings.HasPrefix(text, "/") {
			c.slash, text = true, text[1:]
		}
	}
	return c
}

// Name returns the SVG name of the color, or the same text as [Spec.Function] if there is no name.
//
// Parameters:
//   - precision: the number of digits in a number.
func (s Spec) Name(precision int) string {
	if s.Space == raster.SRGB {
		near := func(a, b float32) bool { return math.Abs(float64(a)-float64(b)) < epsilon }
		for n := range All() {
			if n.Standards&SVG != 0 && near(n.Red, s.Red) && near(n.Green, s.Green) && near(n.Blue, s.Blue) &&
				(near(n.Alpha, s.Alpha) || !s.HasAlpha && n.Alpha == raster.Max) {
				return n.Name
			}
		}
	}
	return s.Function(precision)
}

// Function returns the color as a function, such as "srgb(255,0,0)". The components are percentages if they do not fit in 8 bits.
//
// Parameters:
//   - precision: the number of digits in a number.
func (s Spec) Function(precision int) string {
	parts := []float32{s.Red, s.Green, s.Blue}
	scale, unit := 255.0, ""
	switch {
	case s.Space == raster.CMYK:
		parts = append(parts, s.Black)
	case !fits8(s.Red, s.Green, s.Blue):
		scale, unit = 100, "%"
	}
	if len(s.Space.Channels()) == 1 {
		parts = parts[:1]
	}
	texts := make([]string, 0, 5)
	for _, v := range parts {
		texts = append(texts, number.Format(scale*(1.0/raster.Max)*float64(v), precision)+unit)
	}
	name := strings.ToLower(s.Space.String())
	if s.HasAlpha {
		name += "a"
		texts = append(texts, number.Format((1.0/raster.Max)*float64(s.Alpha), precision))
	}
	return name + "(" + strings.Join(texts, ",") + ")"
}

// fits8 tells if integers with 8 bits can store the components without a change.
func fits8(components ...float32) bool {
	for _, v := range components {
		if math.Abs(float64(raster.From8(raster.To8(v)))-float64(v)) >= 1e-6 {
			return false
		}
	}
	return true
}

// Hex returns the color with hexadecimal digits, such as "#FF0000". The depth of the color selects the number of digits.
func (s Spec) Hex() string {
	parts := []float32{s.Red, s.Green, s.Blue}
	if s.Space == raster.CMYK {
		parts = append(parts, s.Black)
	}
	if s.HasAlpha {
		parts = append(parts, s.Alpha)
	}
	text := "#"
	for _, v := range parts {
		switch {
		case s.Depth > 32:
			text += fmt.Sprintf("%08X%[1]08X", raster.To32(v))
		case s.Depth > 16:
			text += fmt.Sprintf("%08X", raster.To32(v))
		case s.Depth > 8:
			text += fmt.Sprintf("%04X", raster.To16(v))
		default:
			text += fmt.Sprintf("%02X", raster.To8(v))
		}
	}
	return text
}

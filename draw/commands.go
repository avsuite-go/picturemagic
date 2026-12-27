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

// Changed: ported to Go from RenderMVGContent in MagickCore/draw.c in ImageMagick 7.1.2-39.

package draw

import (
	"math"
	"slices"
	"strings"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/gradient"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/raster"
)

// changes has the commands that only change the state. The function reads the arguments.
var changes map[string]func(i *interpreter) error

// init makes the table. The functions use the table, thus a simple variable is not possible.
func init() {
	changes = map[string]func(i *interpreter) error{
		";": func(*interpreter) error { return nil },

		"affine": func(i *interpreter) error {
			m := &i.matrix // The order is different from the option -affine.
			return i.amounts(&m.SX, &m.RY, &m.RX, &m.SY, &m.TX, &m.TY)
		},
		"rotate": func(i *interpreter) error {
			angle, err := i.amount()
			i.matrix = Rotation(angle)
			return err
		},
		"scale":     func(i *interpreter) error { return i.amounts(&i.matrix.SX, &i.matrix.SY) },
		"skewx":     func(i *interpreter) error { return i.skew(&i.matrix.RY) },
		"skewy":     func(i *interpreter) error { return i.skew(&i.matrix.RX) },
		"translate": func(i *interpreter) error { return i.amounts(&i.matrix.TX, &i.matrix.TY) },

		"fill":           func(i *interpreter) error { return i.setInk(&i.fill) },
		"stroke":         func(i *interpreter) error { return i.setInk(&i.stroke) },
		"fill-opacity":   func(i *interpreter) error { return i.opacity(&i.fill) },
		"stroke-opacity": func(i *interpreter) error { return i.opacity(&i.stroke) },
		"opacity":        func(i *interpreter) error { return i.opacity(&i.fill, &i.stroke) },
		"border-color": func(i *interpreter) error {
			c, err := i.colorOf()
			i.BorderColor = c.Color
			return err
		},
		"stop-color": stopColor,

		"fill-rule":         func(i *interpreter) error { return choose(i, &i.Rule, rules) },
		"clip-rule":         func(i *interpreter) error { return choose(i, &i.Rule, rules) },
		"stroke-linecap":    func(i *interpreter) error { return choose(i, &i.Cap, caps) },
		"stroke-linejoin":   func(i *interpreter) error { return choose(i, &i.Join, joins) },
		"stroke-antialias":  func(i *interpreter) error { return i.setJagged(&i.Jagged) },
		"stroke-dasharray":  dashArray,
		"stroke-dashoffset": func(i *interpreter) error { return i.amounts(&i.DashOffset) },
		"stroke-miterlimit": func(i *interpreter) error {
			v, _ := number.Parse(i.Next())
			i.MiterLimit = int(max(0, min(v, 1<<24)))
			return nil
		},
		"stroke-width": func(i *interpreter) error {
			width, err := i.amount()
			if err != nil || i.inClip {
				return err
			}
			if i.StrokeWidth = width; width < 0 {
				return ErrSyntax
			}
			return nil
		},
		"gravity": func(i *interpreter) error {
			gravity, known := geometry.ParseGravity(i.Next())
			if i.Gravity = gravity; !known {
				return ErrSyntax
			}
			return nil
		},

		"push":       push,
		"pop":        pop,
		"use":        use,
		"class":      class,
		"clip-path":  clipPath,
		"clip-units": clipUnits,
		"mask":       mask,
		"compliance": func(i *interpreter) error {
			i.svg = strings.EqualFold(i.Next(), "SVG")
			return nil
		},
		// The port accepts these commands, but they have no effect. This is the same as in ImageMagick.
		"currentcolor":   skip,
		"gradient-units": skip,
		"offset":         skip,
		"viewbox": func(i *interpreter) error {
			var x, y, width, height float64
			return i.amounts(&x, &y, &width, &height)
		},

		"font": func(i *interpreter) error {
			if i.Text.Font = i.Next(); strings.EqualFold(i.Text.Font, "none") {
				i.Text.Font = ""
			}
			return nil
		},
		"font-family":    func(i *interpreter) error { return i.word(&i.Text.Family) },
		"font-size":      func(i *interpreter) error { return i.amounts(&i.Text.Size) },
		"font-stretch":   func(i *interpreter) error { return i.word(&i.Text.Stretch, stretches...) },
		"font-style":     func(i *interpreter) error { return i.word(&i.Text.Style, "any", "italic", "normal", "oblique") },
		"font-weight":    fontWeight,
		"text-align":     func(i *interpreter) error { return i.word(&i.Text.Align, alignments...) },
		"text-anchor":    func(i *interpreter) error { return i.word(&i.Text.Align, alignments...) },
		"text-antialias": func(i *interpreter) error { return i.setJagged(&i.Text.Jagged) },
		"decorate": func(i *interpreter) error {
			return i.word(&i.Text.Decoration, "linethrough", "none", "overline", "underline")
		},
		"direction":         func(i *interpreter) error { return i.word(&i.Text.Direction, directions...) },
		"density":           func(i *interpreter) error { return i.word(&i.Text.Density) },
		"encoding":          func(i *interpreter) error { return i.word(&i.Text.Encoding) },
		"kerning":           func(i *interpreter) error { return i.amounts(&i.Text.Kerning) },
		"interline-spacing": func(i *interpreter) error { return i.amounts(&i.Text.LineSpace) },
		"interword-spacing": func(i *interpreter) error { return i.amounts(&i.Text.WordSpace) },
		"word-spacing":      func(i *interpreter) error { return i.amounts(&i.Text.WordSpace) },
		"letter-spacing":    letterSpacing,
		"text-undercolor": func(i *interpreter) error {
			c, err := i.colorOf()
			i.Text.Undercolor = c.Color
			return err
		},
	}
}

// These are the names for the settings, in lowercase letters. The name "undefined" is always permitted.
var (
	rules      = map[string]Rule{"undefined": EvenOdd, "evenodd": EvenOdd, "nonzero": NonZero}
	caps       = map[string]Cap{"undefined": ButtCap, "butt": ButtCap, "round": RoundCap, "square": SquareCap}
	joins      = map[string]Join{"undefined": NoJoin, "bevel": BevelJoin, "miter": MiterJoin, "round": RoundJoin}
	alignments = []string{"center", "end", "left", "middle", "right", "start"}
	directions = []string{"righttoleft", "rtl", "lefttoright", "ltr", "toptobottom", "ttb"}
	stretches  = []string{
		"any", "condensed", "expanded", "extracondensed", "extraexpanded", "normal", "semicondensed", "semiexpanded", "ultracondensed",
		"ultraexpanded",
	}
	weights = map[string]int{
		"undefined": 0, "thin": 100, "extralight": 200, "ultralight": 200, "light": 300, "normal": 400, "regular": 400, "medium": 500,
		"demibold": 600, "semibold": 600, "bold": 700, "extrabold": 800, "ultrabold": 800, "heavy": 900, "black": 900,
	}
)

// simplify returns a name in lowercase letters, and without the characters "-" and "_".
func simplify(name string) string {
	return strings.NewReplacer("-", "", "_", "").Replace(strings.ToLower(name))
}

// choose reads the name of a value.
//
// Parameters:
//   - value: gets the value.
//   - names: all permitted names.
func choose[T any](i *interpreter, value *T, names map[string]T) error {
	v, known := names[simplify(i.Next())]
	if !known {
		return ErrSyntax
	}
	*value = v
	return nil
}

// skip reads an argument that has no effect.
func skip(i *interpreter) error {
	i.Next()
	return nil
}

// word reads a text.
//
// Parameters:
//   - value: gets the text.
//   - names: the permitted names in lowercase letters. If there are no names, all texts are permitted.
func (i *interpreter) word(value *string, names ...string) error {
	text := i.Next()
	if len(names) == 0 {
		*value = text
		return nil
	}
	text = simplify(text)
	switch {
	case text == "undefined":
		text = ""
	case !slices.Contains(names, text):
		return ErrSyntax
	}
	*value = text
	return nil
}

// setJagged reads the number 0 for edges without a mixture of colors.
func (i *interpreter) setJagged(value *bool) error {
	v, _ := number.Parse(i.Next())
	*value = int(v) == 0
	return nil
}

// skew reads an angle and sets a factor of the matrix.
func (i *interpreter) skew(factor *float64) error {
	angle, err := i.amount()
	*factor = math.Tan(radians(math.Mod(angle, 360)))
	return err
}

// setInk reads a color or the name of a pattern.
//
// Parameters:
//   - ink: the ink that changes.
func (i *interpreter) setInk(ink *ink) error {
	name := i.Next()
	if i.inClip {
		return nil
	}
	if _, found := i.definitions[name]; found {
		// The C program does not stop if a pattern is not correct.
		_ = i.tile(name, ink)
		return nil
	}
	if _, found := i.macros[name]; found {
		return nil
	}
	c, err := colors.Parse(name)
	ink.color = newTint(c.Color)
	if ink.alpha != raster.Max && (!i.svg || ink.color[raster.Alpha] != 0) {
		ink.color[raster.Alpha] = ink.alpha
	}
	return err
}

// opacity reads a number from 0 to 1 for the alpha value of inks.
func (i *interpreter) opacity(inks ...*ink) error {
	v, err := i.fraction()
	if i.inClip {
		return nil
	}
	if err != nil {
		return err
	}
	// In MVG, the first ink also selects the operation for the second ink.
	visible := inks[0].color[raster.Alpha] != 0
	for _, ink := range inks {
		if i.svg {
			ink.alpha *= v
			visible = ink.color[raster.Alpha] != 0
		} else {
			ink.alpha = raster.Max * v
		}
		if visible {
			ink.color[raster.Alpha] = ink.alpha
		} else if !i.svg {
			ink.color[raster.Alpha] = float64(float32(ink.alpha))
		}
	}
	return nil
}

// dashArray reads the lengths of dashes and gaps. All other texts, such as "none", remove the dashes.
func dashArray(i *interpreter) error {
	i.Dashes = nil
	if !i.IsNumber() {
		i.Next()
		return nil
	}
	var dashes []float64
	for {
		v, err := i.amount()
		if err != nil || v <= 0 {
			return ErrSyntax
		}
		dashes = append(dashes, v)
		more := i.Reader
		if more.Comma(); !more.IsNumber() {
			break
		}
	}
	if len(dashes)&1 != 0 {
		dashes = append(dashes, dashes...)
	}
	i.Dashes = dashes
	return nil
}

// stopColor reads a color of a gradient and its position.
func stopColor(i *interpreter) error {
	color, err := i.colorOf()
	if err != nil {
		return err
	}
	offset, err := i.fraction()
	i.stops = append(i.stops, gradient.Stop{Offset: offset, Color: color})
	return err
}

// gradient paints the full canvas with the colors of all stop-color commands.
func (i *interpreter) gradient() error {
	kind := gradient.Linear
	if i.base.radial {
		kind = gradient.Radial
	}
	g := gradient.New(kind, i.Width(), i.Height(), &raster.Properties{})
	g.Stops = i.stops
	return g.Paint(i.Image)
}

// fontWeight reads the name or the number of the thickness of the letters.
func fontWeight(i *interpreter) error {
	i.Text.Weight = ParseWeight(i.Next())
	return nil
}

// ParseWeight returns the thickness of the letters for a name such as "bold", or for a number.
func ParseWeight(text string) int {
	if weight, known := weights[simplify(text)]; known {
		return weight
	}
	v, _ := number.Parse(text)
	return int(max(0, min(v, 1000)))
}

// letterSpacing reads the distance between letters as a multiple of the width of a space.
func letterSpacing(i *interpreter) error {
	v, n := number.Parse(i.Next()) // The number can be in quotation marks.
	if n == 0 || v == 0 {
		i.Text.Kerning = 0
		return nil
	}
	if i.Typesetter == nil {
		return ErrText
	}
	s := i.settings()
	size, err := i.Typesetter.Measure(" ", &s)
	i.Text.Kerning = size.Width * v
	return err
}

// push starts a group.
func push(i *interpreter) error {
	switch group := strings.ToLower(i.Next()); group {
	case "":
		return nil
	case "graphic-context":
		if err := i.push(); err != nil {
			return err
		}
		if strings.HasPrefix(i.Rest, `"`) {
			i.id = i.Next()
		}
	case "defs":
		i.defs++
		i.hidden = i.defs > 0
	case "symbol":
		if strings.HasPrefix(i.Rest, `"`) {
			i.Next()
		}
		i.symbols++
		i.hidden = i.symbols > 0
	case "class", "clip-path": // Other commands use the text of these groups.
		if group == "clip-path" {
			i.Next()
		}
		_, err := i.skipTo(group)
		return err
	case "mask":
		i.Next()
	case "gradient":
		return pushGradient(i)
	case "pattern":
		return pushPattern(i)
	default:
		return ErrSyntax
	}
	return nil
}

// pop completes a group.
func pop(i *interpreter) error {
	switch strings.ToLower(i.Next()) {
	case "", "class", "clip-path", "gradient", "mask", "pattern":
	case "graphic-context":
		return i.pop()
	case "defs":
		i.defs--
		i.hidden = i.defs > 0
	case "symbol":
		i.symbols--
		i.hidden = i.symbols > 0
	default:
		return ErrSyntax
	}
	return nil
}

// pushGradient reads the definition of a gradient.
func pushGradient(i *interpreter) error {
	name, kind := i.Next(), i.Next()
	var a, b Point
	if err := i.amounts(&a.X, &a.Y, &b.X, &b.Y); err != nil {
		return err
	}
	if strings.EqualFold(kind, "radial") { // The radius has no effect.
		if i.Next() == "," {
			i.Next()
		}
	}
	text, err := i.skipTo("gradient")
	if err != nil {
		return err
	}
	a, b = i.Affine.Apply(a), i.Affine.Apply(b)
	size := func(from, to float64) int {
		v, _ := number.Parse(number.Format(max(math.Abs(to-from+1), 1), 6))
		return floor(v + 0.5)
	}
	i.definitions[name] = definition{commands: text, width: size(a.X, b.X), height: size(a.Y, b.Y), gradient: kind}
	return nil
}

// pushPattern reads the definition of a pattern.
func pushPattern(i *interpreter) error {
	name := i.Next()
	var x, y, width, height float64
	if err := i.amounts(&x, &y, &width, &height); err != nil {
		return err
	}
	text, err := i.skipTo("pattern")
	if err != nil {
		return err
	}
	i.definitions[name] = definition{commands: text, width: floor(width + 0.5), height: floor(height + 0.5)}
	return nil
}

// use does the commands of a named group again.
func use(i *interpreter) error {
	text, found := i.macros[i.Next()]
	if !found {
		return nil
	}
	if *i.cost >= maxExpansion {
		return ErrLimit
	}
	*i.cost++
	return i.state.run(i.canvas, text, i.cost, i.depth+1)
}

// class puts the commands of a class before the subsequent commands.
func class(i *interpreter) error {
	name := i.Next()
	if name == "" || name == ";" {
		return ErrSyntax
	}
	for _, g := range i.stack {
		if strings.EqualFold(g.id, name) { // The class uses itself.
			return nil
		}
	}
	if i.classes++; i.classes > maxDepth {
		return ErrNested
	}
	text, found := i.macros[name]
	if found && !i.hidden {
		i.id = name
		i.Rest = text + "\n" + i.Rest
	}
	return nil
}

// clipPath selects the area where the subsequent commands can draw.
func clipPath(i *interpreter) error {
	name := i.Next()
	if name == "" {
		return ErrSyntax
	}
	i.clipName = name
	text, found := i.macros[name]
	if !found {
		return nil
	}
	clip, err := i.stencil(text, true)
	if err != nil {
		return err
	}
	if i.state.clip = clip; !i.svg {
		i.setClip(clip)
	}
	return nil
}

// clipUnits reads the coordinates for a clip.
func clipUnits(i *interpreter) error {
	units := ""
	if err := i.word(&units, "objectboundingbox", "userspace", "userspaceonuse"); err != nil {
		return err
	}
	if units == "objectboundingbox" { // The C program uses a box with the size 0 here.
		i.origin, i.matrix = Identity, Affine{}
	}
	return nil
}

// mask selects the area where the subsequent commands can draw. A transparent area of the mask gives a mixture of colors.
func mask(i *interpreter) error {
	text, found := i.macros[i.Next()]
	if !found {
		return nil
	}
	layer, err := i.stencil(text, false)
	if err != nil {
		return err
	}
	if i.state.mask = layer; !i.svg {
		i.setMask(layer)
	}
	return nil
}

// settings returns the settings for a [Typesetter].
func (i *interpreter) settings() Settings { return i.state.settings() }

// settings returns the settings with the current colors.
func (g *state) settings() Settings {
	s := g.Settings
	s.Fill, s.Stroke = g.fill.color.color(), g.stroke.color.color()
	s.FillPattern, s.StrokePattern = g.fill.pattern, g.stroke.pattern
	return s
}

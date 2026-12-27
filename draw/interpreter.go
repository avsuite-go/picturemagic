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

// Changed: ported to Go from RenderMVGContent and the functions for masks and patterns in MagickCore/draw.c in ImageMagick 7.1.2-39.

package draw

import (
	"fmt"
	"math"
	"strings"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/gradient"
	"github.com/avsuite-go/picturemagic/internal/token"
	"github.com/avsuite-go/picturemagic/raster"
)

// These are the limits for commands that use other commands.
const (
	maxDepth     = 400
	maxExpansion = 1 << 18 // The largest cost of all parts that the commands use more than one time.
	layerCost    = 64      // The cost of a mask or a pattern with layerArea pixels. The cost of a simple use is 1.
	layerArea    = 1 << 18
)

// Commands does the commands of a text in the language MVG. An empty text changes nothing. For all other texts, the result has an alpha channel. If the image is gray but a color of the
// commands is not, the result has three color channels.
//
// If a command is not correct, the function returns an error together with the image that has the result of the commands before it.
//
// Parameters:
//   - m: the image. It does not change.
//   - text: the commands, such as "fill red circle 20,20 20,5".
//   - s: the settings at the start.
func Commands(m *raster.Image, text string, s Settings) (*raster.Image, error) {
	if text, _, _ = strings.Cut(text, "\x00"); text == "" {
		return m, nil
	}
	c, err := newCanvas(m)
	if err != nil {
		return nil, err
	}
	err = newState(s).run(c, text, new(int), 0)
	return c.Image, err
}

// state has the settings that the commands can change. A group of commands can have its own state.
type state struct {
	Settings
	fill, stroke ink

	id         string // The name of the group.
	svg        bool   // A clip and a mask belong to the state, and not to the image. The opacity is relative.
	hidden     bool   // The commands draw nothing.
	inClip     bool   // The commands make a clip. Colors have no effect.
	radial     bool   // The type of a gradient.
	clipName   string
	clip, mask []float32 // Refer to [canvas].
}

// newState makes a [state].
func newState(s Settings) *state {
	return &state{Settings: s, fill: newInk(s.Fill, s.FillPattern), stroke: newInk(s.Stroke, s.StrokePattern)}
}

// interpreter does the commands of one text.
type interpreter struct {
	*canvas
	*state // The current state. It is the last one of the stack.
	token.Reader

	stack  []*state
	base   *state            // The state before the first command.
	depth  int               // The number of texts that use this one.
	cost   *int              // The cost of all texts up to now. Refer to [maxExpansion].
	macros map[string]string // The named groups of the text.

	before  string // The text from the start of the current command.
	matrix  Affine // The change of the coordinates from the current command.
	origin  Affine // The coordinates that the matrix changes.
	classes int    // The number of class commands.
	defs    int    // The number of open groups with definitions.
	symbols int
	stops   []gradient.Stop
	drawn   int     // The largest number of points up to now that have a paint method. Refer to [shape].
	textAt  Point   // The position of the last text.
	cursor  float64 // The length of the last texts with the same position.
}

// run does the commands of a text.
//
// Parameters:
//   - c: the image that changes.
//   - text: the commands.
//   - cost, depth: refer to [interpreter].
func (g *state) run(c *canvas, text string, cost *int, depth int) error {
	if depth >= maxDepth {
		return ErrNested
	}
	first := *g
	i := &interpreter{canvas: c, state: &first, Reader: token.Reader{Rest: text}, stack: []*state{&first}, base: g, depth: depth, cost: cost, macros: findMacros(text)}
	for {
		i.Space()
		i.before = i.Rest
		keyword := i.Next()
		if keyword == "" {
			break
		}
		if keyword[0] == '#' {
			_, i.Rest, _ = strings.Cut(i.Rest, "\n")
			continue
		}
		if err := i.command(strings.ToLower(keyword)); err != nil {
			return fmt.Errorf("%s: %w", keyword, err)
		}
	}
	return nil
}

// command does one command.
//
// Parameters:
//   - keyword: the name of the command in lowercase letters.
func (i *interpreter) command(keyword string) error {
	i.origin, i.matrix = i.Affine, Identity
	parse, isShape := shapes[keyword]
	if !isShape {
		change := changes[keyword]
		if change == nil {
			return ErrSyntax
		}
		if err := change(i); err != nil {
			return err
		}
	}
	if !i.matrix.isIdentity() {
		i.Affine = i.origin.Times(i.matrix)
	}
	if !isShape {
		if i.Rest == "" && len(i.stops) > 1 {
			return i.gradient()
		}
		return nil
	}
	return parse(i)
}

// colorOf reads the name of a color.
func (i *interpreter) colorOf() (colors.Spec, error) { return colors.Parse(i.Next()) }

// amount reads a number that must be there.
func (i *interpreter) amount() (float64, error) {
	v, ok := i.Number()
	if !ok {
		return 0, ErrSyntax
	}
	return v, nil
}

// amounts reads several numbers.
func (i *interpreter) amounts(values ...*float64) error {
	for _, v := range values {
		var err error
		if *v, err = i.amount(); err != nil {
			return err
		}
	}
	return nil
}

// fraction reads a number from 0 to 1, or a percentage.
func (i *interpreter) fraction() (float64, error) {
	word := token.Reader{Rest: i.Next()}
	factor := 1.0
	if strings.Contains(word.Rest, "%") {
		factor = 0.01
	}
	v, ok := word.Number()
	if !ok {
		return 0, ErrSyntax
	}
	return max(0, min(1, factor*v)), nil
}

// push adds a state to the stack.
func (i *interpreter) push() error {
	next := *i.state
	if len(i.stack) >= maxDepth {
		return ErrNested
	}
	i.stack = append(i.stack, &next)
	i.state = &next
	return nil
}

// pop removes the last state from the stack.
func (i *interpreter) pop() error {
	n := len(i.stack)
	if n < 2 {
		return ErrSyntax
	}
	if i.clipName != "" && !i.svg && !strings.EqualFold(i.clipName, i.stack[n-2].clipName) {
		i.setClip(nil)
	}
	i.stack, i.state = i.stack[:n-1], i.stack[n-2]
	return nil
}

// skipTo returns the text up to the end of a group, and goes after the end.
//
// Parameters:
//   - group: the name of the group.
func (i *interpreter) skipTo(group string) (string, error) {
	text := i.Rest
	for {
		start := i.Rest
		word := i.Next()
		if word == "" && i.Rest == "" {
			return "", ErrSyntax
		}
		if strings.EqualFold(word, "pop") && strings.EqualFold(i.Peek(), group) {
			i.Next()
			return strings.TrimRight(text[:len(text)-len(start)], token.Spaces), nil
		}
	}
}

// findMacros returns the groups that have a name in quotation marks, such as `push graphic-context "wheel"`.
func findMacros(text string) map[string]string {
	macros := map[string]string{}
	for t := (token.Reader{Rest: text}); ; {
		word := t.Next()
		if word == "" && t.Rest == "" {
			return macros
		}
		if !strings.EqualFold(word, "push") {
			continue
		}
		t.Next()
		if !strings.HasPrefix(t.Rest, `"`) {
			continue
		}
		name, body := t.Next(), t.Rest
		level := 1
		for p := t; level < maxDepth; {
			before := p.Rest
			if word = p.Next(); word == "" {
				break
			}
			if strings.EqualFold(word, "push") {
				level++
			}
			if strings.EqualFold(word, "pop") {
				if level--; level == 0 {
					if group := strings.TrimRight(body[:len(body)-len(before)], token.Spaces); group != "" {
						macros[name] = group
					}
					break
				}
			}
		}
	}
}

// charge adds the cost of a new image to the total.
//
// Parameters:
//   - width, height: the size of the image.
func (i *interpreter) charge(width, height int) error {
	cost := layerCost * max(1, math.Ceil(float64(width)*float64(height)/layerArea))
	if float64(*i.cost)+cost > maxExpansion {
		return ErrLimit
	}
	*i.cost += int(cost)
	return nil
}

// stencil draws a clip or a mask, and returns one number for each pixel. The number is 0 where the commands draw something, and
// [raster.Max] at the other positions.
//
// Parameters:
//   - text: the commands.
//   - clip: refer to state.inClip.
func (i *interpreter) stencil(text string, clip bool) ([]float32, error) {
	if err := i.charge(i.Width(), i.Height()); err != nil {
		return nil, err
	}
	layer, err := newLayer(i.Width(), i.Height())
	if err != nil {
		return nil, err
	}
	g := *i.state
	g.fill.color, g.stroke.color, g.StrokeWidth = newTint(raster.White), tint{}, 0
	if clip {
		g.clipName, g.inClip = "", true
	}
	if err := g.run(layer, text, i.cost, i.depth+2); err != nil {
		return nil, err
	}
	return layer.toMask(), nil
}

// applyClip draws the clip of the state again with the current coordinates, and applies it to the image.
func (i *interpreter) applyClip() error {
	clip, err := i.stencil(i.macros[i.clipName], true)
	if err == nil {
		i.setClip(clip)
	}
	return err
}

// tile draws the pattern or the gradient with a name.
//
// Parameters:
//   - name: the name.
//   - ink: the ink that gets the pattern.
func (i *interpreter) tile(name string, ink *ink) error {
	d := i.definitions[name]
	if ink.setPattern(nil); d.width <= 0 || d.height <= 0 {
		return nil
	}
	if area := float64(d.width) * float64(d.height); area > max(float64(i.Width())*float64(i.Height()), maxCanvas) {
		return ErrLimit
	}
	if err := i.charge(d.width, d.height); err != nil {
		return err
	}
	layer, err := newLayer(d.width, d.height)
	if err != nil {
		return err
	}
	g := *i.base
	g.fill.setPattern(nil)
	g.stroke.setPattern(nil)
	if d.gradient != "" {
		g.radial = strings.EqualFold(d.gradient, "radial")
	}
	// The C program ignores an error in a pattern, and uses the part that is complete.
	_ = g.run(layer, d.commands, i.cost, i.depth+2)
	ink.setPattern(layer.Image)
	return nil
}

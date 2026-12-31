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

package draw

import (
	"slices"

	"github.com/avsuite-go/picturemagic/media/internal/postscript"
	"github.com/avsuite-go/picturemagic/media/internal/shape"
	"github.com/avsuite-go/picturemagic/media/internal/typeface"
)

// letter is a letter that a program shows.
type letter struct {
	font   *postscript.Dict // The font that has its shape. It is a part of the current font if that is a composite font.
	matrix shape.Matrix     // The matrix for the shape, without the current one.
	code   int
	name   postscript.Name // The name, or "" if the font has only numbers.
	width  shape.Point     // The operator "setcharwidth" sets it, for a letter that is a procedure.
	known  bool            // The width is known.
}

// mode is what the painter does with the shapes of letters.
type mode int

const (
	paintLetters   mode = iota
	measureLetters      // Only the widths are necessary.
	traceLetters        // The shapes become a part of the current path.
)

// encodingName returns the name of a letter in a font.
//
// Parameters:
//   - font: the font.
//   - code: the number of the letter.
func encodingName(font *postscript.Dict, code int) postscript.Name {
	o, _ := font.Get("Encoding")
	list, _ := o.Value.(postscript.Array)
	if code >= len(list) {
		return ".notdef"
	}
	name, _ := list[code].Value.(postscript.Name)
	return name
}

// fontMatrix returns the matrix of a font.
func fontMatrix(font *postscript.Dict) (shape.Matrix, error) {
	list, err := numbersOf(font, "FontMatrix", 6)
	if err != nil {
		return shape.Identity, postscript.ErrInvalidFont
	}
	return shape.Matrix(list), nil
}

// letters divides a text into its letters.
//
// Parameters:
//   - font: the font.
//   - text: the text.
//   - outer: the matrix of the composite font that contains the font.
//   - depth: the number of composite fonts that contain the font.
func (p *painter) letters(font *postscript.Dict, text []byte, outer shape.Matrix, depth int) ([]letter, error) {
	m, err := fontMatrix(font)
	if err != nil {
		return nil, err
	}
	kind := font.Integer("FontType", 1)
	if kind == 0 {
		if depth > 4 {
			return nil, postscript.ErrInvalidFont
		}
		return p.compositeLetters(font, text, m.Then(outer), depth)
	}
	m = m.Then(outer)
	list := make([]letter, len(text))
	for i, c := range text {
		list[i] = letter{font: font, matrix: m, code: int(c), name: encodingName(font, int(c))}
	}
	return list, nil
}

// compositeLetters divides a text for a font that consists of other fonts.
//
// Parameters: refer to [painter.letters].
func (p *painter) compositeLetters(font *postscript.Dict, text []byte, m shape.Matrix, depth int) ([]letter, error) {
	o, _ := font.Get("FDepVector")
	fonts, ok := o.Value.(postscript.Array)
	if !ok {
		return nil, postscript.ErrInvalidFont
	}
	o, _ = font.Get("Encoding")
	encoding, _ := o.Value.(postscript.Array)
	var list []letter
	// add adds a part of the text, which has its own font.
	add := func(index int, part []byte) error {
		if index < len(encoding) {
			index, _ = encoding[index].Value.(int)
		}
		if index < 0 || index >= len(fonts) {
			return postscript.ErrRangeCheck
		}
		inner, ok := fonts[index].Value.(*postscript.Dict)
		if !ok {
			return postscript.ErrInvalidFont
		}
		letters, err := p.letters(inner, part, m, depth+1)
		list = append(list, letters...)
		return err
	}
	kind := font.Integer("FMapType", 2)
	switch kind {
	case 9:
		return p.mappedLetters(font, fonts, text, m)
	case 3: // The bytes after the escape character select the font for the text after them.
		escape := byte(font.Integer("EscChar", 255))
		index := 0
		for len(text) > 0 {
			if text[0] == escape && len(text) > 1 {
				index, text = int(text[1]), text[2:]
				continue
			}
			end := slices.Index(text[1:], escape) + 1
			if end == 0 {
				end = len(text)
			}
			if err := add(index, text[:end]); err != nil {
				return nil, err
			}
			text = text[end:]
		}
		return list, nil
	case 4:
		for _, c := range text {
			if err := add(int(c>>7), []byte{c & 127}); err != nil {
				return nil, err
			}
		}
		return list, nil
	case 6:
		o, _ := font.Get("SubsVector")
		ranges, _ := o.Value.(postscript.String)
		if len(ranges) == 0 || ranges[0] > 1 {
			return nil, postscript.ErrInvalidFont
		}
		size := int(ranges[0]) + 1
		for ; len(text) >= size; text = text[size:] {
			index, code := 0, bigEndian(text[:size])
			for rest := ranges[1:]; len(rest) >= size && code >= bigEndian(rest[:size]); rest = rest[size:] {
				code -= bigEndian(rest[:size])
				index++
			}
			if err := add(index, []byte{byte(code)}); err != nil {
				return nil, err
			}
		}
		return list, nil
	case 2, 5:
		for ; len(text) >= 2; text = text[2:] {
			index, code := int(text[0]), text[1]
			if kind == 5 {
				index, code = index<<1|int(code>>7), code&127
			}
			if err := add(index, []byte{code}); err != nil {
				return nil, err
			}
		}
		return list, nil
	}
	return nil, postscript.ErrInvalidFont
}

// bigEndian returns the number in some bytes. The first byte has the largest effect.
func bigEndian(b []byte) int {
	v := 0
	for _, c := range b {
		v = v<<8 | int(c)
	}
	return v
}

// text shows a text.
//
// Parameters:
//   - text: the text.
//   - do: what the painter does with the shapes.
//   - extra: returns a distance after each letter, or is nil. The program gives it in the coordinates of the user. If the second result
//     is true, the distance replaces the width of the letter.
//   - after: does more work between two letters, or is nil.
func (p *painter) text(text []byte, do mode, extra func(i int, l *letter) (shape.Point, bool), after func(l, next *letter) error) error {
	if p.font == nil {
		return postscript.ErrInvalidFont
	}
	if !p.path.Open {
		return postscript.ErrNoCurrentPoint
	}
	list, err := p.letters(p.font, text, shape.Identity, 0)
	if err != nil {
		return err
	}
	for i := range list {
		l := &list[i]
		if err := p.show(l, do); err != nil {
			return err
		}
		step := l.matrix.Then(p.matrix).Distance(l.width)
		if extra != nil {
			more, replaces := extra(i, l)
			more = p.matrix.Distance(more)
			if replaces {
				step = shape.Point{}
			}
			step = shape.Pt(step.X+more.X, step.Y+more.Y)
		}
		p.path.Move(shape.Pt(p.path.Current.X+step.X, p.path.Current.Y+step.Y))
		if after != nil && i+1 < len(list) {
			if err := after(l, &list[i+1]); err != nil {
				return err
			}
		}
	}
	return nil
}

// show shows a letter at the current point, and finds its width.
//
// Parameters:
//   - l: the letter.
//   - do: what the painter does with the shape.
func (p *painter) show(l *letter, do mode) error {
	origin := p.path.Current
	m := l.matrix.Then(p.matrix.At(origin))
	switch l.font.Integer("FontType", 1) {
	case 3, 10:
		return p.showProcedure(l, m, do)
	}
	s, err := p.shapeOf(l)
	if err != nil || s == nil {
		return err
	}
	if !l.known {
		l.width = shape.Point{X: s.Width}
	}
	if len(s.Path.Segments) == 0 || do == measureLetters {
		return nil
	}
	if err := p.in.Use(len(s.Path.Segments)); err != nil {
		return err
	}
	if do == traceLetters {
		p.path.Add(&s.Path, m)
		p.path.Current = origin
		return nil
	}
	var outline shape.Path
	outline.Add(&s.Path, m)
	if l.font.Integer("PaintType", 0) != 2 {
		return p.fill(&outline, false)
	}
	before := p.state
	o, _ := l.font.Get("StrokeWidth")
	p.Width, _ = o.Number()
	p.Dash = nil
	err = p.stroke(&outline, m)
	p.state = before
	return err
}

// hasNumbers returns true if the letters of a font have only numbers and no names.
func hasNumbers(font *postscript.Dict) bool {
	kind := font.Integer("FontType", 1)
	return 9 <= kind && kind <= 11
}

// shapeOf returns the shape of a letter, and sets its width if the font has a special one. The result is nil for a letter that the font
// does not have.
func (p *painter) shapeOf(l *letter) (*typeface.Glyph, error) {
	if hasNumbers(l.font) {
		return p.numberedShape(l)
	}
	f, err := p.face(l.font)
	if err != nil {
		return nil, err
	}
	index, found := f.names[l.name]
	if !found {
		if index, found = f.names[".notdef"]; !found {
			return nil, nil
		}
	}
	s := f.Shape(index)
	if width, found := f.widths[l.name]; found {
		l.width, l.known = shape.Point{X: width}, true
	}
	if o, found := l.font.Get("Metrics"); found {
		if metrics, ok := o.Value.(*postscript.Dict); ok {
			o, _ := metrics.Get(l.name)
			if v, ok := o.Number(); ok {
				l.width, l.known = shape.Point{X: v}, true
			} else if list, err := floats(o); err == nil && len(list) == 2 {
				l.width, l.known = shape.Point{X: list[1]}, true
			} else if err == nil && len(list) == 4 {
				l.width, l.known = shape.Pt(list[2], list[3]), true
			}
		}
	}
	return s, nil
}

// showProcedure shows a letter that is a procedure of the program.
//
// Parameters:
//   - l: the letter.
//   - m: the matrix for its shape.
//   - do: what the painter does with the shape.
func (p *painter) showProcedure(l *letter, m shape.Matrix, do mode) error {
	if p.depth >= maxDepth {
		return postscript.ErrLimitCheck
	}
	before, outside, n := p.state, p.letter, len(p.stack)
	p.depth++
	if do != paintLetters {
		p.hidden++
	}
	defer func() {
		p.depth--
		if do != paintLetters {
			p.hidden--
		}
		p.letter = outside
		if len(p.stack) >= n {
			p.stack = p.stack[:n]
			p.state = before
		}
	}()
	p.letter = l
	p.matrix, p.path = m, shape.Path{}
	name, operand := postscript.Name("BuildGlyph"), any(l.name)
	if l.name == "" {
		operand = l.code
	}
	build, found := l.font.Get(name)
	if !found || l.name == "" && l.font.Integer("FontType", 3) == 3 {
		if build, found = l.font.Get("BuildChar"); !found {
			return postscript.ErrInvalidFont
		}
		operand = l.code
	}
	if err := p.in.Push(l.font); err != nil {
		return err
	}
	if err := p.in.Push(operand); err != nil {
		return err
	}
	return p.in.Call(build)
}

// setLetterWidth sets the width of the letter that a procedure draws now.
//
// Parameters:
//   - width: the width.
//   - fixed: the procedure cannot select colors.
func (p *painter) setLetterWidth(width shape.Point, fixed bool) error {
	if p.letter == nil {
		return postscript.ErrUndefined
	}
	p.letter.width, p.letter.known = width, true
	p.fixed = p.fixed || fixed
	return nil
}

// spaced returns the function for the distance after the letters of the operators "ashow", "widthshow" and "awidthshow".
//
// Parameters:
//   - all: the distance after each letter.
//   - code: the number of a letter that has one more distance.
//   - one: this distance.
func spaced(all shape.Point, code int, one shape.Point) func(int, *letter) (shape.Point, bool) {
	return func(_ int, l *letter) (shape.Point, bool) {
		if l.code == code {
			return shape.Pt(all.X+one.X, all.Y+one.Y), false
		}
		return all, false
	}
}

// showPlaced shows a text with its own distance after each letter.
//
// Parameters:
//   - horizontal, vertical: the program gives a distance for this direction.
func (p *painter) showPlaced(horizontal, vertical bool) error {
	o, err := p.in.PopObject()
	if err != nil {
		return err
	}
	list, err := numberArray(o)
	if err != nil {
		return err
	}
	text, err := postscript.Pop[postscript.String](p.in)
	if err != nil {
		return err
	}
	at := 0
	next := func(wanted bool) float64 {
		if !wanted {
			return 0
		}
		if at++; at > len(list) {
			err = postscript.ErrRangeCheck
			return 0
		}
		return list[at-1]
	}
	failure := p.text(text, paintLetters, func(int, *letter) (shape.Point, bool) {
		x := next(horizontal)
		return shape.Pt(x, next(vertical)), true
	}, nil)
	if failure != nil {
		return failure
	}
	return err
}

// textOperators has the operators for fonts and text.
var textOperators = map[postscript.Name]func(*painter) error{
	"findfont": func(p *painter) error {
		if err := p.in.Push(postscript.Name("Font")); err != nil {
			return err
		}
		return p.operator("findresource")
	},
	"definefont": func(p *painter) error {
		if err := p.in.Push(postscript.Name("Font")); err != nil {
			return err
		}
		return p.operator("defineresource")
	},
	"undefinefont": func(p *painter) error {
		if err := p.in.Push(postscript.Name("Font")); err != nil {
			return err
		}
		return p.operator("undefineresource")
	},
	"composefont": composeFont,
	"makefont": func(p *painter) error {
		m, err := p.popMatrix()
		if err != nil {
			return err
		}
		return changeFont(p, m)
	},
	"scalefont": func(p *painter) error {
		size, err := p.in.PopNumber()
		if err != nil {
			return err
		}
		return changeFont(p, shape.Matrix{size, 0, 0, size})
	},
	"setfont": setFont,
	"selectfont": func(p *painter) error {
		o, err := p.in.PopObject()
		if err != nil {
			return err
		}
		m := shape.Matrix{}
		if size, ok := o.Number(); ok {
			m = shape.Matrix{size, 0, 0, size}
		} else if m, err = matrixOf(o); err != nil {
			return err
		}
		if err := p.in.Push(postscript.Name("Font")); err != nil {
			return err
		}
		if err := p.operator("findresource"); err != nil {
			return err
		}
		if err := changeFont(p, m); err != nil {
			return err
		}
		return setFont(p)
	},
	"currentfont": func(p *painter) error { return p.in.Push(p.font) },
	"rootfont":    func(p *painter) error { return p.in.Push(p.font) },
	"show":        func(p *painter) error { return p.popText(paintLetters, nil) },
	"ashow": func(p *painter) error {
		text, err := postscript.Pop[postscript.String](p.in)
		if err != nil {
			return err
		}
		var all shape.Point
		if err := p.in.PopNumbers(&all.X, &all.Y); err != nil {
			return err
		}
		return p.text(text, paintLetters, spaced(all, -1, shape.Point{}), nil)
	},
	"widthshow": func(p *painter) error {
		text, err := postscript.Pop[postscript.String](p.in)
		if err != nil {
			return err
		}
		var one shape.Point
		var code float64
		if err := p.in.PopNumbers(&one.X, &one.Y, &code); err != nil {
			return err
		}
		return p.text(text, paintLetters, spaced(shape.Point{}, int(code), one), nil)
	},
	"awidthshow": func(p *painter) error {
		text, err := postscript.Pop[postscript.String](p.in)
		if err != nil {
			return err
		}
		var one, all shape.Point
		var code float64
		if err := p.in.PopNumbers(&one.X, &one.Y, &code, &all.X, &all.Y); err != nil {
			return err
		}
		return p.text(text, paintLetters, spaced(all, int(code), one), nil)
	},
	"xshow":  func(p *painter) error { return p.showPlaced(true, false) },
	"yshow":  func(p *painter) error { return p.showPlaced(false, true) },
	"xyshow": func(p *painter) error { return p.showPlaced(true, true) },
	"kshow": func(p *painter) error {
		text, err := postscript.Pop[postscript.String](p.in)
		if err != nil {
			return err
		}
		procedure, err := p.in.PopProcedure()
		if err != nil {
			return err
		}
		return p.text(text, paintLetters, nil, func(l, next *letter) error {
			if err := p.in.Push(l.code); err != nil {
				return err
			}
			if err := p.in.Push(next.code); err != nil {
				return err
			}
			return p.in.Call(procedure)
		})
	},
	"cshow": func(p *painter) error {
		text, err := postscript.Pop[postscript.String](p.in)
		if err != nil {
			return err
		}
		procedure, err := p.in.PopProcedure()
		if err != nil {
			return err
		}
		return p.eachLetter(text, procedure)
	},
	"glyphshow": func(p *painter) error {
		o, err := p.in.PopObject()
		if err != nil {
			return err
		}
		if p.font == nil {
			return postscript.ErrInvalidFont
		}
		if !p.path.Open {
			return postscript.ErrNoCurrentPoint
		}
		m, err := fontMatrix(p.font)
		if err != nil {
			return err
		}
		l := &letter{font: p.font, matrix: m}
		switch v := o.Value.(type) {
		case postscript.Name:
			l.name = v
			for code := range 256 {
				if encodingName(p.font, code) == v {
					l.code = code
					break
				}
			}
		case int:
			l.code = v
		default:
			return postscript.ErrTypeCheck
		}
		if err := p.show(l, paintLetters); err != nil {
			return err
		}
		step := m.Then(p.matrix).Distance(l.width)
		p.path.Move(shape.Pt(p.path.Current.X+step.X, p.path.Current.Y+step.Y))
		return nil
	},
	"stringwidth": func(p *painter) error {
		text, err := postscript.Pop[postscript.String](p.in)
		if err != nil {
			return err
		}
		before := p.path
		p.path = shape.Path{Open: true}
		err = p.text(text, measureLetters, nil, nil)
		end := p.path.Current
		p.path = before
		if err != nil {
			return err
		}
		inverse, ok := p.matrix.Invert()
		if !ok {
			return postscript.ErrUndefinedResult
		}
		return p.pushPoint(inverse.Distance(end))
	},
	"charpath": func(p *painter) error {
		if _, err := postscript.Pop[bool](p.in); err != nil {
			return err
		}
		return p.popText(traceLetters, nil)
	},
	"setcharwidth": func(p *painter) error {
		var width shape.Point
		if err := p.in.PopNumbers(&width.X, &width.Y); err != nil {
			return err
		}
		return p.setLetterWidth(width, false)
	},
	"setcachedevice":  func(p *painter) error { return setCache(p, 4) },
	"setcachedevice2": func(p *painter) error { return setCache(p, 8) },
	"setcachelimit":   ignore(1),
	"setcacheparams":  func(p *painter) error { return p.operator("cleartomark") },
	"cachestatus": func(p *painter) error {
		for range 7 {
			if err := p.in.Push(0); err != nil {
				return err
			}
		}
		return nil
	},
}

// setCache is the operator "setcachedevice".
//
// Parameters:
//   - n: the number of operands after the width.
func setCache(p *painter, n int) error {
	list, err := p.popList(n + 2)
	if err != nil {
		return err
	}
	return p.setLetterWidth(shape.Pt(list[0], list[1]), true)
}

// popText takes a text from the stack and shows it.
//
// Parameters:
//   - do: what the painter does with the shapes.
//   - extra: refer to [painter.text].
func (p *painter) popText(do mode, extra func(int, *letter) (shape.Point, bool)) error {
	text, err := postscript.Pop[postscript.String](p.in)
	if err != nil {
		return err
	}
	return p.text(text, do, extra, nil)
}

// eachLetter calls a procedure for each letter of a text. The current font is then the one that has the shape of the letter.
//
// Parameters:
//   - text: the text.
//   - procedure: the procedure. It gets the number and the width of the letter.
func (p *painter) eachLetter(text []byte, procedure postscript.Object) error {
	if p.font == nil {
		return postscript.ErrInvalidFont
	}
	font := p.font
	list, err := p.letters(font, text, shape.Identity, 0)
	if err != nil {
		return err
	}
	for i := range list {
		l := &list[i]
		before := p.path
		p.path = shape.Path{Open: true}
		err := p.show(l, measureLetters)
		p.path = before
		if err != nil {
			return err
		}
		if err := p.in.Push(l.code); err != nil {
			return err
		}
		if err := p.pushPoint(l.matrix.Distance(l.width)); err != nil {
			return err
		}
		if l.font != font {
			p.font = copyDict(l.font)
			p.font.Put("FontMatrix", numberList(l.matrix[:]...))
		}
		if err := p.in.Call(procedure); err != nil {
			return err
		}
		p.font = font
	}
	return nil
}

// changeFont makes a copy of a font with a different size.
//
// Parameters:
//   - m: the matrix for the change.
func changeFont(p *painter, m shape.Matrix) error {
	d, err := postscript.Pop[*postscript.Dict](p.in)
	if err != nil {
		return err
	}
	before, err := fontMatrix(d)
	if err != nil {
		return err
	}
	if err := p.in.Use(100 * d.Len()); err != nil {
		return err
	}
	d = copyDict(d)
	m = before.Then(m)
	d.Put("FontMatrix", numberList(m[:]...))
	return p.in.Push(d)
}

// setFont is the operator "setfont".
func setFont(p *painter) error {
	d, err := postscript.Pop[*postscript.Dict](p.in)
	if err != nil {
		return err
	}
	if _, err := fontMatrix(d); err != nil {
		return err
	}
	p.font = d
	return nil
}

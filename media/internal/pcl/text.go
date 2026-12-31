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

package pcl

import (
	"math"
	"unicode/utf8"

	"github.com/avsuite-go/picturemagic/media/internal/shape"
)

// underline is the line below the current text.
type underline struct {
	from, to float64
	open     bool
}

// columnWidth returns the distance between columns.
func (p *printer) columnWidth() float64 {
	if p.column > 0 {
		return p.column
	}
	c := &p.fonts[p.shift]
	c.find(&p.library)
	return max(c.column, 0.01)
}

// codes divides a text into the codes of its letters.
//
// Parameters:
//   - reading: the value of the command "Text Parsing Method".
//   - text: the text.
func codes(reading int, text []byte) []int {
	// pair tells if a byte starts a code with two bytes.
	pair := func(byte) bool { return false }
	switch reading {
	case 83, 1008:
		list := make([]int, 0, len(text))
		for len(text) > 0 {
			r, n := utf8.DecodeRune(text)
			list, text = append(list, int(r)), text[n:]
		}
		return list
	case 2:
		pair = func(byte) bool { return true }
	case 21:
		pair = func(b byte) bool { return b >= 0x21 && b <= 0xfe }
	case 31:
		pair = func(b byte) bool { return b >= 0x81 && b <= 0x9f || b >= 0xe0 && b <= 0xfc }
	case 38:
		pair = func(b byte) bool { return b >= 0x80 && b <= 0xfe }
	}
	list := make([]int, 0, len(text))
	for i := 0; i < len(text); i++ {
		code := int(text[i])
		if pair(text[i]) && i+1 < len(text) {
			i++
			code = code<<8 | int(text[i])
		}
		list = append(list, code)
	}
	return list
}

// print prints a text at the cursor.
func (p *printer) print(text []byte) error {
	const mostLetters = 1000 // A longer text becomes many areas, so that they do not use too much memory.
	list := codes(p.reading, text)
	for len(list) > 0 {
		n := min(len(list), mostLetters)
		if err := p.printCodes(list[:n]); err != nil {
			return err
		}
		list = list[n:]
	}
	return nil
}

// printCodes prints letters at the cursor.
func (p *printer) printCodes(list []int) error {
	c := &p.fonts[p.shift]
	font, column := c.find(&p.library), p.columnWidth()
	proportional := c.proportional
	if f, ok := font.(*sizedFont); ok {
		proportional = f.proportional
	}
	width, _, m := p.frame()
	var area shape.Path
	// flush paints the letters.
	flush := func() error {
		i, visible := operate(p.operation, p.ink(p.pattern, false))
		if !visible {
			return nil
		}
		err := p.paint(&area, false, i)
		area = shape.Path{}
		return err
	}
	for _, code := range list {
		l, found := font.letter(code)
		advance := l.advance
		if !proportional || code == ' ' || !found {
			advance = column
		}
		limit := p.right
		if p.at.X > p.right+1e-6 {
			limit = width
		}
		if p.at.X+advance > limit+1e-3 {
			if !p.wrap {
				p.at.X, p.moved = min(p.at.X+advance, width), true
				continue
			}
			if err := flush(); err != nil {
				return err
			}
			p.at.X = p.left
			if err := p.feed(p.row); err != nil {
				return err
			}
		}
		if found && len(l.path.Segments) > 0 {
			area.Add(l.path, l.matrix.At(p.at).Then(m))
			if len(area.Segments) > 1<<16 {
				if err := flush(); err != nil {
					return err
				}
			}
		}
		if p.underline > 0 {
			if !p.under.open {
				p.under = underline{p.at.X, p.at.X, true}
			}
			p.under.from, p.under.to = min(p.under.from, p.at.X), max(p.under.to, p.at.X+advance)
		}
		p.at.X, p.last, p.moved = p.at.X+advance, advance, true
	}
	return flush()
}

// endUnderline paints the line below the current text.
func (p *printer) endUnderline() error {
	const distance, thickness = 5 * points / 300.0, 3 * points / 300.0
	l := p.under
	p.under = underline{}
	if !l.open {
		return nil
	}
	_, _, m := p.frame()
	var area shape.Path
	area.Rectangle(m, l.from, p.at.Y+distance, l.to-l.from, thickness)
	i, visible := operate(p.operation, p.ink(p.pattern, false))
	if !visible {
		return nil
	}
	return p.paint(&area, false, i)
}

// changeFont returns a command that changes a property of a font.
//
// Parameters:
//   - index: selects the primary or the secondary font.
//   - set: changes the property.
func changeFont(index int, set func(s *fontSpec, value float64)) func(p *printer, c command) error {
	return func(p *printer, c command) error {
		p.fonts[index].change(func(s *fontSpec) { set(s, c.value) })
		if index == p.shift {
			p.column = 0
		}
		return nil
	}
}

// selectFont returns a command that selects a font of the document.
//
// Parameters:
//   - index: selects the primary or the secondary font.
func selectFont(index int) func(p *printer, c command) error {
	return func(p *printer, c command) error {
		f := p.library.soft[c.integer()]
		if f == nil {
			return nil
		}
		choice := &p.fonts[index]
		pitch, height := choice.pitch, choice.height
		choice.change(func(s *fontSpec) {
			*s = f.fontSpec
			if f.outline != nil { // The outlines have no size.
				s.pitch, s.height = pitch, height
			}
		})
		choice.id, choice.byID = c.integer(), true
		if index == p.shift {
			p.column = 0
		}
		return nil
	}
}

// textCommands has the commands for texts and fonts.
var textCommands = map[string]func(p *printer, c command) error{
	"&dD": func(p *printer, c command) error { p.underline = c.integer() + 1; return nil },
	"&d@": func(p *printer, _ command) error { p.underline = 0; return p.endUnderline() },
	"&tP": func(p *printer, c command) error { p.reading = c.integer(); return nil },
	"&pX": func(p *printer, c command) error { return p.print(c.data) },
	"&kS": func(p *printer, c command) error {
		pitches := map[int]float64{0: 10, 2: 16.67, 4: 12}
		if pitch := pitches[c.integer()]; pitch != 0 {
			for i := range p.fonts {
				p.fonts[i].change(func(s *fontSpec) { s.pitch = pitch })
			}
			p.column = 0
		}
		return nil
	},
	"*cD": func(p *printer, c command) error { p.library.id = c.integer(); return nil },
	"*cE": func(p *printer, c command) error { p.library.code = c.integer(); return nil },
	"*cF": func(p *printer, c command) error {
		l := &p.library
		f := l.soft[l.id]
		l.version++
		switch c.integer() {
		case 0:
			clear(l.soft)
		case 1:
			l.removeTemporary()
		case 2:
			delete(l.soft, l.id)
		case 3:
			if f != nil {
				delete(f.letters, l.code)
			}
		case 4, 5:
			if f != nil {
				f.permanent = c.integer() == 5
			}
		}
		return nil
	},
	")sW": func(p *printer, c command) error {
		if f := readFont(c.data, p.spend); f != nil {
			p.library.soft[p.library.id] = f
			p.library.version++
		}
		return nil
	},
	"(sW": func(p *printer, c command) error {
		if f := p.library.soft[p.library.id]; f != nil {
			f.addLetter(p.library.code, c.data)
			p.library.version++
		}
		return nil
	},
}

// fontCommands returns the commands that select fonts. The commands for the primary font start with "(" and the others with ")".
func fontCommands() map[string]func(p *printer, c command) error {
	list := map[string]func(p *printer, c command) error{}
	for index, first := range []string{"(", ")"} {
		properties := map[string]func(s *fontSpec, v float64){
			"sP": func(s *fontSpec, v float64) { s.proportional = v == 1 },
			"sH": func(s *fontSpec, v float64) { s.pitch = math.Abs(v) },
			"sV": func(s *fontSpec, v float64) { s.height = math.Abs(v) },
			"sS": func(s *fontSpec, v float64) { s.style = int(math.Abs(v)) },
			"sB": func(s *fontSpec, v float64) { s.weight = int(v) },
			"sT": func(s *fontSpec, v float64) { s.typeface = int(math.Abs(v)) },
		}
		for last := byte('A'); last <= 'Z'; last++ {
			if last != 'X' && last != 'W' {
				properties[string(last)] = func(s *fontSpec, v float64) { s.set = setNumber(int(math.Abs(v)), last) }
			}
		}
		for name, set := range properties {
			list[first+name] = changeFont(index, set)
		}
		list[first+"X"] = selectFont(index)
		list[first+"@"] = func(p *printer, c command) error { // The usual font.
			p.fonts[index].change(func(s *fontSpec) {
				if c.value == 3 {
					*s = usualFont
				} else {
					s.set = setRoman8
				}
			})
			p.column = 0
			return nil
		}
	}
	return list
}

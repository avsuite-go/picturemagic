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
	"strconv"

	"github.com/avsuite-go/picturemagic/media/internal/shape"
)

// maxCalls is the largest number of macros that contain each other. Printers permit only two.
const maxCalls = 4

const escape = 0x1b

// command is a command, a text or a control character.
type command struct {
	name   string // The characters without the value, such as "&lA". It is empty for a text.
	value  float64
	signed bool   // The value has a sign. Then many positions are relative.
	data   []byte // The data that follows the command, or the text.
}

// scanner divides a document into commands.
type scanner struct {
	data   []byte
	prefix string // The first characters of the last command, if the next command uses them too.
}

// next returns the next command. The second result is false at the end of the document.
func (s *scanner) next() (c command, ok bool) {
	for len(s.data) > 0 {
		if s.prefix != "" {
			return s.parameter(), true
		}
		if s.data[0] != escape {
			n := 1
			for control := isControl(s.data[0]); !control && n < len(s.data) && s.data[n] != escape && !isControl(s.data[n]); {
				n++
			}
			c.data, s.data = s.data[:n], s.data[n:]
			return c, true
		}
		if len(s.data) < 2 {
			s.data = nil
			return c, false
		}
		first := s.data[1]
		s.data = s.data[2:]
		switch {
		case first >= '0' && first <= '~': // A command with only one character.
			c.name = string(first)
			return c, true
		case first >= '!' && first <= '/':
			s.prefix = string(first)
			if len(s.data) > 0 && s.data[0] >= '`' && s.data[0] <= '~' {
				s.prefix += string(s.data[0])
				s.data = s.data[1:]
			}
		}
	}
	return c, false
}

// isControl returns true for the characters that move the cursor or change the font.
func isControl(b byte) bool { return b >= '\b' && b <= 0x0f && b != '\v' }

// parameter reads the value and the last character of a command. A small last character tells that one more command with the same first
// characters follows.
func (s *scanner) parameter() (c command) {
	n := 0
	for n < len(s.data) && (s.data[n] >= '0' && s.data[n] <= '9' || s.data[n] == '.' || s.data[n] == '+' || s.data[n] == '-' || s.data[n] == ' ') {
		n++
	}
	text := string(s.data[:n])
	c.signed = n > 0 && (text[0] == '+' || text[0] == '-')
	c.value, _ = strconv.ParseFloat(text, 64)
	c.value = min(max(c.value, -1e6), 1e6)
	c.name = s.prefix
	if s.data = s.data[n:]; len(s.data) == 0 {
		return c
	}
	last := s.data[0]
	if last < '@' || last > '~' { // The command is not correct. The character starts something else.
		s.prefix = ""
		return c
	}
	s.data = s.data[1:]
	if last >= '`' {
		last -= 'a' - 'A'
	} else {
		s.prefix = ""
	}
	c.name += string(last)
	if last == 'W' || c.name == "*bV" || c.name == "&pX" {
		size := min(max(int(c.value), 0), len(s.data))
		c.data, s.data = s.data[:size], s.data[size:]
	}
	return c
}

// macro is a list of commands that a document can execute many times.
type macro struct {
	data      []byte
	permanent bool
}

// environment has the settings that a macro can change only for itself.
type environment struct {
	layout
	fonts     [2]fontChoice // The primary and the secondary font.
	shift     int           // Selects one of the fonts.
	underline int           // The value of the command that starts to underline, plus 1.
	reading   int           // Tells how the bytes of a text make characters.
	drawing
	raster rasterSettings
}

// printer executes PCL 5 commands.
type printer struct {
	*sheet
	environment
	at      shape.Point // The position of the cursor.
	moved   bool        // The document moved the cursor on this page.
	saved   []shape.Point
	last    float64 // The width of the last letter.
	under   underline
	picture *rasterPicture // The current picture, or nil.
	macros  map[int]*macro
	macro   int
	overlay int // The macro for each page, or a negative number.
	calls   int
	library fontLibrary
	stored  map[int]*tile // The patterns of the document.
	plotter *plotter
}

// newPrinter makes a printer that draws on a sheet.
func newPrinter(s *sheet) *printer {
	p := &printer{sheet: s, macros: map[int]*macro{}, overlay: -1, library: newFontLibrary(), stored: map[int]*tile{}}
	p.plotter = newPlotter(p)
	return p
}

// job executes a document.
func (p *printer) job(data []byte) error {
	p.reset()
	if err := p.run(data); err != nil {
		return err
	}
	return p.ejectMarked()
}

// reset sets all settings to their first values. It does not end the page.
func (p *printer) reset() {
	p.environment = newEnvironment()
	p.width, p.height = 8.5*points, 11*points
	p.saved, p.overlay = nil, -1
	p.startPage()
	p.home()
	for id, m := range p.macros {
		if !m.permanent {
			delete(p.macros, id)
		}
	}
	p.library.removeTemporary()
	for id, t := range p.stored {
		if !t.permanent {
			delete(p.stored, id)
		}
	}
	p.plotter.reset()
}

// newEnvironment returns the settings at the start of a document.
func newEnvironment() environment {
	return environment{layout: newLayout(), fonts: [2]fontChoice{{fontSpec: usualFont}, {fontSpec: usualFont}}, drawing: newDrawing(),
		raster: newRasterSettings()}
}

// run executes commands.
func (p *printer) run(data []byte) error {
	s := &scanner{data: data}
	for {
		c, ok := s.next()
		if !ok {
			return p.endPicture()
		}
		if err := p.execute(c, s); err != nil {
			return err
		}
		if err := p.use(0); err != nil {
			return err
		}
	}
}

// execute executes one command.
//
// Parameters:
//   - c: the command.
//   - s: the scanner, for the commands that need the next part of the document.
func (p *printer) execute(c command, s *scanner) error {
	if c.name == "" {
		if err := p.endPicture(); err != nil {
			return err
		}
		if isControl(c.data[0]) {
			return p.control(c.data[0])
		}
		return p.print(c.data)
	}
	if run, found := rasterCommands[c.name]; found { // Only these commands do not end a picture.
		return run(p, c)
	}
	if err := p.endPicture(); err != nil {
		return err
	}
	switch c.name {
	case "E":
		if err := p.ejectMarked(); err != nil {
			return err
		}
		p.reset()
		return nil
	case "&fX":
		return p.macroControl(int(c.value), s)
	case "%B":
		n := 0
		for n < len(s.data) && s.data[n] != escape {
			n++
		}
		program := s.data[:n]
		s.data = s.data[n:]
		return p.plotter.enter(int(c.value), program)
	case "%A":
		p.plotter.leave(int(c.value))
		return nil
	}
	if run, found := printerCommands[c.name]; found {
		return run(p, c)
	}
	return nil
}

// macroControl is the command that records, executes and deletes macros.
//
// Parameters:
//   - action: the action.
//   - s: the scanner, for the commands of a new macro.
func (p *printer) macroControl(action int, s *scanner) error {
	const (
		start = iota
		_
		executeMacro
		callMacro
		startOverlay
		stopOverlay
		deleteAll
		deleteTemporary
		deleteOne
		makeTemporary
		makePermanent
	)
	m := p.macros[p.macro]
	switch action {
	case start:
		var data []byte
		if s.prefix != "" { // The next command does not have its first characters.
			data = append([]byte{escape}, s.prefix...)
		}
		first := s.data
		for end := len(first); ; end = len(s.data) {
			c, ok := s.next()
			if !ok || c.name == "&fX" && c.value == 1 {
				p.macros[p.macro] = &macro{data: append(data, first[:len(first)-end]...)}
				return nil
			}
		}
	case executeMacro, callMacro:
		if m == nil || p.calls >= maxCalls {
			return nil
		}
		if err := p.spend(len(m.data) + 1); err != nil {
			return err
		}
		p.calls++
		defer func() { p.calls-- }()
		before := p.environment
		err := p.run(m.data)
		if action == callMacro {
			p.environment = before
		}
		return err
	case startOverlay:
		p.overlay = p.macro
	case stopOverlay:
		p.overlay = -1
	case deleteAll:
		clear(p.macros)
	case deleteTemporary:
		for id, m := range p.macros {
			if !m.permanent {
				delete(p.macros, id)
			}
		}
	case deleteOne:
		delete(p.macros, p.macro)
	case makeTemporary, makePermanent:
		if m != nil {
			m.permanent = action == makePermanent
		}
	}
	return nil
}

// finishPage ends the page. If the document has a macro for each page, the function executes it first.
func (p *printer) finishPage() error {
	if err := p.endPicture(); err != nil {
		return err
	}
	if err := p.endUnderline(); err != nil {
		return err
	}
	if m := p.macros[p.overlay]; m != nil && p.calls == 0 {
		if err := p.spend(len(m.data) + 1); err != nil {
			return err
		}
		before, at, moved := p.environment, p.at, p.moved
		p.environment = newEnvironment()
		p.paper, p.orientation = before.paper, before.orientation
		p.startPage()
		p.home()
		p.calls++
		err := p.run(m.data)
		p.calls--
		p.environment, p.at, p.moved = before, at, moved
		if err != nil {
			return err
		}
	}
	if err := p.eject(); err != nil {
		return err
	}
	p.moved = false
	return nil
}

// ejectMarked ends the page if something is on it.
func (p *printer) ejectMarked() error {
	if err := p.endPicture(); err != nil {
		return err
	}
	if err := p.endUnderline(); err != nil {
		return err
	}
	if !p.Marked {
		return nil
	}
	return p.finishPage()
}

// integer returns a value that is not negative, for the commands with numbers of objects.
func (c command) integer() int { return max(int(math.Abs(c.value)), 0) }

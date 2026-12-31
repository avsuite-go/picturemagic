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

	"github.com/avsuite-go/picturemagic/media/internal/shape"
	"github.com/avsuite-go/picturemagic/media/internal/typeface"
)

// fontSpec has the properties of a font that a document asks for.
type fontSpec struct {
	set          int
	proportional bool
	pitch        float64 // The number of letters in an inch, if all letters have the same width.
	height       float64 // The size in points.
	style        int
	weight       int
	typeface     int
}

// usualFont is the font at the start of a document.
var usualFont = fontSpec{set: setRoman8, pitch: 10, height: 12, typeface: familyCourier}

// These are the families of the fonts in a printer. A document can add the number of the manufacturer to them.
const (
	familyLinePrinter  = 0
	familyCourier      = 3
	familyHelvetica    = 4
	familyLetterGothic = 6
	familyOmega        = 17
	familyCoronet      = 20
	familyAvantGarde   = 31
	familyDingbats     = 45
	familyUnivers      = 52
	familyAntiqueOlive = 72
	familyMarigold     = 201
	familyArial        = 218
	familyAlbertus     = 266
	familySymbol       = 302
	familyWingdings    = 2730
	familyMask         = 0xfff
)

// letter is the shape of a letter with its size.
type letter struct {
	path    *shape.Path
	matrix  shape.Matrix // Changes the shape to points. The origin is the position of the cursor. The vertical positions increase to the bottom.
	advance float64      // The distance to the next letter in points.
}

// typeset is a font with its size.
type typeset interface {
	// letter returns the shape for a code. The second result is false if the font does not have it.
	letter(code int) (letter, bool)
}

// fontChoice is a font that the document selected.
type fontChoice struct {
	fontSpec
	id      int // The number of a font of the document, if byID is true.
	byID    bool
	found   typeset // It is nil if the document changed the properties.
	column  float64 // The usual distance between columns.
	version int     // The state of the library when the function searched for the font.
}

// fontLibrary has the fonts of the printer and those of the document.
type fontLibrary struct {
	faces   map[[2]int]*typeface.Face
	soft    map[int]*softFont
	id      int // The number of the font for the next commands.
	code    int // The code of the letter for the next commands.
	version int // It changes when the document adds or deletes a font.
}

// newFontLibrary makes a library without fonts of the document.
func newFontLibrary() fontLibrary {
	return fontLibrary{faces: map[[2]int]*typeface.Face{}, soft: map[int]*softFont{}}
}

// removeTemporary deletes the fonts that exist only until the end of a job.
func (l *fontLibrary) removeTemporary() {
	for id, f := range l.soft {
		if !f.permanent {
			delete(l.soft, id)
		}
	}
	l.version++
}

// face opens a font of the printer.
//
// Parameters:
//   - family: the family.
//   - style: the sum of [typeface.Bold] and [typeface.Italic].
func (l *fontLibrary) face(family typeface.Family, style int) *typeface.Face {
	key := [2]int{int(family), style}
	if f := l.faces[key]; f != nil {
		return f
	}
	f, err := typeface.Open(typeface.Files(family)[style], 0, 1)
	if err != nil {
		panic(err) // The program is not complete.
	}
	l.faces[key] = f
	return f
}

// resident is a font of the printer with a size.
type resident struct {
	face          *typeface.Face
	set           int
	width, height float64
}

// letter is the function of [typeset].
func (f *resident) letter(code int) (letter, bool) {
	r := runeOf(f.set, code)
	if r == 0 {
		return letter{}, false
	}
	index := f.face.Font.GlyphIndex(uint32(r))
	if index == 0 {
		return letter{}, false
	}
	s := f.face.Shape(index)
	return letter{&s.Path, shape.Matrix{f.width, 0, 0, -f.height, 0, 0}, s.Width * f.width}, true
}

// resident selects the font of the printer that is most similar to the wanted one.
func (l *fontLibrary) resident(s fontSpec) *resident {
	style := 0
	if s.weight >= 2 {
		style |= typeface.Bold
	}
	if s.style&3 != 0 {
		style |= typeface.Italic
	}
	family, kind := typeface.Serif, s.typeface&familyMask
	switch kind {
	case familyHelvetica, familyOmega, familyAvantGarde, familyUnivers, familyAntiqueOlive, familyArial, familyAlbertus:
		family = typeface.Sans
	case familyCoronet, familyMarigold:
		style |= typeface.Italic
	case familySymbol, familyWingdings, familyDingbats:
		family = typeface.Symbols
	}
	set := s.set
	if set == setSymbol || set == setWingdings {
		family = typeface.Symbols
	}
	if family == typeface.Symbols || s.proportional {
		size := s.height
		switch kind { // Documents often use a usual symbol set for these fonts.
		case familySymbol:
			set = setSymbol
		case familyWingdings:
			set = setWingdings
		}
		f := &resident{l.face(family, style), set, size, size}
		if s.style>>2&7 == 1 {
			const condensed = 0.82
			f.width *= condensed
		}
		return f
	}
	const courier, gothic = 0.6, 0.5 // The widths of the letters for the size 1.
	width := points / s.pitch / courier
	f := &resident{l.face(typeface.Mono, style), set, width, width}
	switch kind {
	case familyLetterGothic:
		f.height = points / s.pitch / gothic
	case familyLinePrinter:
		f.height = s.height
	}
	return f
}

// score tells how similar a font of the document is to the wanted one. The first properties are more important than all others together.
//
// Parameters:
//   - s: the wanted font.
//   - f: the font of the document, or nil for the fonts of the printer.
func score(s fontSpec, f *softFont) int {
	const bestResident = 0b1111110
	if f == nil {
		return bestResident
	}
	value := 0
	near := func(a, b, limit float64) bool { return math.Abs(a-b) <= limit }
	for _, same := range []bool{
		f.set == s.set,
		f.proportional == s.proportional,
		f.outline != nil || s.proportional || near(f.pitch, s.pitch, 0.1),
		f.outline != nil || near(f.height, s.height, 0.3),
		f.style == s.style,
		f.weight == s.weight,
		f.typeface == s.typeface,
	} {
		value <<= 1
		if same {
			value++
		}
	}
	return value
}

// find searches for the font.
//
// Parameters:
//   - l: the fonts.
func (c *fontChoice) find(l *fontLibrary) typeset {
	if c.found != nil && c.version == l.version {
		return c.found
	}
	c.version = l.version
	var best *softFont
	if c.byID {
		best = l.soft[c.id]
	} else {
		most, bestID := score(c.fontSpec, nil), 0
		for id, f := range l.soft {
			if n := score(c.fontSpec, f); n > most || n == most && best != nil && id < bestID {
				most, best, bestID = n, f, id
			}
		}
	}
	if best != nil {
		c.found = &sizedFont{best, best.size(c.fontSpec)}
		c.column = best.column(c.fontSpec)
	} else {
		f := l.resident(c.fontSpec)
		c.found, c.column = f, points/c.pitch
		if c.proportional {
			c.column = f.face.Shape(f.face.Font.GlyphIndex(' ')).Width * f.width
		}
	}
	return c.found
}

// change selects different properties.
//
// Parameters:
//   - set: changes the properties.
func (c *fontChoice) change(set func(s *fontSpec)) {
	c.byID, c.found = false, nil
	set(&c.fontSpec)
	c.pitch, c.height = min(max(c.pitch, 0.1), 1000), min(max(c.height, 0.25), 5000)
}

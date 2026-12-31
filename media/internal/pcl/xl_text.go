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
	"encoding/binary"
	"math"
	"strings"

	"github.com/avsuite-go/picturemagic/media/internal/shape"
)

// textState has the settings for texts.
type textState struct {
	font  typeset
	soft  *softFont // The font of the document, or nil for a font of the printer.
	size  float64   // The size of the letters in the units of the user.
	angle float64   // The angle in degrees. A positive angle turns to the left.
	scale shape.Point
	shear shape.Point
	bold  float64 // The width of an additional line around the letters, as a part of the size.
}

// newTextState returns the settings at the start of a page.
func newTextState() textState { return textState{scale: shape.Pt(1, 1)} }

// setFont is the operator "SetFont".
func (x *stream) setFont(a attributes) {
	name := string(a[attrFontName].bytes)
	t := &x.text
	t.size = a.number(attrCharSize, t.size)
	if t.soft = x.fonts[name]; t.soft != nil {
		t.font = &sizedFont{t.soft, 1}
		return
	}
	// The name has a family, and then the style in some letters.
	s := fontSpec{set: a.integer(attrSymbolSet, setRoman8), height: 1, pitch: points / 0.6}
	name = strings.TrimSpace(name)
	family, style := name, ""
	if i := strings.LastIndexByte(name, ' '); i > 0 {
		family, style = name[:i], name[i:]
	}
	has := func(text string, words ...string) bool {
		for _, word := range words {
			if strings.Contains(text, word) {
				return true
			}
		}
		return false
	}
	if has(style, "Bd", "Xb", "Blk") || has(family, "Bd") {
		s.weight = 3
	}
	if has(style, "It", "Ob") || has(family, "It", "Ob") {
		s.style = 1
	}
	if has(style, "Cd") || has(family, "Cd") {
		s.style |= 4
	}
	s.proportional = true
	switch {
	case has(family, "Courier", "LetterGothic", "LinePrinter"):
		s.proportional = false
	case has(family, "Symbol"):
		s.typeface = familySymbol
	case has(family, "Wingdings"):
		s.typeface = familyWingdings
	case has(family, "Univers", "Arial", "Helvetica", "Omega", "Olive", "Albertus", "AvantGarde"):
		s.typeface = familyUnivers
	}
	t.font = x.library.resident(s)
}

// letters returns the area of a text, and moves the cursor to its end.
//
// Parameters:
//   - a: the attributes with the text and the distances between the letters.
func (x *stream) letters(a attributes) (*shape.Path, error) {
	t := &x.text
	area := &shape.Path{}
	if t.font == nil {
		return area, nil
	}
	sin, cos := math.Sincos(-t.angle * math.Pi / 180) // The positions increase to the bottom.
	size := t.size
	if t.soft != nil && t.soft.outline == nil { // The dots have an exact size.
		size = 1
	}
	list, right, down := a[attrTextData].numbers, a[attrXSpacing].numbers, a[attrYSpacing].numbers
	for i, code := range list {
		l, found := t.font.letter(int(code))
		if found && len(l.path.Segments) > 0 {
			m := l.matrix
			if size == 1 && t.soft != nil && t.soft.outline == nil { // From points to the units of the user.
				m = m.Then(shape.Matrix{1 / x.unit.X, 0, 0, 1 / x.unit.Y, 0, 0})
			} else {
				m = m.Then(shape.Matrix{size, 0, 0, size, 0, 0})
			}
			m = m.Then(shape.Matrix{1, -t.shear.Y, -t.shear.X, 1, 0, 0}).Then(shape.Matrix{t.scale.X, 0, 0, t.scale.Y, 0, 0})
			m = m.Then(shape.Matrix{cos, sin, -sin, cos, x.cursor.X, x.cursor.Y})
			area.Add(l.path, m.Then(x.matrix))
			if err := x.spend(16 * len(l.path.Segments)); err != nil {
				return nil, err
			}
		}
		if i < len(right) || i < len(down) {
			if i < len(right) {
				x.cursor.X += right[i]
			}
			if i < len(down) {
				x.cursor.Y += down[i]
			}
			continue
		}
		step := l.advance * size * t.scale.X
		if t.soft != nil && t.soft.outline == nil {
			step = l.advance / x.unit.X
		}
		x.cursor.X += step * cos
		x.cursor.Y += step * sin
	}
	if t.bold > 0 && len(area.Segments) > 0 {
		pen := shape.Pen{Width: t.bold * t.size, Miter: 10}
		area.Add(area.Outline(x.matrix, &pen), shape.Identity)
	}
	return area, nil
}

// startFont is the operator "BeginFontHeader".
func (x *stream) startFont(a attributes) {
	x.name, x.header = string(a[attrFontName].bytes), nil
}

// endFont is the operator "EndFontHeader".
func (x *stream) endFont() {
	const start, bitmap = 8, 254
	data := x.header
	x.header = nil
	if len(data) < start {
		return
	}
	f := &softFont{letters: map[int]*stamp{}, resolution: shape.Pt(600, 600)}
	f.proportional = true
	if data[4] == bitmap {
		for part := data[start:]; len(part) >= 6; {
			size := min(int(binary.BigEndian.Uint32(part[2:])), len(part)-6)
			if string(part[:2]) == "BR" && size >= 4 {
				if x, y := binary.BigEndian.Uint16(part[6:]), binary.BigEndian.Uint16(part[8:]); x > 0 && y > 0 {
					f.resolution = shape.Pt(float64(x), float64(y))
				}
			}
			part = part[6+size:]
		}
	} else if f.outline = readSegments(data[start:], true, x.spend); f.outline == nil {
		return
	}
	x.fonts[x.name] = f
}

// addLetter is the operator "ReadChar".
//
// Parameters:
//   - code: the code of the letter.
//   - data: the header and the shape.
func (x *stream) addLetter(code int, data []byte) {
	const outline, headerSize = 1, 10
	f := x.fonts[x.name]
	if f == nil || len(data) < 6 {
		return
	}
	number := func(at int) int { return int(int16(binary.BigEndian.Uint16(data[at:]))) }
	if data[0] == outline {
		if f.outline == nil {
			return
		}
		part := data[2:]
		// Two kinds of headers have the distances between the letters before the number in the font.
		if extra := map[byte]int{1: 4, 2: 6}[data[1]]; extra > 0 && len(part) >= 4+extra {
			part = append(binary.BigEndian.AppendUint16(nil, uint16(max(int(binary.BigEndian.Uint16(part))-extra, 4))), part[2+extra:]...)
		}
		f.outline.add(code, part)
		return
	}
	if f.outline != nil || len(data) < headerSize {
		return
	}
	width, height := number(6), number(8)
	if width < 0 || height < 0 || (width+7)/8*height > len(data)-headerSize {
		return
	}
	f.letters[code] = newStamp(data[headerSize:], width, height, number(2), number(4), float64(width))
}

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

package xps

import (
	"math"
	"path"
	"strconv"
	"strings"

	"github.com/avsuite-go/picturemagic/media/internal/shape"
	"github.com/avsuite-go/picturemagic/media/internal/typeface"
)

// face opens a font. The result is nil if the part is not a font.
//
// Parameters:
//   - uri: the name of the part. After the character "#", it can have the number of the font in a file that contains many.
func (d *drawing) face(uri string) *typeface.Face {
	uri, fragment, _ := strings.Cut(uri, "#")
	name := partName(d.base, uri)
	key := name + "#" + fragment
	if f, found := d.faces[key]; found {
		return f
	}
	d.faces[key] = nil
	data, err := d.read(name)
	if err != nil {
		return nil
	}
	index, _ := strconv.Atoi(fragment)
	f, err := typeface.Open(reveal(data, name), max(index, 0), 1)
	if err != nil {
		return nil
	}
	d.faces[key] = f
	return f
}

// reveal returns the usual bytes of a font. The first 32 bytes of the files ".odttf" are changed with the number in the name of the file.
//
// Parameters:
//   - data: the font. The function does not change it.
//   - name: the name of the part.
func reveal(data []byte, name string) []byte {
	if ext := path.Ext(name); ext != ".odttf" && ext != ".odttc" || len(data) < 32 {
		return data
	}
	digits := strings.Map(func(c rune) rune {
		if c >= '0' && c <= '9' || c >= 'a' && c <= 'f' {
			return c
		}
		return -1
	}, strings.TrimSuffix(path.Base(name), path.Ext(name)))
	if len(digits) != 32 {
		return data
	}
	out := append([]byte(nil), data...)
	for i := range 16 {
		v, _ := strconv.ParseUint(digits[30-2*i:][:2], 16, 8)
		out[i] ^= byte(v)
		out[16+i] ^= byte(v)
	}
	return out
}

// letter is an entry of the property "Indices".
type letter struct {
	index   int     // The number of the letter in the font, or -1.
	advance float64 // The distance to the next letter in 1/100 of the size, or NaN.
	offset  shape.Point
}

// readIndices reads the property "Indices". Its entries are lists such as "(2:1)36,55,0,10", and semicolons divide them.
//
// Parameters:
//   - text: the property.
//   - runes: the characters of the text.
//   - number: returns the number of the letter for a character.
func readIndices(text string, runes []rune, number func(rune) int) []letter {
	var list []letter
	used, left := 0, 0 // The number of characters that have a letter, and the number of letters that the current group still needs.
	for entry := range strings.SplitSeq(text, ";") {
		if entry = strings.TrimSpace(entry); entry == "" && used >= len(runes) {
			continue
		}
		characters := 1
		if strings.HasPrefix(entry, "(") {
			group, rest, _ := strings.Cut(entry[1:], ")")
			first, second, _ := strings.Cut(group, ":")
			characters, _ = strconv.Atoi(strings.TrimSpace(first))
			letters, err := strconv.Atoi(strings.TrimSpace(second))
			if err != nil {
				letters = 1
			}
			left, entry = letters, rest
		}
		l := letter{index: -1, advance: math.NaN()}
		for i, part := range strings.SplitN(entry, ",", 4) {
			v, err := strconv.ParseFloat(strings.TrimSpace(part), 64)
			if err != nil || v-v != 0 {
				continue
			}
			switch i {
			case 0:
				l.index = int(min(max(v, 0), math.MaxUint16))
			case 1:
				l.advance = v
			case 2:
				l.offset.X = v
			case 3:
				l.offset.Y = v
			}
		}
		if l.index < 0 && used < len(runes) {
			l.index = number(runes[used])
		}
		if left <= 1 { // The last letter of the group.
			used += max(characters, 0)
			if strings.HasPrefix(entry, "(") || left == 1 {
				left = 0
			}
		} else {
			left--
		}
		list = append(list, l)
	}
	for ; used < len(runes); used++ {
		list = append(list, letter{index: number(runes[used]), advance: math.NaN()})
	}
	return list
}

// glyphs draws an element "Glyphs", which is a line of text.
//
// Parameters:
//   - n: the element.
//   - m: its matrix.
//   - opacity: its opacity.
func (d *drawing) glyphs(n *node, m shape.Matrix, opacity float64) {
	fill, f := d.brush(n, "Fill"), d.face(n.values["FontUri"])
	size := n.number("FontRenderingEmSize", 0)
	if fill == nil || f == nil || size <= 0 {
		return
	}
	text := n.values["UnicodeString"]
	if strings.HasPrefix(text, "{}") { // These characters permit a text that starts with a brace.
		text = text[2:]
	}
	// number returns the number of a letter. Fonts with symbols have their letters at 0xf000.
	number := func(c rune) int {
		if index := f.Font.GlyphIndex(uint32(c)); index != 0 || c > 0xff {
			return index
		}
		return f.Font.GlyphIndex(uint32(c) + 0xf000)
	}
	x, y := n.number("OriginX", 0), n.number("OriginY", 0)
	sideways, style := n.values["IsSideways"] == "true", n.values["StyleSimulations"]
	backward := int(n.number("BidiLevel", 0))%2 != 0
	info := f.Font.Info()
	ascent := float64(info.Ascender) / float64(info.UnitsPerEM)
	var area shape.Path
	for _, l := range readIndices(n.values["Indices"], []rune(text), number) {
		g := f.Shape(max(l.index, 0))
		width, right := g.Width, g.Width
		if sideways {
			width = 1 // The letters of vertical text usually have a full square.
		}
		if !math.IsNaN(l.advance) {
			width = l.advance / 100
		}
		t := shape.Identity
		if style == "ItalicSimulation" || style == "BoldItalicSimulation" {
			t[2] = math.Tan(20 * math.Pi / 180)
		}
		if sideways { // The letter turns to the left. The center of its top is at the position.
			t = t.Then(shape.Matrix{1, 0, 0, 1, -right / 2, -ascent}).Then(shape.Matrix{0, 1, -1, 0, 0, 0})
		}
		at := shape.Pt(x+l.offset.X/100*size, y-l.offset.Y/100*size)
		if backward {
			at.X = x - right*size - l.offset.X/100*size
		}
		// The positions in the font increase from the bottom to the top.
		t = t.Then(shape.Matrix{size, 0, 0, -size, at.X, at.Y})
		area.Add(&g.Path, t.Then(m))
		if backward {
			x -= width * size
		} else {
			x += width * size
		}
	}
	if strings.HasPrefix(style, "Bold") {
		pen := shape.Pen{Width: size * 0.02, Join: 1}
		area.Add(area.Outline(m, &pen), shape.Identity)
	}
	d.paint(&area, true, fill, m, opacity)
}

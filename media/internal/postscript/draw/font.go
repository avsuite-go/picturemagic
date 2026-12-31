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
	"io"
	"strconv"
	"strings"
	"unicode"

	"github.com/avsuite-go/picturemagic/media/internal/postscript"
	"github.com/avsuite-go/picturemagic/media/internal/shape"
	"github.com/go-opentype/fonts/arimo"
	"github.com/go-opentype/fonts/cousine"
	"github.com/go-opentype/fonts/dejavusans"
	"github.com/go-opentype/fonts/tinos"
	"github.com/go-pdfkit/pdffont"
)

// letterNames is the encoding of a font: a name for each code.
type letterNames [256]postscript.Name

// array returns the encoding as an object of the program.
func (n *letterNames) array() postscript.Object {
	list := make(postscript.Array, len(n))
	for i, name := range n {
		if name == "" {
			name = ".notdef"
		}
		list[i] = postscript.Literal(name)
	}
	return postscript.Literal(list)
}

// symbols is a font with other characters than letters.
type symbols struct {
	names  letterNames
	widths map[postscript.Name]float64
	runes  map[postscript.Name]rune
}

// readSymbols reads a table of the file encodings.go.
func readSymbols(table string) *symbols {
	s := &symbols{widths: map[postscript.Name]float64{}, runes: map[postscript.Name]rune{}}
	for i, word := range strings.Fields(table) {
		parts := strings.Split(word, ":")
		name := postscript.Name(parts[0])
		s.names[' '+i] = name
		if len(parts) > 1 {
			s.widths[name], _ = strconv.ParseFloat(parts[1], 64)
		}
		if len(parts) > 2 {
			code, _ := strconv.ParseUint(parts[2], 16, 32)
			s.runes[name] = rune(code)
		} else if r, ok := pdffont.RuneOfGlyphName(parts[0]); ok {
			s.runes[name] = r
		}
	}
	return s
}

// addFonts adds the encodings, and the function that supplies the fonts that a program does not contain.
func (p *painter) addFonts() {
	var standard letterNames
	for i, name := range pdffont.StandardEncoding {
		standard[i] = postscript.Name(name)
	}
	latin := readSymbols(latin1Names).names
	system := p.in.System()
	encodings := p.in.Category("Encoding")
	for name, list := range map[postscript.Name]*letterNames{"StandardEncoding": &standard, "ISOLatin1Encoding": &latin} {
		o := list.array()
		system.Put(name, o)
		encodings.Put(name, o)
	}
	system.Put("FontDirectory", postscript.Literal(p.in.Category("Font")))
	set := postscript.NewDict(1)
	set.Put("StartData", postscript.NewOperator("StartData", func(*postscript.Interpreter) error { return startCompact(p) }))
	p.in.Category("ProcSet").Put("FontSetInit", postscript.Literal(set))
	p.addCID()
	p.in.Defined = complete
	p.in.Missing = func(category, name postscript.Name) (postscript.Object, error) {
		switch category {
		case "Font":
			d, err := p.substitute(name)
			return postscript.Literal(d), err
		case "CMap":
			if d := p.identityMap(name); d != nil {
				return postscript.Literal(d), nil
			}
		}
		return postscript.Object{}, postscript.ErrUndefinedResource
	}
}

// complete adds the entries that the interpreter must add to the dictionary of a new font.
//
// Parameters:
//   - category: the category of the resource.
//   - o: the resource.
func complete(category postscript.Name, o postscript.Object) error {
	if category != "Font" && category != "CIDFont" {
		return nil
	}
	d, ok := o.Value.(*postscript.Dict)
	if !ok {
		return postscript.ErrTypeCheck
	}
	d.Put("FID", postscript.Literal(postscript.Name("FID")))
	if category == "CIDFont" {
		d.Put("FontType", postscript.Literal(9+d.Integer("CIDFontType", 0)))
		if _, found := d.Get("FontMatrix"); !found {
			d.Put("FontMatrix", numberList(shape.Identity[:]...))
		}
	}
	return nil
}

// substitute makes a font for a name.
//
// Parameters:
//   - name: the name, such as "Times-Bold". It selects the shapes.
func (p *painter) substitute(name postscript.Name) (*postscript.Dict, error) {
	lower := strings.ToLower(string(name))
	has := func(words ...string) bool {
		for _, word := range words {
			if strings.Contains(lower, word) {
				return true
			}
		}
		return false
	}
	style := 0
	if has("bold", "black", "heavy", "demi") {
		style |= 1
	}
	if has("italic", "oblique", "slanted", "kursiv") {
		style |= 2
	}
	var table *symbols
	var files [4][]byte
	switch {
	case has("symbol"):
		table, files = readSymbols(symbolNames), [4][]byte{dejavusans.TTF, dejavusans.BoldTTF, dejavusans.ItalicTTF, dejavusans.BoldItalicTTF}
	case has("dingbat"):
		table, files = readSymbols(dingbatNames), [4][]byte{dejavusans.TTF, dejavusans.TTF, dejavusans.TTF, dejavusans.TTF}
	case has("helvetica", "arial", "sans", "univers", "frutiger", "futura", "verdana", "avantgarde", "gothic", "myriad", "optima", "swiss"):
		files = [4][]byte{arimo.TTF, arimo.Bold, arimo.Italic, arimo.BoldItalic}
	case has("times", "roman", "serif", "palatino", "book", "garamond", "georgia", "century", "charter", "minion", "utopia", "chancery"):
		files = [4][]byte{tinos.TTF, tinos.Bold, tinos.Italic, tinos.BoldItalic}
	default: // This is also the choice of Ghostscript.
		files = [4][]byte{cousine.TTF, cousine.Bold, cousine.Italic, cousine.BoldItalic}
	}
	f, err := newFace(files[style], 1000)
	if err != nil {
		return nil, err
	}
	f.count = -1 // The dictionary has only the names, and the face is always complete.
	f.readNames()
	encoding, _ := p.in.System().Get("StandardEncoding")
	if table != nil {
		encoding = table.names.array()
		f.useSymbols(table)
	} else {
		f.addRunes()
	}
	shapes := postscript.NewDict(len(f.names))
	for name, index := range f.names {
		shapes.Put(name, postscript.Literal(index))
	}
	p.faces[shapes] = f
	d := postscript.NewDict(10)
	d.Put("FontName", postscript.Literal(name))
	d.Put("FontType", postscript.Literal(1))
	d.Put("PaintType", postscript.Literal(0))
	d.Put("FontMatrix", numberList(0.001, 0, 0, 0.001, 0, 0))
	d.Put("FontBBox", numberList(-200, -300, 1200, 1000))
	d.Put("Encoding", encoding)
	d.Put("CharStrings", postscript.Literal(shapes))
	d.Put("Private", postscript.Literal(postscript.NewDict(0)))
	d.Put("FontInfo", postscript.Literal(postscript.NewDict(0)))
	d.Put("FID", postscript.Literal(postscript.Name("FID")))
	p.in.Category("Font").Put(name, postscript.Literal(d))
	return d, p.in.Use(len(f.names) * 100)
}

// useSymbols gives the face the names and the widths of a font with symbols.
func (f *face) useSymbols(s *symbols) {
	f.names, f.widths = map[postscript.Name]int{}, s.widths
	for name := range s.widths {
		if index := f.Font.GlyphIndex(uint32(s.runes[name])); index != 0 || s.runes[name] == 0 {
			f.names[name] = index
		}
	}
}

// addRunes adds the usual names of letters for which the font uses other names.
func (f *face) addRunes() {
	for _, name := range append(strings.Fields(latin1Names), pdffont.StandardEncoding[:]...) {
		if _, found := f.names[postscript.Name(name)]; found || name == "" {
			continue
		}
		if r, ok := pdffont.RuneOfGlyphName(name); ok && r < unicode.MaxRune {
			if index := f.Font.GlyphIndex(uint32(r)); index != 0 {
				f.names[postscript.Name(name)] = index
			}
		}
	}
}

// numberList makes an array with numbers.
func numberList(list ...float64) postscript.Object {
	a := make(postscript.Array, len(list))
	for i, v := range list {
		a[i] = postscript.Literal(float32(v))
	}
	return postscript.Literal(a)
}

// startCompact is the operator "StartData" for fonts in the compact font format (CFF). The data follows the operator in the program.
func startCompact(p *painter) error {
	size, err := postscript.Pop[int](p.in)
	if err != nil {
		return err
	}
	if _, err := p.in.PopObject(); err != nil { // The name of the set of fonts.
		return err
	}
	data, err := p.binary(size, false)
	if err != nil {
		return err
	}
	f, err := newFace(data, 0)
	if err != nil {
		return err
	}
	f.count = -1
	f.readNames()
	names := postscript.NewDict(len(f.names))
	for name, index := range f.names {
		names.Put(name, postscript.Literal(index))
	}
	p.faces[names] = f
	var encoding letterNames
	for code := range encoding {
		if index := f.Font.GlyphIndex(uint32(code)); index != 0 {
			encoding[code] = postscript.Name(f.Font.GlyphName(index))
		}
	}
	name := compactName(data)
	unit := 1 / float64(f.Font.Info().UnitsPerEM)
	d := postscript.NewDict(10)
	d.Put("FontName", postscript.Literal(name))
	d.Put("PaintType", postscript.Literal(0))
	d.Put("FontMatrix", numberList(unit, 0, 0, unit, 0, 0))
	d.Put("FontBBox", numberList(0, 0, 0, 0))
	d.Put("CharStrings", postscript.Literal(names))
	category := postscript.Name("Font")
	if len(f.names) == 0 { // The letters have only numbers.
		category = "CIDFont"
		d.Put("CIDFontType", postscript.Literal(0))
		d.Put("CIDCount", postscript.Literal(f.Font.Info().Glyphs))
	} else {
		d.Put("FontType", postscript.Literal(2))
		d.Put("Encoding", encoding.array())
	}
	return p.define(category, name, d)
}

// binary reads data that follows an operator in the program.
//
// Parameters:
//   - size: the number of bytes.
//   - text: the program has two hexadecimal digits for each byte, and the character ">" at the end.
func (p *painter) binary(size int, text bool) ([]byte, error) {
	f := p.in.CurrentFile()
	if f == nil || size < 0 {
		return nil, postscript.ErrRangeCheck
	}
	if err := p.in.Use(size); err != nil {
		return nil, err
	}
	data := make([]byte, size)
	source := io.Reader(f)
	if text {
		source = postscript.Digits{File: f}
	}
	if _, err := io.ReadFull(source, data); err != nil {
		return nil, postscript.ErrIO
	}
	for text {
		if c, err := f.ReadByte(); err != nil || c == '>' {
			break
		}
	}
	return data, nil
}

// define adds a font to a category. The operator "restore" removes it.
//
// Parameters:
//   - category: the category.
//   - name: the name of the font.
//   - d: the font.
func (p *painter) define(category, name postscript.Name, d *postscript.Dict) error {
	for _, value := range []any{name, d, category} {
		if err := p.in.Push(value); err != nil {
			return err
		}
	}
	if err := p.operator("defineresource"); err != nil {
		return err
	}
	_, err := p.in.PopObject()
	return err
}

// operator executes an operator of the language.
func (p *painter) operator(name postscript.Name) error {
	o, _ := p.in.System().Get(name)
	return p.in.Call(o)
}

// compactName returns the name of the first font in a file with the compact font format.
func compactName(data []byte) postscript.Name {
	const usual = "Font"
	if len(data) < 4 {
		return usual
	}
	list := data[min(int(data[2]), len(data)):] // The names are after the header: a count, the size of an offset, and the offsets.
	if len(list) < 3 {
		return usual
	}
	count, size := int(list[0])<<8|int(list[1]), int(list[2])
	offset := func(i int) int {
		v := 0
		for _, b := range list[min(3+i*size, len(list)):min(3+(i+1)*size, len(list))] {
			v = v<<8 | int(b)
		}
		return 3 + (count+1)*size - 1 + v
	}
	if count == 0 || size == 0 || size > 4 {
		return usual
	}
	start, end := offset(0), offset(1)
	if start >= end || end > len(list) {
		return usual
	}
	return postscript.Name(list[start:end])
}

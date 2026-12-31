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
	"bytes"
	"cmp"
	"slices"
	"strings"

	"github.com/avsuite-go/picturemagic/media/internal/postscript"
	"github.com/avsuite-go/picturemagic/media/internal/shape"
	"github.com/avsuite-go/picturemagic/media/internal/typeface"
)

// characterMap changes the bytes of a text to the numbers of letters. A program makes it with the operators of the set "CIDInit".
type characterMap struct {
	before *characterMap // The map that this one extends, or nil.
	codes  []codeRange   // The permitted codes. They give the number of bytes of a letter.
	ranges []letterRange
	sorted bool
}

// codeRange has the first and the last code of a range. Each byte has its own range.
type codeRange struct{ first, last []byte }

// letterRange is a range of codes with consecutive letters.
type letterRange struct {
	size        int // The number of bytes of a code.
	first, last int
	letter      int
	font        int // The number of the font in a composite font.
}

// maxRanges is the largest number of ranges in a map.
const maxRanges = 1 << 20

// next takes a code from the start of a text.
//
// Parameters:
//   - text: the text. It is not empty.
func (c *characterMap) next(text []byte) (code []byte, rest []byte) {
	shortest := len(text)
	for m := c; m != nil; m = m.before {
		for _, r := range m.codes {
			n := len(r.first)
			shortest = min(shortest, max(n, 1))
			if n > len(text) {
				continue
			}
			inside := true
			for i, b := range text[:n] {
				inside = inside && r.first[i] <= b && b <= r.last[i]
			}
			if inside {
				return text[:n], text[n:]
			}
		}
	}
	return text[:shortest], text[shortest:]
}

// find returns the letter for a code.
//
// Parameters:
//   - code: the bytes of the code.
func (c *characterMap) find(code []byte) (letter, font int) {
	v := bigEndian(code)
	for ; c != nil; c = c.before {
		if !c.sorted {
			slices.SortStableFunc(c.ranges, func(a, b letterRange) int {
				return cmp.Or(cmp.Compare(a.size, b.size), cmp.Compare(a.first, b.first))
			})
			c.sorted = true
		}
		i, exact := slices.BinarySearchFunc(c.ranges, letterRange{size: len(code), first: v}, func(a, b letterRange) int {
			return cmp.Or(cmp.Compare(a.size, b.size), cmp.Compare(a.first, b.first))
		})
		if !exact {
			i--
		}
		if i >= 0 && c.ranges[i].size == len(code) && v <= c.ranges[i].last {
			return c.ranges[i].letter + v - c.ranges[i].first, c.ranges[i].font
		}
	}
	return 0, 0
}

// addCID adds the set of operators that a program needs to make character maps and fonts with numbers for the letters.
func (p *painter) addCID() {
	maps := p.maps
	set := postscript.NewDict(30)
	// current returns the map that the program makes now, which is the current dictionary.
	current := func() *characterMap {
		d := p.in.CurrentDict()
		if maps[d] == nil {
			maps[d] = &characterMap{}
		}
		return maps[d]
	}
	font := 0
	add := func(name postscript.Name, run func() error) {
		set.Put(name, postscript.NewOperator(name, func(*postscript.Interpreter) error { return run() }))
	}
	nothing := func() error { return nil }
	start := func() error { // The number of ranges that follow is not necessary, because they end at the mark.
		if _, err := p.in.PopObject(); err != nil {
			return err
		}
		return p.in.Push(postscript.Mark{})
	}
	// ranges makes the operator that ends a list of ranges.
	ranges := func(operands int, read func(m *characterMap, list []postscript.Object) error) func() error {
		return func() error {
			var list []postscript.Object
			for {
				o, err := p.in.PopObject()
				if err != nil {
					return err
				}
				if _, ok := o.Value.(postscript.Mark); ok {
					break
				}
				list = append(list, o)
			}
			slices.Reverse(list)
			m := current()
			if len(list)%operands != 0 || len(m.ranges)+len(m.codes)+len(list) > maxRanges {
				return postscript.ErrRangeCheck
			}
			for part := range slices.Chunk(list, operands) {
				if err := read(m, part); err != nil {
					return err
				}
			}
			m.sorted = false
			return nil
		}
	}
	letters := ranges(3, func(m *characterMap, list []postscript.Object) error {
		first, ok1 := list[0].Value.(postscript.String)
		last, ok2 := list[1].Value.(postscript.String)
		number, ok3 := list[2].Value.(int)
		if !ok1 || !ok2 || !ok3 || len(first) != len(last) || len(first) > 4 {
			return postscript.ErrTypeCheck
		}
		m.ranges = append(m.ranges, letterRange{len(first), bigEndian(first), bigEndian(last), number, font})
		return nil
	})
	letter := ranges(2, func(m *characterMap, list []postscript.Object) error {
		code, ok1 := list[0].Value.(postscript.String)
		number, ok2 := list[1].Value.(int)
		if !ok1 || !ok2 || len(code) > 4 {
			return postscript.ErrTypeCheck
		}
		m.ranges = append(m.ranges, letterRange{len(code), bigEndian(code), bigEndian(code), number, font})
		return nil
	})
	ignored := func(n int) func() error {
		return ranges(n, func(*characterMap, []postscript.Object) error { return nil })
	}
	add("begincmap", nothing)
	add("endcmap", nothing)
	add("begincodespacerange", start)
	add("endcodespacerange", ranges(2, func(m *characterMap, list []postscript.Object) error {
		first, ok1 := list[0].Value.(postscript.String)
		last, ok2 := list[1].Value.(postscript.String)
		if !ok1 || !ok2 || len(first) != len(last) || len(first) == 0 {
			return postscript.ErrTypeCheck
		}
		m.codes = append(m.codes, codeRange{bytes.Clone(first), bytes.Clone(last)})
		return nil
	}))
	for name, end := range map[postscript.Name]func() error{"cidrange": letters, "cidchar": letter, "notdefrange": ignored(3),
		"notdefchar": ignored(2), "bfrange": ignored(3), "bfchar": ignored(2)} {
		add("begin"+name, start)
		add("end"+name, end)
	}
	add("usefont", func() (err error) {
		font, err = postscript.Pop[int](p.in)
		return err
	})
	add("usecmap", func() error {
		name, err := postscript.Pop[postscript.Name](p.in)
		if err != nil {
			return err
		}
		o, found := p.in.Category("CMap").Get(name)
		if !found {
			if o, err = p.in.Missing("CMap", name); err != nil {
				return err
			}
		}
		d, _ := o.Value.(*postscript.Dict)
		current().before = maps[d]
		return nil
	})
	add("StartData", p.startNumbered)
	p.in.Category("ProcSet").Put("CIDInit", postscript.Literal(set))
}

// identityMap returns the map in which a code with two bytes is the number of a letter, or nil if the name is not for such a map.
func (p *painter) identityMap(name postscript.Name) *postscript.Dict {
	if !strings.HasPrefix(string(name), "Identity") {
		return nil
	}
	d := postscript.NewDict(5)
	d.Put("CMapName", postscript.Literal(name))
	d.Put("CMapType", postscript.Literal(1))
	p.maps[d] = &characterMap{codes: []codeRange{{[]byte{0, 0}, []byte{255, 255}}}, ranges: []letterRange{{size: 2, last: 1<<16 - 1}}}
	p.in.Category("CMap").Put(name, postscript.Literal(d))
	return d
}

// mappedLetters divides a text with a character map.
//
// Parameters:
//   - font: the composite font.
//   - fonts: the fonts that it contains.
//   - text: the text.
//   - outer: the matrix of the composite font.
func (p *painter) mappedLetters(font *postscript.Dict, fonts postscript.Array, text []byte, outer shape.Matrix) ([]letter, error) {
	o, _ := font.Get("CMap")
	d, _ := o.Value.(*postscript.Dict)
	m := p.maps[d]
	if m == nil {
		return nil, postscript.ErrInvalidFont
	}
	var list []letter
	for len(text) > 0 {
		var code []byte
		code, text = m.next(text)
		number, index := m.find(code)
		if index >= len(fonts) {
			return nil, postscript.ErrRangeCheck
		}
		inner, ok := fonts[index].Value.(*postscript.Dict)
		if !ok {
			return nil, postscript.ErrInvalidFont
		}
		im, err := fontMatrix(inner)
		if err != nil {
			return nil, err
		}
		l := letter{font: inner, matrix: im.Then(outer), code: number}
		if !hasNumbers(inner) { // A usual font can also be a part.
			l.name = encodingName(inner, number)
		}
		list = append(list, l)
	}
	return list, nil
}

// numbered has the parts of a font with numbers for the letters, whose data comes from the operator "StartData".
type numbered struct {
	data  []byte
	fonts []*postscript.Dict // The fonts with the subroutines.
	faces map[int]*face      // A face for each letter that the program used.
}

// startNumbered is the operator "StartData" of the set "CIDInit". It ends the definition of a font.
func (p *painter) startNumbered() error {
	size, err := postscript.Pop[int](p.in)
	if err != nil {
		return err
	}
	kind, err := postscript.Pop[postscript.String](p.in)
	if err != nil {
		return err
	}
	data, err := p.binary(size, string(kind) == "Hex")
	if err != nil {
		return err
	}
	d := p.in.CurrentDict()
	n := &numbered{data: data, faces: map[int]*face{}}
	o, _ := d.Get("FDArray")
	list, _ := o.Value.(postscript.Array)
	for _, o := range list {
		font, ok := o.Value.(*postscript.Dict)
		if !ok {
			return postscript.ErrInvalidFont
		}
		n.fonts = append(n.fonts, font)
	}
	if len(n.fonts) == 0 {
		return postscript.ErrInvalidFont
	}
	p.numbered[n.fonts[0]] = n
	o, _ = d.Get("CIDFontName")
	name, _ := o.Value.(postscript.Name)
	if err := p.define("CIDFont", name, d); err != nil {
		return err
	}
	return p.operator("end")
}

// composeFont is the operator "composefont". It makes a composite font from a character map and some fonts.
func composeFont(p *painter) error {
	list, err := postscript.Pop[postscript.Array](p.in)
	if err != nil {
		return err
	}
	cmap, err := p.in.PopObject()
	if err != nil {
		return err
	}
	name, err := postscript.Pop[postscript.Name](p.in)
	if err != nil {
		return err
	}
	// find replaces a name with the resource.
	find := func(category postscript.Name, o postscript.Object) (postscript.Object, error) {
		n, ok := o.Value.(postscript.Name)
		if !ok {
			return o, nil
		}
		if err := p.in.Push(n); err != nil {
			return o, err
		}
		if err := p.in.Push(category); err != nil {
			return o, err
		}
		if err := p.operator("findresource"); err != nil {
			return o, err
		}
		return p.in.PopObject()
	}
	if cmap, err = find("CMap", cmap); err != nil {
		return err
	}
	fonts := make(postscript.Array, len(list))
	for i, o := range list {
		category := postscript.Name("CIDFont")
		if n, ok := o.Value.(postscript.Name); ok {
			if _, found := p.in.Category(category).Get(n); !found {
				category = "Font"
			}
		}
		if fonts[i], err = find(category, o); err != nil {
			return err
		}
	}
	d := postscript.NewDict(8)
	d.Put("FontType", postscript.Literal(0))
	d.Put("FMapType", postscript.Literal(9))
	d.Put("FontName", postscript.Literal(name))
	d.Put("FontMatrix", numberList(shape.Identity[:]...))
	d.Put("CMap", cmap)
	d.Put("FDepVector", postscript.Literal(fonts))
	if err := p.define("Font", name, d); err != nil {
		return err
	}
	return p.in.Push(d)
}

// numberedShape returns the shape of a letter that has only a number.
func (p *painter) numberedShape(l *letter) (*typeface.Glyph, error) {
	if letters(l.font) != nil && l.font.Integer("FontType", 9) == 9 { // The font is in the compact font format.
		f, err := p.face(l.font)
		if err != nil {
			return nil, err
		}
		return f.Shape(l.code), nil
	}
	if l.font.Integer("FontType", 9) == 11 {
		return p.trueTypeShape(l)
	}
	o, _ := l.font.Get("FDArray")
	list, _ := o.Value.(postscript.Array)
	if len(list) == 0 {
		return nil, postscript.ErrInvalidFont
	}
	first, _ := list[0].Value.(*postscript.Dict)
	n := p.numbered[first]
	if n == nil {
		return nil, postscript.ErrInvalidFont
	}
	f := n.faces[l.code]
	index := 0
	if f == nil {
		var err error
		if f, index, err = n.face(l.font, l.code); err != nil || f == nil {
			return nil, err
		}
		if err := p.in.Use(1000); err != nil {
			return nil, err
		}
		f.count = index
		n.faces[l.code] = f
	} else {
		index = f.count
	}
	s := f.Shape(f.names["letter"])
	// The font in the array has its own matrix.
	inner, err := fontMatrix(n.fonts[index])
	if err != nil {
		return nil, err
	}
	out := &typeface.Glyph{Width: s.Width * inner[0]}
	out.Path.Add(&s.Path, inner)
	return out, nil
}

// face makes a face with one letter.
//
// Parameters:
//   - font: the dictionary of the font.
//   - number: the number of the letter.
func (n *numbered) face(font *postscript.Dict, number int) (*face, int, error) {
	// part returns the bytes at a position of the data.
	part := func(at, size int) ([]byte, bool) {
		if at < 0 || size < 0 || at > len(n.data)-size {
			return nil, false
		}
		return n.data[at:][:size], true
	}
	selector, offset := font.Integer("FDBytes", 0), font.Integer("GDBytes", 4)
	if number < 0 || number >= font.Integer("CIDCount", 0) || selector < 0 || selector > 4 || offset < 1 || offset > 4 {
		return nil, 0, nil
	}
	entry, ok := part(font.Integer("CIDMapOffset", 0)+number*(selector+offset), 2*(selector+offset))
	if !ok {
		return nil, 0, nil
	}
	index := bigEndian(entry[:selector])
	start, end := bigEndian(entry[selector:][:offset]), bigEndian(entry[2*selector+offset:])
	program, ok := part(start, end-start)
	if !ok || len(program) == 0 || index >= len(n.fonts) {
		return nil, 0, nil
	}
	o, _ := n.fonts[index].Get("Private")
	private, _ := o.Value.(*postscript.Dict)
	inner := postscript.NewDict(2)
	copied := postscript.NewDict(2)
	inner.Put("Private", postscript.Literal(copied))
	copied.Put("lenIV", postscript.Literal(private.Integer("lenIV", 4)))
	var subroutines postscript.Array
	width := private.Integer("SDBytes", 4)
	for i := range min(max(private.Integer("SubrCount", 0), 0), 1<<16) {
		entry, ok := part(private.Integer("SubrMapOffset", 0)+i*width, 2*width)
		if !ok {
			break
		}
		start, end := bigEndian(entry[:width]), bigEndian(entry[width:])
		code, _ := part(start, end-start)
		subroutines = append(subroutines, postscript.Literal(postscript.String(code)))
	}
	copied.Put("Subrs", postscript.Literal(subroutines))
	shapes := postscript.NewDict(1)
	shapes.Put("letter", postscript.Literal(postscript.String(program)))
	file, err := type1File(inner, shapes)
	if err != nil {
		return nil, 0, err
	}
	f, err := newFace(file, 0)
	if err != nil {
		return nil, 0, err
	}
	f.readNames()
	return f, index, nil
}

// trueTypeShape returns the shape of a letter of a TrueType font that has only numbers for the letters.
func (p *painter) trueTypeShape(l *letter) (*typeface.Glyph, error) {
	f, err := p.face(l.font)
	if err != nil {
		return nil, err
	}
	index := l.code
	size := l.font.Integer("GDBytes", 2)
	at := index * size
	o, _ := l.font.Get("CIDMap")
	switch v := o.Value.(type) {
	case int:
		index += v
	case postscript.String:
		index = 0
		if at >= 0 && size > 0 && at+size <= len(v) {
			index = bigEndian(v[at:][:size])
		}
	case postscript.Array:
		index = 0
		for _, o := range v {
			s, _ := o.Value.(postscript.String)
			if at >= 0 && size > 0 && at+size <= len(s) {
				index = bigEndian(s[at:][:size])
				break
			}
			at -= len(s) &^ 1
		}
	case *postscript.Dict:
		index = v.IntegerAt(l.code, 0)
	}
	return f.Shape(index), nil
}

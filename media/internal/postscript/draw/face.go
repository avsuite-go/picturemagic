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
	"encoding/binary"
	"fmt"
	"math"

	"github.com/avsuite-go/imagelibs/freetype"
	"github.com/avsuite-go/picturemagic/media/internal/postscript"
)

// face has the shapes of the letters of a font.
type face struct {
	font   *freetype.Font
	names  map[postscript.Name]int
	scale  float64                     // Changes the units of the shapes to those of the font in the program.
	widths map[postscript.Name]float64 // The widths that are different from those of the shapes, or nil.
	count  int                         // The number of letters in the dictionary of the font when the program made the face.
	shapes map[int]*shape
}

// shape is the shape of a letter.
type shape struct {
	path  path
	width float64
}

// newFace opens a font.
//
// Parameters:
//   - file: the font file.
//   - size: the size of the square of a letter in the units of the font in the program. The value 0 selects the units of the file.
func newFace(file []byte, size float64) (*face, error) {
	font, err := freetype.Open(file, 0)
	if err != nil {
		return nil, postscript.ErrInvalidFont
	}
	units := font.Info().UnitsPerEM
	if units <= 0 || units > 1<<15 {
		return nil, postscript.ErrInvalidFont
	}
	// With this size, a unit of the font is a pixel. The positions keep the fractions of a unit.
	if _, err := font.SetSize(units*64, units*64, 72, 72); err != nil {
		return nil, postscript.ErrInvalidFont
	}
	f := &face{font: font, scale: 1, shapes: map[int]*shape{}}
	if size != 0 {
		f.scale = size / float64(units)
	}
	return f, nil
}

// readNames finds the names of all letters in the font.
func (f *face) readNames() {
	n := f.font.Info().Glyphs
	f.names = make(map[postscript.Name]int, n)
	for i := range n {
		if name := postscript.Name(f.font.GlyphName(i)); name != "" {
			if _, found := f.names[name]; !found {
				f.names[name] = i
			}
		}
	}
}

// tracer copies the shape of a letter to a path. It is a [freetype.Sink].
type tracer struct {
	*path
	scale float64
}

// at changes a position of the font library.
func (t tracer) at(v freetype.Vector) point {
	return point{float64(v.X) * t.scale, float64(v.Y) * t.scale}
}

// MoveTo starts a line.
func (t tracer) MoveTo(to freetype.Vector) {
	t.closeLine()
	t.move(t.at(to))
}

// LineTo adds a straight line.
func (t tracer) LineTo(to freetype.Vector) { t.line(t.at(to)) }

// ConicTo adds a curve with one control point.
func (t tracer) ConicTo(control, to freetype.Vector) {
	a, b, c := t.current, t.at(control), t.at(to)
	t.curve(point{(a.x + 2*b.x) / 3, (a.y + 2*b.y) / 3}, point{(c.x + 2*b.x) / 3, (c.y + 2*b.y) / 3}, c)
}

// CubicTo adds a curve with two control points.
func (t tracer) CubicTo(a, b, to freetype.Vector) { t.curve(t.at(a), t.at(b), t.at(to)) }

// shape returns the shape of a letter. A letter that the font does not have is empty.
//
// Parameters:
//   - index: the number of the letter in the font.
func (f *face) shape(index int) *shape {
	if s, found := f.shapes[index]; found {
		return s
	}
	s := &shape{}
	if g, err := f.font.Load(index, freetype.LoadOptions{NoHinting: true, NoAutoHint: true, NoBitmap: true}); err == nil {
		s.width = float64(g.Metrics.Advance) / 64 * f.scale
		if len(g.Outline.Points) > 0 && len(g.Outline.Contours) > 0 {
			if g.Outline.Decompose(tracer{&s.path, f.scale / 64}) != nil {
				s.path = path{}
			}
			s.path.closeLine()
		}
	}
	f.shapes[index] = s
	return s
}

// letters returns the dictionary "CharStrings" of a font.
func letters(font *postscript.Dict) *postscript.Dict {
	o, _ := font.Get("CharStrings")
	d, _ := o.Value.(*postscript.Dict)
	return d
}

// face returns the shapes of a font. A program can add more letters to a font later, and then the function makes a new face.
//
// Parameters:
//   - font: the dictionary of the font. It does not have the type 0 or 3.
func (p *painter) face(font *postscript.Dict) (*face, error) {
	key := letters(font) // Fonts with a different size or encoding share this dictionary.
	kind := font.Integer("FontType", 1)
	if key == nil {
		if kind != 42 && kind != 11 {
			return nil, postscript.ErrInvalidFont
		}
		key = font
	}
	f := p.faces[key]
	if f != nil && (f.count < 0 || f.count == key.Len()) {
		return f, nil
	}
	var file []byte
	var err error
	size := 0.0
	switch kind {
	case 1:
		file, err = type1File(font, key)
	case 42, 11:
		file, err = trueTypeFile(font)
		size = 1
	default:
		return nil, postscript.ErrInvalidFont
	}
	if err != nil {
		return nil, err
	}
	if err := p.in.Use(len(file)); err != nil {
		return nil, err
	}
	if f, err = newFace(file, size); err != nil {
		return nil, err
	}
	f.count = key.Len()
	if kind == 1 {
		f.readNames()
	} else {
		f.names = map[postscript.Name]int{}
		for name, index := range key.All() {
			if n, ok := name.Value.(postscript.Name); ok && letters(font) != nil {
				f.names[n], _ = index.Value.(int)
			}
		}
	}
	p.faces[key] = f
	return f, nil
}

// encrypt encrypts the secret part of a Type 1 font.
func encrypt(data []byte) {
	key := uint16(55665)
	for i, b := range data {
		c := b ^ byte(key>>8)
		data[i] = c
		key = (uint16(c)+key)*52845 + 22719
	}
}

// type1File makes a font file from the dictionaries of a Type 1 font. The programs for its letters are still encrypted.
//
// Parameters:
//   - font: the dictionary of the font.
//   - letters: the dictionary with the programs of its letters.
func type1File(font, letters *postscript.Dict) ([]byte, error) {
	var private *postscript.Dict
	if o, found := font.Get("Private"); found {
		private, _ = o.Value.(*postscript.Dict)
	}
	b := bytes.NewBufferString("\x00\x00\x00\x00") // These bytes are necessary for the encryption.
	fmt.Fprintf(b, "dup /Private 9 dict dup begin\n/RD {string currentfile exch readstring pop} def\n/ND {def} def\n/NP {put} def\n")
	fmt.Fprintf(b, "/BlueValues [] def\n/password 5839 def\n/lenIV %d def\n", private.Integer("lenIV", 4))
	if private != nil {
		o, _ := private.Get("Subrs")
		if list, ok := o.Value.(postscript.Array); ok {
			fmt.Fprintf(b, "/Subrs %d array\n", len(list))
			for i, o := range list {
				if s, ok := o.Value.(postscript.String); ok {
					fmt.Fprintf(b, "dup %d %d RD %s NP\n", i, len(s), []byte(s))
				}
			}
			b.WriteString("ND\n")
		}
	}
	fmt.Fprintf(b, "2 index /CharStrings %d dict dup begin\n", letters.Len())
	for name, o := range letters.All() {
		s, ok := o.Value.(postscript.String)
		n, isName := name.Value.(postscript.Name)
		if ok && isName && len(n) > 0 && bytes.IndexAny([]byte(n), " \t\r\n\f\x00()<>[]{}/%") < 0 {
			fmt.Fprintf(b, "/%s %d RD %s ND\n", n, len(s), []byte(s))
		}
	}
	b.WriteString("end\nend\nreadonly put\nnoaccess put\ndup /FontName get exch definefont pop\nmark currentfile closefile\n")
	secret := b.Bytes()
	encrypt(secret)
	file := []byte("%!PS-AdobeFont-1.0: Font 1.0\n11 dict begin\n/FontInfo 1 dict dup begin\nend readonly def\n/FontName /Font def\n" +
		"/PaintType 0 def\n/FontType 1 def\n/FontMatrix [0.001 0 0 0.001 0 0] readonly def\n/Encoding StandardEncoding def\n" +
		"/FontBBox {0 0 1000 1000} readonly def\ncurrentdict end\ncurrentfile eexec\n")
	return append(file, secret...), nil
}

// trueTypeFile makes a font file from the strings of a Type 42 font.
func trueTypeFile(font *postscript.Dict) ([]byte, error) {
	o, _ := font.Get("sfnts")
	list, ok := o.Value.(postscript.Array)
	if !ok {
		return nil, postscript.ErrInvalidFont
	}
	var file []byte
	for _, o := range list {
		s, ok := o.Value.(postscript.String)
		if !ok {
			return nil, postscript.ErrInvalidFont
		}
		file = append(file, s[:len(s)&^1]...) // A string with an odd length has one more byte at its end.
	}
	return repairTables(file), nil
}

// repairTables adds the tables that a TrueType font must have for the font library, but that PostScript does not use.
//
// Parameters:
//   - file: the font file.
func repairTables(file []byte) []byte {
	const header, entry = 12, 16
	if len(file) < header {
		return file
	}
	n := int(binary.BigEndian.Uint16(file[4:]))
	if len(file) < header+n*entry {
		return file
	}
	// The usual contents of the table "maxp" are not possible, thus only the table with the names of characters is new.
	for i := range n {
		if string(file[header+i*entry:][:4]) == "cmap" {
			return file
		}
	}
	out := append([]byte{}, file[:header]...)
	binary.BigEndian.PutUint16(out[4:], uint16(n+1))
	table := []byte{0, 0, 0, 0}
	added := false
	add := func() {
		out = append(out, "cmap\x00\x00\x00\x00"...)
		out = binary.BigEndian.AppendUint32(out, uint32(len(file)+entry))
		out = binary.BigEndian.AppendUint32(out, uint32(len(table)))
		added = true
	}
	for i := range n {
		e := file[header+i*entry:][:entry]
		if !added && string(e[:4]) > "cmap" {
			add()
		}
		out = append(out, e[:8]...)
		out = binary.BigEndian.AppendUint32(out, binary.BigEndian.Uint32(e[8:])+entry)
		out = append(out, e[12:]...)
	}
	if !added {
		add()
	}
	return append(append(out, file[header+n*entry:]...), table...)
}

// numberArray reads an array of numbers, or a string that contains such an array in a compact form.
func numberArray(o postscript.Object) ([]float64, error) {
	s, ok := o.Value.(postscript.String)
	if !ok {
		return floats(o)
	}
	const start = 149
	if len(s) < 4 || s[0] != start {
		return nil, postscript.ErrTypeCheck
	}
	kind := s[1]
	var order binary.ByteOrder = binary.BigEndian
	if kind >= 128 {
		order = binary.LittleEndian
		kind -= 128
	}
	n, data := int(order.Uint16(s[2:])), s[4:]
	size := 4
	if kind >= 32 && kind < 48 {
		size = 2
	}
	if kind > 49 || len(data) < n*size {
		return nil, postscript.ErrRangeCheck
	}
	list := make([]float64, n)
	for i := range list {
		part := data[i*size:]
		switch {
		case kind < 32:
			list[i] = math.Ldexp(float64(int32(order.Uint32(part))), -int(kind))
		case kind < 48:
			list[i] = math.Ldexp(float64(int16(order.Uint16(part))), 32-int(kind))
		case kind == 48:
			list[i] = float64(math.Float32frombits(order.Uint32(part)))
		default:
			list[i] = float64(math.Float32frombits(binary.LittleEndian.Uint32(part)))
		}
	}
	return list, nil
}

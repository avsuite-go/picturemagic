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
	"maps"
	"slices"

	"github.com/avsuite-go/picturemagic/media/internal/shape"
	"github.com/avsuite-go/picturemagic/media/internal/typeface"
)

// softFont is a font of the document. Its letters are black and white pictures or outlines.
type softFont struct {
	fontSpec
	resolution shape.Point    // The number of dots in an inch.
	letters    map[int]*stamp // The pictures of the letters for each code.
	outline    *trueType      // It is nil if the letters are pictures.
	permanent  bool
}

// stamp is the picture of a letter.
type stamp struct {
	path    shape.Path // The unit is a dot. The origin is the position of the cursor.
	advance float64    // The unit is a dot.
}

// newStamp makes a letter from its dots.
//
// Parameters:
//   - bits: the rows. Each row starts with a new byte.
//   - width, height: the size.
//   - left, top: the position of the first dot. The number top is positive if the dot is above the line.
//   - advance: the distance to the next letter.
func newStamp(bits []byte, width, height, left, top int, advance float64) *stamp {
	stride := (width + 7) / 8
	s := &stamp{advance: advance}
	s.path.Dots(shape.Matrix{1, 0, 0, 1, float64(left), float64(-top)}, width, height, func(x, y int) bool {
		return bits[y*stride+x/8]>>(7-x%8)&1 != 0
	})
	return s
}

// sizedFont is a font of the document with a size.
type sizedFont struct {
	*softFont
	points float64 // The size of the outlines.
}

// letter is the function of [typeset].
func (f *sizedFont) letter(code int) (letter, bool) {
	if f.outline != nil {
		g := f.outline.glyph(code)
		if g == nil {
			return letter{}, false
		}
		return letter{&g.Path, shape.Matrix{f.points, 0, 0, -f.points, 0, 0}, g.Width * f.points}, true
	}
	s := f.letters[code]
	if s == nil {
		return letter{}, false
	}
	return letter{&s.path, shape.Matrix{points / f.resolution.X, 0, 0, points / f.resolution.Y, 0, 0}, s.advance * points / f.resolution.X}, true
}

// size returns the size of the outlines in points.
//
// Parameters:
//   - s: the wanted properties.
func (f *softFont) size(s fontSpec) float64 {
	if f.outline != nil && !f.proportional {
		if g := f.outline.glyph(' '); g != nil && g.Width > 0 {
			return points / s.pitch / g.Width
		}
		const usual = 0.6
		return points / s.pitch / usual
	}
	return s.height
}

// column returns the usual distance between columns in points.
//
// Parameters:
//   - s: the wanted properties.
func (f *softFont) column(s fontSpec) float64 {
	if f.outline == nil {
		return points / f.pitch
	}
	if !f.proportional {
		return points / s.pitch
	}
	if g := f.outline.glyph(' '); g != nil {
		return g.Width * s.height
	}
	return s.height / 3
}

// trueType is a TrueType font that the document sends in small parts.
type trueType struct {
	tables map[string][]byte
	glyphs map[int][]byte // The outlines for the numbers in the font.
	codes  map[int]int    // The numbers in the font for the codes of the document.
	face   *typeface.Face // It is nil if there are new parts.
	failed bool           // The font has an error.
	spend  func(count int) error
}

// readTables reads the tables of a font file that has no outlines.
//
// Parameters:
//   - data: the file.
//   - spend: counts the bytes of the font. Refer to [sheet.spend].
func readTables(data []byte, spend func(count int) error) *trueType {
	const start, entry = 12, 16
	if len(data) < start {
		return nil
	}
	t := &trueType{tables: map[string][]byte{}, glyphs: map[int][]byte{}, codes: map[int]int{}, spend: spend}
	for i := range int(binary.BigEndian.Uint16(data[4:])) {
		at := start + i*entry
		if at+entry > len(data) {
			break
		}
		offset, size := uint64(binary.BigEndian.Uint32(data[at+8:])), uint64(binary.BigEndian.Uint32(data[at+12:]))
		if size > 0 && offset+size <= uint64(len(data)) {
			t.tables[string(data[at:at+4])] = data[offset:][:size]
		}
	}
	for name, size := range map[string]int{"head": 54, "maxp": 6, "hhea": 36} {
		if len(t.tables[name]) < size {
			return nil
		}
	}
	return t
}

// add adds an outline.
//
// Parameters:
//   - code: the code of the letter. The value 0xffff is for the parts of other letters.
//   - data: the size of all data, the number in the font, and the outline.
func (t *trueType) add(code int, data []byte) {
	if len(data) < 4 {
		return
	}
	number := int(binary.BigEndian.Uint16(data[2:]))
	size := min(max(int(binary.BigEndian.Uint16(data)), 4), len(data))
	t.glyphs[number] = data[4:size]
	if code != 0xffff {
		t.codes[code] = number
	}
	t.face = nil
}

// glyph returns the outline for a code, or nil. The size of the letters is 1.
func (t *trueType) glyph(code int) *typeface.Glyph {
	number, found := t.codes[code]
	if !found || t.failed {
		return nil
	}
	if t.face == nil {
		file := t.file()
		face, err := typeface.Open(file, 0, 1)
		if err != nil || t.spend(len(file)) != nil {
			t.failed = true
			return nil
		}
		t.face = face
	}
	return t.face.Shape(number)
}

// file makes a complete font file.
func (t *trueType) file() []byte {
	count := int(binary.BigEndian.Uint16(t.tables["maxp"][4:]))
	for number := range t.glyphs {
		count = max(count, number+1)
	}
	count = min(count, 0xffff)
	var outlines, offsets []byte
	for number := range count + 1 {
		offsets = binary.BigEndian.AppendUint32(offsets, uint32(len(outlines)))
		outlines = append(outlines, t.glyphs[number]...)
		outlines = append(outlines, make([]byte, -len(outlines)&3)...)
	}
	tables := maps.Clone(t.tables)
	tables["glyf"], tables["loca"] = outlines, offsets
	tables["head"] = slices.Clone(tables["head"])
	binary.BigEndian.PutUint16(tables["head"][50:], 1) // The offsets have 32 bits.
	tables["maxp"] = slices.Clone(tables["maxp"])
	binary.BigEndian.PutUint16(tables["maxp"][4:], uint16(count))

	names := slices.Sorted(maps.Keys(tables))
	file := binary.BigEndian.AppendUint32(nil, 0x00010000)
	file = binary.BigEndian.AppendUint16(file, uint16(len(names)))
	file = append(file, make([]byte, 6)...) // The values to search faster are not necessary.
	at := len(file) + 16*len(names)
	for _, name := range names {
		file = append(file, name...)
		file = binary.BigEndian.AppendUint32(file, 0)
		file = binary.BigEndian.AppendUint32(file, uint32(at))
		file = binary.BigEndian.AppendUint32(file, uint32(len(tables[name])))
		at += (len(tables[name]) + 3) &^ 3
	}
	for _, name := range names {
		file = append(file, tables[name]...)
		file = append(file, make([]byte, -len(file)&3)...)
	}
	return file
}

// readFont reads the header of a font.
//
// Parameters:
//   - data: the header.
//   - spend: refer to [sheet.spend].
func readFont(data []byte, spend func(count int) error) *softFont {
	const (
		usual, exact, scalable, large = 0, 20, 15, 16 // The kinds of headers.
		smallest                      = 64
	)
	if len(data) < smallest {
		return nil
	}
	number := func(at int) int { return int(binary.BigEndian.Uint16(data[at:])) }
	f := &softFont{letters: map[int]*stamp{}, resolution: shape.Pt(300, 300)}
	f.set, f.proportional = number(14), data[13] != 0
	f.style = int(data[4])<<8 | int(data[23])
	f.weight = int(int8(data[24]))
	f.typeface = int(data[26])<<8 | int(data[25])
	switch data[2] {
	case usual, exact:
		if data[2] == exact && len(data) >= smallest+4 && number(64) > 0 && number(66) > 0 {
			f.resolution = shape.Pt(float64(number(64)), float64(number(66)))
		}
		dots := func(at, extra int) float64 { return max(float64(number(at))+float64(data[extra])/256, 1) / 4 }
		f.pitch = f.resolution.X / dots(16, 40)
		f.height = dots(18, 41) * points / f.resolution.Y
	case scalable, large:
		f.pitch, f.height = usualFont.pitch, usualFont.height
		if f.outline = readSegments(data[min(72, len(data)):], data[2] == large, spend); f.outline == nil {
			return nil
		}
	default:
		return nil
	}
	return f
}

// readSegments searches for the font file in the segments of a header.
//
// Parameters:
//   - data: the segments.
//   - large: the sizes have 32 bits. If it is false, they have 16 bits.
//   - spend: refer to [sheet.spend].
func readSegments(data []byte, large bool, spend func(count int) error) *trueType {
	for len(data) >= 6 || !large && len(data) >= 4 {
		name, size := string(data[:2]), 0
		if large {
			size, data = int(binary.BigEndian.Uint32(data[2:])), data[6:]
		} else {
			size, data = int(binary.BigEndian.Uint16(data[2:])), data[4:]
		}
		size = min(size, len(data))
		if name == "GT" {
			return readTables(data[:size], spend)
		}
		data = data[size:]
	}
	return nil
}

// addLetter adds a letter to a font.
//
// Parameters:
//   - code: the code of the letter.
//   - data: the header and the shape.
func (f *softFont) addLetter(code int, data []byte) {
	const picture, outline, header = 4, 15, 16
	if len(data) < 4 || data[1] != 0 { // The older letters in many parts are not available.
		return
	}
	number := func(at int) int { return int(int16(binary.BigEndian.Uint16(data[at:]))) }
	switch {
	case data[0] == outline && f.outline != nil:
		f.outline.add(code, data[min(2+int(data[2]), len(data)):])
	case data[0] == picture && f.outline == nil && len(data) >= header:
		width, height := number(10), number(12)
		if width < 0 || height < 0 || width*height > 1<<26 {
			return
		}
		size := (width + 7) / 8 * height
		bits := data[header:]
		if data[3] == 2 {
			bits = unpackStamp(bits, width, height)
		}
		if len(bits) < size {
			if size > 1<<20 {
				return
			}
			bits = append(slices.Clone(bits), make([]byte, size-len(bits))...)
		}
		f.letters[code] = newStamp(bits, width, height, number(6), number(8), float64(number(14))/4)
	}
}

// unpackStamp decompresses the dots of a letter. Each row has the number of its copies, and then the lengths of white and black parts.
//
// Parameters:
//   - data: the compressed dots.
//   - width, height: the size.
func unpackStamp(data []byte, width, height int) []byte {
	stride := (width + 7) / 8
	if width == 0 || stride*height > 1<<22 {
		return nil
	}
	bits := make([]byte, stride*height)
	for y := 0; y < height && len(data) > 0; {
		copies := int(data[0]) + 1
		data = data[1:]
		row := bits[y*stride:][:stride]
		for x, dark := 0, false; x < width && len(data) > 0; dark = !dark {
			for end := min(x+int(data[0]), width); x < end; x++ {
				if dark {
					row[x/8] |= 0x80 >> (x % 8)
				}
			}
			data = data[1:]
		}
		for y++; copies > 1 && y < height; copies-- {
			copy(bits[y*stride:], row)
			y++
		}
	}
	return bits
}

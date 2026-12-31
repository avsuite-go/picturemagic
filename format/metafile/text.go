// Copyright 1999 ImageMagick Studio LLC, a non-profit organization dedicated to making software imaging solutions freely
// available.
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

package metafile

import (
	"math"
	"slices"
	"strings"

	"github.com/avsuite-go/picturemagic/draw"
	"github.com/avsuite-go/picturemagic/internal/charset"
)

// These bits tell which part of a text is at its position.
const (
	updatePosition = 1 // The text starts at the current position and moves it.
	alignRight     = 2
	alignCenter    = 6
	alignBottom    = 8
	alignBaseline  = 24
)

// These bits are the options of a text.
const (
	opaqueText  = 2
	clippedText = 4
	glyphText   = 0x10 // The text has the numbers of letters in the font.
	smallText   = 0x200
	pairedText  = 0x2000 // Each letter has a distance in two directions.
)

// symbolSet is the character set of a font with symbols.
const symbolSet = 2

// substitutes has lists of similar fonts for the usual fonts of Windows. The first list is for fonts that are not known.
var substitutes = []struct {
	names []string
	list  string
}{
	{nil, "Times New Roman, Times, Liberation Serif, Nimbus Roman, FreeSerif, DejaVu Serif"},
	{[]string{"arial", "helvetica", "sans", "segoe", "calibri", "tahoma", "verdana", "news gothic", ".sf"},
		"Arial, Helvetica, Liberation Sans, Nimbus Sans, FreeSans, DejaVu Sans"},
	{[]string{"courier", "fixed", "terminal", "consolas", "lucida console", "modern", "system"},
		"Courier New, Courier, Liberation Mono, Nimbus Mono PS, FreeMono, DejaVu Sans Mono"},
}

// families returns the name of the font and then the names of similar fonts, because a computer can be without the fonts of Windows.
func (f *font) families() string {
	name, list := strings.ToLower(f.name), substitutes[f.kind].list
	for _, s := range substitutes {
		if slices.ContainsFunc(s.names, func(start string) bool { return strings.HasPrefix(name, start) }) {
			list = s.list
		}
	}
	switch {
	case f.isSymbol(): // The text has the usual numbers of the symbols, and the fonts of Windows have different numbers.
		return "FreeSerif, DejaVu Sans, Standard Symbols PS, " + list
	case f.name == "":
		return list
	}
	return "'" + strings.ReplaceAll(f.name, "'", "") + "', " + list
}

// kindOf returns the index in the list of similar fonts for the type of the letters.
//
// Parameters:
//   - family: the byte with the width and the type of the letters. The type is in the higher bits.
func kindOf(family byte) int {
	const swiss, modern = 2, 3 // These are the names in Windows.
	switch family >> 4 {
	case swiss:
		return 1
	case modern:
		return 2
	}
	return 0
}

// charsets has the name of each character set of Windows.
var charsets = map[byte]string{0: "cp1252", 1: "cp1252", 161: "cp1253", 162: "cp1254", 163: "cp1258", 177: "cp1255", 178: "cp1256",
	186: "cp1257", 204: "cp1251", 222: "cp874", 238: "cp1250"}

// wingdings has the usual symbols of the font "Wingdings".
var wingdings = map[rune]rune{'J': '☺', 'L': '☹', 'l': '●', 'n': '■', 'o': '□', 'q': '❑', 'u': '◆', 'v': '❖', 0x9f: '•', 0xa7: '▪',
	0xa8: '◻', 0xd8: '➢', 0xe0: '→', 0xdf: '←', 0xe8: '➔', 0xfb: '✗', 0xfc: '✓', 0xfd: '☒', 0xfe: '☑'}

// isSymbol tells if the bytes of a text are the numbers of symbols.
func (f *font) isSymbol() bool {
	return f.charset == symbolSet || strings.EqualFold(f.name, "Symbol") || strings.HasPrefix(strings.ToLower(f.name), "wingdings")
}

// decode returns the characters of a text with one byte for each character.
func (f *font) decode(text []byte) []rune {
	if f.isSymbol() {
		return charset.Decode(text, "")
	}
	return charset.Decode(text, charsets[f.charset])
}

// symbols replaces the numbers of symbols with the usual characters.
func (f *font) symbols(text []rune) []rune {
	if !f.isSymbol() {
		return text
	}
	result := make([]rune, len(text))
	for i, c := range text {
		if c >= 0xf000 && c <= 0xf0ff { // Windows has the symbols at these positions.
			c -= 0xf000
		}
		result[i] = c
		if strings.HasPrefix(strings.ToLower(f.name), "wingdings") {
			if symbol, found := wingdings[c]; found {
				result[i] = symbol
			}
		} else if n := int(c) - ' '; n >= 0 && n < len(charset.Symbols) {
			result[i] = charset.Symbols[n]
		}
	}
	return result
}

// writing has the parameters of a text.
type writing struct {
	at       draw.Point
	text     []rune
	advances []float64 // The distance to the next letter for each letter, in units of the file. It can be empty.
	options  uint32
	box      rectangle // For the options with an area.
}

// textFrame is the coordinate system of a text on the image.
type textFrame struct {
	origin  draw.Point // The position in the file.
	along   draw.Point // The direction of the text, with the length 1.
	advance float64    // The number of pixels for a unit of the file in this direction.
	em      float64    // The size of the letters in pixels.
	stretch float64    // The change of the width of the letters.
	size    draw.Metrics
}

// at returns a position on the image.
//
// Parameters:
//   - x, y: the distance from the origin along the text and at a right angle to it.
func (f *textFrame) at(x, y float64) draw.Point {
	return draw.Point{X: f.origin.X + float64(f.along.X*x) - float64(f.along.Y*y), Y: f.origin.Y + float64(f.along.Y*x) + float64(f.along.X*y)}
}

// box returns the outline of an area in the coordinate system of the text.
func (f *textFrame) box(left, top, right, bottom float64) outline {
	return polygon([]draw.Point{f.at(left, top), f.at(right, top), f.at(right, bottom), f.at(left, bottom)}, true)
}

// measure returns the size of a text.
//
// Parameters:
//   - text: the text.
//   - em: the size of the letters in pixels.
func (p *player) measure(text string, em float64) (draw.Metrics, error) {
	if p.Typesetter == nil {
		return draw.Metrics{}, draw.ErrText
	}
	s := draw.NewSettings()
	s.Typesetter = p.Typesetter
	s.Text.Family, s.Text.Weight, s.Text.Size = p.font.families(), p.font.thickness(), em
	if p.font.italic {
		s.Text.Style = "italic"
	}
	return p.Typesetter.Measure(text, &s)
}

// thickness returns the weight of the letters.
func (f *font) thickness() int {
	if f.weight <= 0 {
		return 400
	}
	return min(f.weight, 900)
}

// newFrame calculates the coordinate system of a text at a position on the image.
func (p *player) newFrame(origin draw.Point) (f textFrame, err error) {
	a := p.matrix()
	turn := math.Atan2(p.world.RX, p.world.SX) // The letters are never mirrored, but the file can turn them.
	if a.SX*a.SY < 0 {
		turn = -turn
	}
	sin, cos := math.Sincos(turn - float64(p.font.angle*(math.Pi/180)))
	horizontal, vertical := math.Hypot(a.SX, a.RX), math.Hypot(a.SY, a.RY)
	f = textFrame{origin: origin, along: draw.Point{X: cos, Y: sin}, advance: horizontal, stretch: 1}
	if math.Abs(sin) > math.Abs(cos) {
		f.advance = vertical
	}
	const probe, usual, largest = 100, 12, 1e5
	switch height := p.font.height; {
	case height < 0:
		f.em = -height * vertical
	case height > 0: // The height includes the space above and below the letters.
		size, err := p.measure("x", probe)
		if err != nil {
			return f, err
		}
		f.em = height * vertical * probe / max(size.Ascent-size.Descent, 1)
	default:
		f.em = usual * vertical
	}
	if f.em = min(f.em, largest); !(f.em > 0) {
		return f, nil
	}
	if f.size, err = p.measure("x", f.em); err != nil || p.font.width == 0 {
		return f, err
	}
	const letters = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"
	const symbolWidth, least, most = 0.6, 0.05, 20
	mean := symbolWidth * f.em
	if !p.font.isSymbol() {
		size, err := p.measure(letters, f.em)
		if err != nil {
			return f, err
		}
		mean = size.Width / float64(len(letters))
	}
	if mean > 0 {
		f.stretch = min(max(math.Abs(p.font.width)*horizontal/mean, least), most)
	}
	return f, nil
}

// write draws a text.
func (p *player) write(w writing) error {
	if w.options&opaqueText != 0 {
		p.area([]rectangle{p.device(w.box)}, &brush{color: p.backColor})
	}
	if w.options&glyphText != 0 || len(w.text) == 0 {
		return nil
	}
	if p.align&updatePosition != 0 {
		w.at = p.place
	}
	f, err := p.newFrame(p.matrix().Apply(w.at))
	if err != nil || f.em == 0 {
		return err
	}
	if w.options&clippedText != 0 {
		old := p.clip
		p.limit([]rectangle{p.device(w.box)})
		defer func() { p.setClip(old) }()
	}
	text := p.font.symbols(w.text)
	positions, err := p.positions(text, w.advances, &f)
	if err != nil {
		return err
	}
	width := positions[len(text)]
	switch p.align & alignCenter {
	case alignCenter:
		f.origin = f.at(-width/2, 0)
	case alignRight:
		f.origin = f.at(-width, 0)
	}
	switch p.align & alignBaseline {
	case 0:
		f.origin = f.at(0, f.size.Ascent)
	case alignBottom:
		f.origin = f.at(0, f.size.Descent)
	}
	if !p.isTransparent && w.options&opaqueText == 0 {
		old := p.brush
		p.brush = &brush{color: p.backColor}
		p.paint(f.box(0, -f.size.Ascent, width, -f.size.Descent), true, false)
		p.brush = old
	}
	p.letters(text, positions, len(w.advances) > 0, &f)
	if p.align&updatePosition != 0 && f.advance > 0 {
		p.place.X += width / f.advance
	}
	return nil
}

// positions returns the distance of each letter from the start of the text, and the width of the text.
//
// Parameters:
//   - text: the text.
//   - advances: the distances in the file.
//   - f: the coordinate system.
func (p *player) positions(text []rune, advances []float64, f *textFrame) ([]float64, error) {
	result := make([]float64, len(text)+1)
	if len(advances) < len(text) {
		size, err := p.measure(string(text), f.em)
		result[len(text)] = size.Width * f.stretch
		return result, err
	}
	for i := range text {
		result[i+1] = result[i] + float64(advances[i]*f.advance)
	}
	return result, nil
}

// quoted puts a backslash before the characters that have a special function in quotation marks.
var quoted = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\x00", "", "\r", " ", "\n", " ")

// letters draws the letters of a text and the lines below and through them.
//
// Parameters:
//   - text: the text.
//   - positions: the distance of each letter from the start, and the width.
//   - separate: each letter has its own position.
//   - f: the coordinate system. Its origin is on the baseline.
func (p *player) letters(text []rune, positions []float64, separate bool, f *textFrame) {
	width := positions[len(text)]
	if p.isPath || p.operation == noChange || !p.begin(f.box(0, -f.size.Ascent, width, -f.size.Descent), 0) {
		return
	}
	p.line("fill \"%s\"\nstroke none\nfont-family \"%s\"\nfont-size %s\nfont-weight %d", p.textColor.name(p.palette), quoted.Replace(p.font.families()),
		number(f.em*pointsInInch/drawingDensity), p.font.thickness())
	if p.font.italic {
		p.line("font-style italic")
	}
	if f.along.Y == 0 && f.along.X > 0 && f.stretch == 1 {
		p.line("translate %s", position(f.origin))
	} else {
		precise := func(v float64) string { return strings.ReplaceAll(position(draw.Point{X: v * 1000}), ",0", "e-3") }
		p.line("affine %s,%s,%s,%s,%s", precise(f.along.X*f.stretch), precise(-f.along.Y),
			precise(f.along.Y*f.stretch), precise(f.along.X), position(f.origin))
	}
	if !separate {
		p.line("text 0,0 \"%s\"", quoted.Replace(string(text)))
	} else {
		for i, c := range text {
			if c > ' ' {
				p.line("text %s,0 \"%s\"", number(positions[i]/f.stretch), quoted.Replace(string(c)))
			}
		}
	}
	line := func(y float64) { // The usual positions are fractions of the size of the letters.
		half := max(f.em/40, 0.5)
		p.line("rectangle 0,%s %s,%s", number(y-half), number(width/f.stretch), number(y+half))
	}
	if p.font.underline {
		line(f.em * 0.12)
	}
	if p.font.strike {
		line(-f.em * 0.25)
	}
	p.end()
}

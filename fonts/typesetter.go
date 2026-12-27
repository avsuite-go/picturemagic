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

// Changed: ported to Go from RenderType and RenderFreetype in MagickCore/annotate.c in ImageMagick 7.1.2-39.

package fonts

import (
	"errors"
	"fmt"
	"math"
	"os"
	"strings"

	"github.com/avsuite-go/imagelibs/freetype"
	"github.com/avsuite-go/picturemagic/draw"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/internal/letters"
	"github.com/avsuite-go/picturemagic/internal/number"
)

// These are the errors of a [Typesetter].
var (
	ErrRead     = errors.New("unable to read font")
	ErrEncoding = errors.New("unrecognized font encoding")
)

// maxFaces is the number of fonts that a [Typesetter] keeps open.
const maxFaces = 8

// Typesetter measures and draws texts with the fonts of the computer. It is a [draw.Typesetter].
//
// Do not use a Typesetter in two goroutines at the same time.
type Typesetter struct {
	// Catalog has the fonts with a name. The value nil selects [Default], which the typesetter uses only if a text does not give a file.
	Catalog *Catalog
	// Read returns the contents of a font file. The value nil selects [os.ReadFile].
	Read func(path string) ([]byte, error)
	// Fixed is the font file for all texts that do not give a file. The value is usually empty.
	Fixed string
	// Warn gets the problems that do not stop the typesetter. It can be nil.
	Warn func(error)

	faces  []*face // The fonts that are open. The last one is the font that the typesetter used last.
	warned map[string]bool
}

// warn reports a problem one time.
func (t *Typesetter) warn(format string, args ...any) {
	err := fmt.Errorf(format, args...)
	if t.Warn == nil || t.warned[err.Error()] {
		return
	}
	if t.warned == nil {
		t.warned = map[string]bool{}
	}
	t.warned[err.Error()] = true
	t.Warn(err)
}

// source is a font file.
type source struct {
	path, metrics string
	index         int
	encoding      string
}

// exists tells if a name is the name of a file.
func exists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// find selects the font for a text.
//
// Parameters:
//   - o: the settings of the text.
func (t *Typesetter) find(o *draw.TextSettings) (source, error) {
	usual := source{path: o.Font, encoding: o.Encoding}
	if name, found := strings.CutPrefix(o.Font, "@"); found {
		usual.path = name
		if open := strings.LastIndexByte(name, '['); open >= 0 && strings.HasSuffix(name, "]") && !exists(name) {
			usual.path, usual.index = name[:open], number.ParseInteger(name[open+1:])
		}
		return usual, nil
	}
	if o.Font != "" && exists(o.Font) {
		return usual, nil
	}
	if t.Catalog == nil {
		t.Catalog = Default()
	}
	f := t.named(o)
	if t.Fixed != "" && exists(t.Fixed) {
		usual.path = t.Fixed
		return usual, nil
	}
	if f == nil {
		if f, _ = t.Catalog.Family("", o); f == nil {
			f = t.Catalog.First()
		}
	}
	if f != nil && f.Glyphs == "" && !strings.EqualFold(o.Font, f.Name) {
		f = t.Catalog.First()
	}
	if f == nil || f.Glyphs == "" {
		return usual, fmt.Errorf("%w '%s': there is no font with this name, and no usual font", ErrRead, o.Font)
	}
	return source{path: f.Glyphs, metrics: f.Metrics, index: f.Index, encoding: f.Encoding}, nil
}

// named returns the font with the name or the family that a text gives, or nil.
//
// Parameters:
//   - o: the settings of the text.
func (t *Typesetter) named(o *draw.TextSettings) *Font {
	if o.Font != "" {
		if f := t.Catalog.Find(o.Font); f != nil {
			return f
		}
		t.warn("%w '%s'", ErrRead, o.Font)
	}
	if o.Family == "" {
		return nil
	}
	family := func(name string) *Font {
		f, replaced := t.Catalog.Family(name, o)
		if replaced {
			t.warn("font substitution required '%s'", f.Family)
		}
		return f
	}
	if !strings.ContainsAny(o.Family, ",'\"") {
		if f := family(o.Family); f != nil {
			return f
		}
	}
	for _, name := range families(o.Family) {
		if f := family(name); f != nil && strings.EqualFold(f.Family, name) {
			return f
		}
	}
	t.warn("%w '%s'", ErrRead, o.Family)
	return nil
}

// families returns the names of a list, such as "'Noto Sans', serif". A name can be in quotation marks.
func families(list string) []string {
	var names []string
	for {
		list = strings.TrimLeft(list, ", \t\r\n\v\f")
		if list == "" {
			return names
		}
		var name string
		if quote := list[:1]; quote == "'" || quote == `"` {
			name, list, _ = strings.Cut(list[1:], quote)
		} else {
			name, list, _ = strings.Cut(list, ",")
			name = strings.TrimSpace(name)
		}
		names = append(names, name)
	}
}

// face is an open font at one size.
type face struct {
	*freetype.Font
	source
	size  scale
	units freetype.SizeMetrics

	cells map[freetype.LoadOptions]map[int]cell // The glyphs that the face measured at this size.
}

// scale is the size of a font.
type scale struct {
	points int64 // The size in 1/64 point.
	x, y   int   // The resolution.
}

// cell is the size of a glyph in 1/64 pixel.
type cell struct {
	advance int64
	box     freetype.Box
}

// encodings has the encodings by their names in ImageMagick, in lowercase letters.
var encodings = map[string]freetype.Encoding{
	"adobecustom": freetype.EncodingAdobeCustom, "adobeexpert": freetype.EncodingAdobeExpert,
	"adobestandard": freetype.EncodingAdobeStandard, "appleroman": freetype.EncodingAppleRoman, "big5": freetype.EncodingBig5,
	"gb2312": freetype.EncodingPRC, "johab": freetype.EncodingJohab, "latin-1": freetype.EncodingLatin1,
	"sjiscode": freetype.EncodingSJIS, "symbol": freetype.EncodingSymbol, "wansung": freetype.EncodingWansung,
}

// open returns the font of a text at its size.
//
// Parameters:
//   - s: the settings of the text.
func (t *Typesetter) open(s *draw.Settings) (*face, error) {
	from, err := t.find(&s.Text)
	if err != nil {
		return nil, err
	}
	f, err := t.load(from)
	if err != nil {
		return nil, err
	}
	return f, f.resize(&s.Text)
}

// load opens a font file. If the typesetter used the font before, it does not read the file again.
func (t *Typesetter) load(from source) (*face, error) {
	for i, f := range t.faces {
		if f.source == from {
			t.faces = append(append(t.faces[:i:i], t.faces[i+1:]...), f)
			return f, nil
		}
	}
	read := t.Read
	if read == nil {
		read = os.ReadFile
	}
	data, err := read(from.path)
	if err != nil {
		return nil, fmt.Errorf("%w '%s': %w", ErrRead, from.path, err)
	}
	font, err := freetype.Open(data, from.index)
	if err != nil {
		return nil, fmt.Errorf("%w '%s': %w", ErrRead, from.path, err)
	}
	if from.metrics != "" {
		if data, err := read(from.metrics); err == nil {
			_ = font.Attach(data) // Without the metrics, the font is also usable.
		}
	}
	if font.SelectEncoding(freetype.EncodingUnicode) != nil && len(font.Info().Charmaps) > 0 {
		font.SetCharmap(font.Info().Charmaps[0])
	}
	if from.encoding != "" { // An unknown name selects Unicode, but this must then be in the font.
		encoding, known := encodings[strings.ToLower(from.encoding)]
		if !known {
			encoding = freetype.EncodingUnicode
		}
		if err := font.SelectEncoding(encoding); err != nil {
			return nil, fmt.Errorf("%w '%s'", ErrEncoding, from.encoding)
		}
	}
	f := &face{Font: font, source: from, size: scale{points: -1}}
	if len(t.faces) == maxFaces {
		t.faces = t.faces[1:]
	}
	t.faces = append(t.faces, f)
	return f, nil
}

// integer removes the fraction of a number and limits it to 32 bits.
func integer(v float64) int64 {
	if v != v {
		return 0
	}
	return int64(max(math.MinInt32, min(v, math.MaxInt32)))
}

// resize selects the size of the letters.
//
// Parameters:
//   - o: the settings of the text.
func (f *face) resize(o *draw.TextSettings) error {
	size := scale{points: integer(64 * o.Size), x: 72, y: 72}
	if o.Density != "" {
		v, flags := geometry.Parse(o.Density)
		if flags.Has(geometry.HasWidth) {
			size.x = int(max(0, integer(v.Rho)))
		}
		size.y = size.x
		if flags.Has(geometry.HasHeight) {
			size.y = int(max(0, integer(v.Sigma)))
		}
	}
	if size == f.size {
		return nil
	}
	f.cells = map[freetype.LoadOptions]map[int]cell{}
	f.size.points = -1
	units, err := f.SetSize(size.points, size.points, size.x, size.y)
	if err != nil {
		return fmt.Errorf("%w '%s': %w", ErrRead, f.path, err)
	}
	f.size, f.units = size, units
	return nil
}

// metrics returns the properties of the font at the current size.
func (f *face) metrics() draw.Metrics {
	units, info := &f.units, f.Info()
	m := draw.Metrics{
		Ascent: float64(units.Ascender) / 64, Descent: float64(units.Descender) / 64, Height: float64(units.Height) / 64,
		MaxAdvance: max(0, float64(units.MaxAdvance)/64), Em: draw.Point{X: float64(units.XPPEM), Y: float64(units.YPPEM)},
	}
	if units.Ascender == 0 {
		if m.Ascent = m.Em.Y; units.Descender == 0 {
			m.Descent = m.Em.Y / -3.5
		}
	}
	m.Bottom = m.Descent
	m.Right, m.Top = m.Ascent+m.Descent, m.Ascent+m.Descent
	factor := m.Em.X * number.Reciprocal(float64(info.UnitsPerEM))
	m.UnderlinePosition, m.UnderlineWidth = float64(info.UnderlinePosition)*factor, float64(info.UnderlineThickness)*factor
	return m
}

// options returns the method to load a glyph.
//
// Parameters:
//   - s: the settings of the text.
//   - pictures: use the pictures in the font.
func options(s *draw.Settings, pictures bool) freetype.LoadOptions {
	o := freetype.LoadOptions{NoBitmap: !pictures, NoHinting: s.Text.Unhinted, Target: freetype.TargetLight}
	if s.Text.Jagged {
		o.Target = freetype.TargetMono
	}
	return o
}

// maxAdvance is the largest width of a letter that the C library accepts for an independent glyph.
const maxAdvance = 0x8000 * 64

// load loads a glyph.
//
// Parameters:
//   - glyph: the number of the glyph.
//   - o: the method.
func (f *face) glyph(glyph int, o freetype.LoadOptions) *freetype.Glyph {
	g, err := f.Load(glyph, o)
	if err != nil {
		return nil
	}
	return g
}

// measure returns the size of a glyph.
//
// Parameters:
//   - glyph: the number of the glyph.
//   - o: the method.
func (f *face) measure(glyph int, o freetype.LoadOptions) cell {
	cells := f.cells[o]
	if cells == nil {
		cells = map[int]cell{}
		f.cells[o] = cells
	}
	c, found := cells[glyph]
	if !found {
		if g := f.glyph(glyph, o); g != nil {
			c.advance = g.Advance.X
			if isUsable(g) {
				if box, err := g.Outline.Box(); err == nil {
					c.box = box
				}
			}
		}
		cells[glyph] = c
	}
	return c
}

// isUsable tells if the C library can make an independent glyph.
func isUsable(g *freetype.Glyph) bool { return max(g.Advance.X, -g.Advance.X) < maxAdvance }

// place is a glyph in a line.
type place struct {
	glyph   int
	advance int64 // The distance to the next glyph in 1/64 pixel.
	space   bool  // The character is a space.
}

// layout selects the glyphs for a line. The port has no shaping. Thus each character has one glyph.
//
// Parameters:
//   - line: the text.
//   - o: the method to load the glyphs.
//   - fromRight: the text has the direction from right to left.
func (f *face) layout(line string, o freetype.LoadOptions, fromRight bool) []place {
	line = letters.Correct(line)
	places := make([]place, 0, len(line))
	last := 0
	for _, c := range line {
		glyph := f.GlyphIndex(uint32(c))
		if glyph != 0 && last != 0 && f.Info().HasKerning {
			distance := f.Kerning(last, glyph).X
			if fromRight {
				distance = -distance
			}
			places[len(places)-1].advance += distance
		}
		places = append(places, place{glyph: glyph, advance: f.measure(glyph, o).advance, space: letters.IsSpace(c)})
		last = glyph
	}
	return places
}

// walk calls a function for each glyph of a line, and calculates the size of the line.
//
// Parameters:
//   - line: the text.
//   - s: the settings.
//   - o: the method to load the glyphs.
//   - fromRight: the text has the direction from right to left.
//   - visit: gets the number of the glyph and its position. It can be nil.
func (f *face) walk(line string, s *draw.Settings, o freetype.LoadOptions, fromRight bool,
	visit func(glyph int, at freetype.Vector) error) (draw.Metrics, error) {
	m := f.metrics()
	if _, first := f.FirstChar(); line == "" || first == 0 {
		return m, nil
	}
	places := f.layout(line, o, fromRight)
	missing := f.GlyphIndex(' ')
	var x, width int64
	last, inSpace := 0, false
	for i, p := range places {
		if p.glyph == 0 {
			p.glyph = missing
		}
		if p.glyph != 0 && last != 0 {
			x += integer(64 * s.Text.Kerning)
		}
		// The C program compares 1/64 pixels with the pixels of the font here.
		box := f.measure(p.glyph, o).box
		for _, side := range []struct {
			limit *float64
			value int64
			sign  float64
		}{{&m.Left, box.XMin, -1}, {&m.Bottom, box.YMin, -1}, {&m.Right, box.XMax, 1}, {&m.Top, box.YMax, 1}} {
			if v := float64(side.value); side.value != 0 && v*side.sign > *side.limit*side.sign {
				*side.limit = v
			}
		}
		if visit != nil {
			if err := visit(p.glyph, freetype.Vector{X: x}); err != nil {
				return m, err
			}
		}
		switch {
		case math.Abs(s.Text.WordSpace) >= 1e-12 && p.space && !inSpace:
			x += integer(64 * s.Text.WordSpace)
		case i == len(places)-1:
			x += max(p.advance, box.XMax)
		default:
			x += p.advance
		}
		width = max(width, x)
		last, inSpace = p.glyph, p.space
	}
	m.Left, m.Bottom, m.Right, m.Top = m.Left/64, m.Bottom/64, m.Right/64, m.Top/64
	m.End.X, m.Width = float64(x)/64, math.Ceil(float64(width)/64)
	return m, nil
}

// Measure returns the size of a line. Refer to [draw.Typesetter].
func (t *Typesetter) Measure(line string, s *draw.Settings) (draw.Metrics, error) {
	f, err := t.open(s)
	if err != nil {
		return draw.Metrics{}, err
	}
	return f.walk(line, s, options(s, false), false, nil)
}

// Render gives the pictures of the letters of a line. Refer to [draw.Typesetter].
func (t *Typesetter) Render(line string, s *draw.Settings, put func(*draw.Letter) error) error {
	f, err := t.open(s)
	if err != nil {
		return err
	}
	stroked := s.Stroke.Alpha != 0 || s.StrokePattern != nil
	o := options(s, true)
	matrix := freetype.Matrix{
		XX: integer(65536*s.Affine.SX + 0.5), XY: integer(-65536*s.Affine.RY + 0.5),
		YX: integer(-65536*s.Affine.RX + 0.5), YY: integer(65536*s.Affine.SY + 0.5),
	}
	fromRight := s.Text.Direction == "righttoleft" || s.Text.Direction == "rtl"
	_, err = f.walk(line, s, o, fromRight, func(glyph int, at freetype.Vector) error {
		g := f.glyph(glyph, o)
		if g == nil || !isUsable(g) {
			return nil
		}
		letter := &draw.Letter{}
		if stroked {
			letter.Outline = outline(&g.Outline, at)
		}
		g.Transform(matrix, at.Transform(&matrix))
		picture, err := g.Render(false)
		if err != nil {
			return nil // The C program also continues with the next letter.
		}
		letter.X, letter.Y = float64(picture.Left), -float64(picture.Top)
		if g.Bitmap != nil { // The transformation did not move this picture.
			letter.X += float64(at.X) / 64
		}
		letter.Width, letter.Height, letter.Levels, letter.Pix = picture.Width, picture.Height, picture.Levels, picture.Pix
		return put(letter)
	})
	return err
}

// tracer writes an outline as a path. It is a [freetype.Sink].
type tracer struct {
	strings.Builder
	x, y float64 // The position of the glyph.
}

// point writes a letter for the type of the line, and some points.
func (t *tracer) point(kind byte, points ...freetype.Vector) {
	t.WriteByte(kind)
	for i, p := range points {
		if i > 0 {
			t.WriteByte(' ')
		}
		t.WriteString(number.Format(t.x+float64(p.X)/64, 6))
		t.WriteByte(',')
		t.WriteString(number.Format(t.y-float64(p.Y)/64, 6))
	}
}

// MoveTo starts a contour.
func (t *tracer) MoveTo(to freetype.Vector) { t.point('M', to) }

// LineTo adds a line.
func (t *tracer) LineTo(to freetype.Vector) { t.point('L', to) }

// ConicTo adds a curve of the second degree.
func (t *tracer) ConicTo(control, to freetype.Vector) { t.point('Q', control, to) }

// CubicTo adds a curve of the third degree.
func (t *tracer) CubicTo(control1, control2, to freetype.Vector) {
	t.point('C', control1, control2, to)
}

// outline returns the path for an outline.
//
// Parameters:
//   - o: the outline.
//   - at: the position of the glyph.
func outline(o *freetype.Outline, at freetype.Vector) string {
	if len(o.Points) == 0 || len(o.Contours) == 0 {
		return ""
	}
	t := &tracer{x: float64(at.X) / 64, y: -float64(at.Y) / 64}
	if o.Decompose(t) != nil {
		return ""
	}
	return t.String()
}

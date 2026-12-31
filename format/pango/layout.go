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

// Changed: ported to Go from coders/pango.c in ImageMagick 7.1.2-39, with the layout of the library Pango.

package pango

import (
	"math"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/avsuite-go/picturemagic/draw"
)

// run is a part of a line whose letters have the same properties.
type run struct {
	piece
	*font
	x, width float64 // In pixels, from the start of the line.
}

// row is a line of the text.
type row struct {
	runs            []run
	indent, width   float64 // The width is without the indentation and without the spaces at the end.
	ascent, descent float64 // The two are positive if the letters are at the usual position.
	last            bool    // It is the last row of its paragraph.
}

// font is a style with its size in pixels.
type font struct {
	settings draw.Settings
	draw.Metrics
	rise, spacing, blank float64          // In pixels. The last one is the width of a space.
	widths               map[rune]float64 // The width of each letter, for the search of a line end.
}

// ellipsis replaces the letters that do not fit.
const ellipsis = "…"

// layout puts the letters in rows.
type layout struct {
	base          draw.Settings
	scale         float64 // The number of pixels in a point.
	width, height float64 // The size in pixels, or 0 if there is no limit.
	indent        float64 // In pixels.
	between       float64 // The additional distance between two rows.
	byLetter      bool    // A line can end after each letter.
	byWord        bool    // A line can end after a word.
	justify       bool
	ellipsize     string // The position of the ellipsis: "start", "middle", "end", or an empty text.
	align         string // "left", "center" or "right".

	fonts map[*style]*font
	lines []row
}

// font returns the font of a style.
func (l *layout) font(s *style) (*font, error) {
	if f := l.fonts[s]; f != nil {
		return f, nil
	}
	f := &font{settings: l.base, widths: map[rune]float64{}}
	points := s.size * s.scale
	text := &f.settings.Text
	text.Font, text.Family, text.Style, text.Stretch, text.Weight, text.Size = "", families(s.family), s.slant, s.stretch, s.weight, points
	f.rise, f.spacing = (s.rise+s.raised*s.size)*l.scale, s.spacing*l.scale
	text.Kerning = f.spacing
	size, err := l.base.Typesetter.Measure(" ", &f.settings)
	if err != nil {
		return nil, err
	}
	f.Metrics, f.blank = size, size.End.X
	l.fonts[s] = f
	return f, nil
}

// length returns the width of a text in pixels. The space at its end makes sure that the last letter has its usual width.
//
// Parameters:
//   - text: the text.
//   - f: the font.
func (l *layout) length(text string, f *font) (float64, error) {
	if text == "" {
		return 0, nil
	}
	size, err := l.base.Typesetter.Measure(text+" ", &f.settings)
	return size.End.X - f.blank, err
}

// letter returns the width of a letter.
func (l *layout) letter(c rune, f *font) (w float64, err error) {
	w, found := f.widths[c]
	if !found {
		if w, err = l.length(string(c), f); err != nil {
			return 0, err
		}
		f.widths[c] = w
	}
	return w, nil
}

// set puts all paragraphs in rows.
func (l *layout) set(pieces []piece) error {
	paragraph := []piece{}
	for i, p := range pieces {
		p.text = strings.NewReplacer("\r\n", "\n", "\r", "\n", "\u2029", "\n", "\x00", "").Replace(p.text)
		for {
			before, after, found := strings.Cut(p.text, "\n")
			paragraph = append(paragraph, piece{before, p.style})
			if !found {
				break
			}
			if err := l.paragraph(paragraph); err != nil {
				return err
			}
			paragraph, p.text = paragraph[:0], after
		}
		if i == len(pieces)-1 {
			return l.paragraph(paragraph)
		}
	}
	return nil
}

// limit returns the largest number of rows for a paragraph with an ellipsis. The first paragraph has a minimum of one row.
//
// Parameters:
//   - height: the height of a row.
func (l *layout) limit(height float64) int {
	if l.ellipsize == "" || l.width == 0 {
		return math.MaxInt
	}
	if l.height == 0 || height <= 0 {
		return 1
	}
	used := 0.0
	for _, r := range l.lines {
		used += r.ascent + r.descent + l.between
	}
	rows := int((l.height - used) / height)
	if len(l.lines) == 0 {
		return max(1, rows)
	}
	return max(0, rows)
}

// breakable tells if a line can end between two letters.
//
// Parameters:
//   - before, after: the letters.
func breakable(before, after rune) bool {
	if unicode.IsSpace(after) || before == '\u00a0' {
		return false
	}
	wide := func(c rune) bool {
		return unicode.In(c, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul)
	}
	return unicode.IsSpace(before) || before == '-' && unicode.IsLetter(after) || before == '\u200b' ||
		wide(before) && (wide(after) || unicode.IsLetter(after)) || wide(after) && unicode.IsLetter(before)
}

// place is a position in a paragraph.
type place struct{ piece, offset int }

// paragraph puts a paragraph in rows.
func (l *layout) paragraph(pieces []piece) error {
	height := 0.0
	for _, p := range pieces {
		f, err := l.font(p.style)
		if err != nil {
			return err
		}
		height = max(height, f.Ascent-f.Descent)
	}
	limit, first := l.limit(height), true
	if limit == 0 {
		return nil
	}
	for start := (place{}); ; first = false {
		indent := max(l.indent, 0)
		if !first {
			indent = max(-l.indent, 0)
		}
		end := place{len(pieces), 0}
		if l.width > 0 && limit > 1 {
			var err error
			if end, err = l.end(pieces, start, l.width-indent); err != nil {
				return err
			}
		}
		part := between(pieces, start, end)
		r := row{indent: indent, last: end.piece == len(pieces)}
		if r.last && limit == 1 && l.ellipsize != "" && l.width > 0 {
			var err error
			if part, err = l.shorten(part, l.width-indent); err != nil {
				return err
			}
		}
		if err := l.fill(&r, part); err != nil {
			return err
		}
		l.lines = append(l.lines, r)
		if r.last {
			return nil
		}
		start = end
		limit--
	}
}

// between returns the part of a paragraph between two positions. It has a minimum of one piece.
//
// Parameters:
//   - pieces: the paragraph.
//   - start, end: the positions.
func between(pieces []piece, start, end place) []piece {
	var part []piece
	for i := start.piece; i < len(pieces) && (i < end.piece || i == end.piece && end.offset > 0); i++ {
		p := pieces[i]
		if i == end.piece {
			p.text = p.text[:end.offset]
		}
		if i == start.piece {
			p.text = p.text[start.offset:]
		}
		part = append(part, p)
	}
	return part
}

// end finds the end of a row.
//
// Parameters:
//   - pieces: the paragraph.
//   - start: the start of the row.
//   - width: the largest width.
func (l *layout) end(pieces []piece, start place, width float64) (place, error) {
	var x float64
	var word place // The last position where a line can end.
	found := false
	last := rune(0)
	for i := start.piece; i < len(pieces); i++ {
		p := pieces[i]
		f, err := l.font(p.style)
		if err != nil {
			return place{}, err
		}
		from := 0
		if i == start.piece {
			from = start.offset
		}
		for j, c := range p.text[from:] {
			at := place{i, from + j}
			if last != 0 && l.byWord && breakable(last, c) {
				word, found = at, true
			}
			w, err := l.advance(c, x, f)
			if err != nil {
				return place{}, err
			}
			if x+w > width+0.01 && !unicode.IsSpace(c) && last != 0 {
				if found {
					return word, nil
				}
				if l.byLetter {
					return at, nil
				}
			}
			x, last = x+w, c
		}
	}
	return place{len(pieces), 0}, nil
}

// advance returns the distance from a letter to the next letter.
//
// Parameters:
//   - c: the letter.
//   - x: the position in the row, for tabulators.
//   - f: the font.
func (l *layout) advance(c rune, x float64, f *font) (float64, error) {
	if c == '\t' {
		return tabulator(x, f) - x, nil
	}
	return l.letter(c, f)
}

// tabulator returns the position after a tabulator. There is a stop at the width of each eight spaces.
//
// Parameters:
//   - x: the position in the row.
//   - f: the font.
func tabulator(x float64, f *font) float64 {
	stop := 8 * f.blank
	if stop <= 0 {
		return x
	}
	return (math.Floor(x/stop) + 1) * stop
}

// shorten removes letters until a text with an ellipsis fits.
//
// Parameters:
//   - pieces: the text.
//   - width: the largest width.
func (l *layout) shorten(pieces []piece, width float64) ([]piece, error) {
	type letter struct {
		c     rune
		style *style
		width float64
	}
	var all []letter
	total := 0.0
	for _, p := range pieces {
		for _, c := range p.text {
			w, err := l.advance(c, total, l.fonts[p.style])
			if err != nil {
				return nil, err
			}
			all = append(all, letter{c, p.style, w})
			total += w
		}
	}
	if total <= width || len(all) == 0 {
		return pieces, nil
	}
	from := len(all) // The removed letters are from here to the variable to.
	switch l.ellipsize {
	case "start":
		from = 0
	case "middle":
		half := 0.0
		for from = 0; from < len(all) && half+all[from].width/2 < total/2; from++ {
			half += all[from].width
		}
	}
	to := from
	sign, err := l.letter([]rune(ellipsis)[0], l.fonts[all[min(from, len(all)-1)].style])
	if err != nil {
		return nil, err
	}
	total += sign
	for total > width && (from > 0 || to < len(all)) {
		back := l.ellipsize == "end" || l.ellipsize == "middle" && from >= len(all)-to || to == len(all)
		if back && from > 0 {
			from--
			total -= all[from].width
		} else {
			total -= all[to].width
			to++
		}
	}
	var result []piece
	add := func(list []letter) {
		for _, c := range list {
			if n := len(result); n > 0 && result[n-1].style == c.style {
				result[n-1].text += string(c.c)
			} else {
				result = append(result, piece{string(c.c), c.style})
			}
		}
	}
	add(all[:from])
	add([]letter{{c: []rune(ellipsis)[0], style: all[min(from, len(all)-1)].style}})
	add(all[to:])
	return result, nil
}

// fill calculates the positions in a row.
//
// Parameters:
//   - r: the row.
//   - pieces: the text.
func (l *layout) fill(r *row, pieces []piece) error {
	x := 0.0
	r.ascent, r.descent = math.Inf(-1), math.Inf(-1)
	for i, p := range pieces {
		f, err := l.font(p.style)
		if err != nil {
			return err
		}
		r.ascent, r.descent = max(r.ascent, f.Ascent+f.rise), max(r.descent, -f.Descent-f.rise)
		if i > 0 && p.text == "" { // The first piece gives an empty row its height.
			continue
		}
		for part := range strings.SplitAfterSeq(p.text, "\t") {
			text, tab := strings.CutSuffix(part, "\t")
			w, err := l.length(text, f)
			if err != nil {
				return err
			}
			if tab {
				w = tabulator(x+w, f) - x
			}
			r.runs = append(r.runs, run{piece{text, p.style}, f, x, w})
			x += w
		}
	}
	r.width = x
	for i := len(r.runs) - 1; i >= 0 && !r.last; i-- { // The spaces at the end of a row have no effect on its position.
		u := &r.runs[i]
		text := strings.TrimRightFunc(u.text, unicode.IsSpace)
		w, err := l.length(text, u.font)
		if err != nil {
			return err
		}
		r.width, u.text, u.width = u.x+w, text, w
		if text != "" {
			break
		}
	}
	return nil
}

// stretch makes the spaces of a row wider, so that the row fills the width.
//
// Parameters:
//   - r: the row.
func (l *layout) stretch(r *row) error {
	spaces, more := 0, l.width-r.indent-r.width
	for _, u := range r.runs {
		spaces += strings.Count(u.text, " ")
	}
	if spaces == 0 || more <= 0 || r.last {
		return nil
	}
	var runs []run
	moved := 0.0
	for _, u := range r.runs {
		x := u.x
		for part := range strings.SplitAfterSeq(u.text, " ") {
			w, err := l.length(part, u.font)
			if err != nil {
				return err
			}
			next := run{piece{part, u.style}, u.font, x + moved, w}
			x += w
			if strings.HasSuffix(part, " ") {
				moved += more / float64(spaces)
				next.width += more / float64(spaces)
			}
			if utf8.RuneCountInString(part) > 0 {
				runs = append(runs, next)
			}
		}
	}
	r.runs, r.width = runs, r.width+more
	return nil
}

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

// Changed: ported to Go from coders/ps.c in ImageMagick 7.1.2-39.

package ps

import (
	"fmt"

	"github.com/avsuite-go/picturemagic/format/internal/page"
	"github.com/avsuite-go/picturemagic/format/internal/rows"
	"github.com/avsuite-go/picturemagic/raster"
)

// level1 writes the level 1 of the language. The pixels are hexadecimal digits, so that the document is a text.
type level1 struct{ *document }

func (l *level1) rules() page.Rules { return page.Rules{Paper: l.standard, Truncate: true} }

func (l *level1) prepare(s *sheet) (err error) {
	if s.m, err = rows.Color(s.m); err != nil {
		return err
	}
	if l.options.Type() != raster.TrueColor && rows.IsGray(s.m) {
		s.gray = s.m.GrayType()
	}
	return nil
}

func (l *level1) header(s *sheet) {
	l.comments(s.area())
	if l.count > 1 {
		l.WriteString("%%%%BoundingBox: (atend)\n")
	} else {
		l.print("%%%%BoundingBox: %s\n%%%%HiResBoundingBox: %v\n", l.bounds.rounded().exact(), l.bounds)
	}
	if data, found := s.m.Profiles.Get("8bim"); found {
		l.print("%%BeginPhotoshop: %d", len(data))
		for i := 0; i < len(data); i += 32 {
			l.print("\n%% %X", data[i:min(i+32, len(data))])
		}
		l.WriteString("\n%EndPhotoshop\n")
	}
	if s.Labels != nil {
		l.WriteString("%%DocumentNeededResources: font Times-Roman\n")
	}
	l.WriteString("%%DocumentData: Clean7Bit\n%%LanguageLevel: 1\n")
	l.pages()
	l.WriteString("%%EndComments\n\n%%BeginDefaults\n%%EndDefaults\n\n")
	if l.options.Name == "EPI" || l.options.Name == "EPSI" {
		l.preview(s.m)
	}
	l.WriteString(procedure("level1-start"))
	l.labelProcedure(s, "  /Times-Roman findfont pointsize scalefont setfont\n",
		"  /label 512 string def\n  currentfile label readline pop\n", "label show")
	l.WriteString(procedure("level1-end"))
	if l.standard {
		l.WriteString("  showpage\n")
	}
	l.WriteString("} bind def\n%%EndProlog\n")
}

func (l *level1) finish() {
	if l.count > 1 {
		b := l.bounds
		b.x2, b.y2 = b.x2-1, b.y2-1 // As in ImageMagick, these numbers are smaller than in a document with one page.
		l.print("%%%%BoundingBox: %s\n%%%%HiResBoundingBox: %v\n", b.rounded().exact(), l.bounds)
	}
}

// half is the smallest sample of a white pixel in an image that is black and white.
const half = raster.Max / 2.0

// preview adds a black and white image for the programs that do not know PostScript.
//
// Parameters:
//   - m: the image.
func (l *level1) preview(m *raster.Image) {
	size := (m.Width() + 7) / 8
	l.print("%%%%BeginPreview: %d %d 1 %d\n%%  ", m.Width(), m.Height(), (size*m.Height()+35)/36)
	w := digits{document: l.document, margin: 8, prefix: "%  "}
	red, green, blue := m.ColorOffsets()
	for y := range m.Height() {
		// As in ImageMagick, all pixels of a row have the color of the first one.
		p := m.Row(y)
		var bits byte
		if raster.Luma(p[red], p[green], p[blue]) >= half {
			bits = 0xff
		}
		for range m.Width() / 8 {
			w.put(bits)
		}
		if rest := m.Width() % 8; rest != 0 {
			w.put(bits << (8 - rest))
		}
	}
	w.finish()
	l.WriteString("\n%%EndPreview\n")
}

// digits writes bytes as hexadecimal digits, on lines with less than 80 characters.
type digits struct {
	*document
	margin int    // The number of characters that must stay free on a line.
	prefix string // The text at the start of each line after the first one.
	line   []byte
}

// put adds some bytes, which stay on the same line.
func (d *digits) put(data ...byte) {
	const hexadecimal = "0123456789ABCDEF"
	for _, v := range data {
		d.line = append(d.line, hexadecimal[v>>4], hexadecimal[v&15])
	}
	if len(d.line)+d.margin >= 80 {
		d.finish()
		d.WriteString(d.prefix)
	}
}

// finish writes the last line.
func (d *digits) finish() {
	if len(d.line) > 0 {
		d.Write(append(d.line, '\n'))
		d.line = d.line[:0]
	}
}

func (l *level1) sheet(s *sheet) error {
	l.start(s)
	if s.Labels != nil {
		l.WriteString("%%%%PageResources: font Times-Roman\n")
	}
	if !l.standard {
		l.WriteString("userdict begin\n")
	}
	l.WriteString("DisplayImage\n")
	l.position(s)
	for _, label := range s.Labels {
		l.WriteString(page.Escape(label, longestLabel) + " \n")
	}
	l.print("%d %d\n", s.m.Width(), s.m.Height())
	packed := s.compression == raster.CompressionRLE
	switch {
	case s.gray == raster.Bilevel:
		l.WriteString("1\n1\n1\n1\n")
		l.bits(s.m)
	case s.gray != raster.TypeUnknown:
		l.WriteString("1\n1\n1\n8\n")
		w := digits{document: l.document, margin: 8}
		for _, v := range page.Pixels(s.m, false, true) {
			w.put(v)
		}
		w.finish()
	case !s.indexed() || s.m.Has(raster.Alpha):
		l.print("0\n%d\n", boolean(packed))
		l.colors(s.m, packed)
		l.WriteByte('\n')
	default:
		l.print("1\n%d\n0\n%d\n", boolean(packed), len(s.m.Palette))
		l.paletteDigits(s.m)
		l.indexes(s.m, packed)
		l.WriteByte('\n')
	}
	return nil
}

// longestLabel is the largest number of bytes in a line of the label. The PostScript code has a buffer with 512 bytes.
const longestLabel = 510

// paletteDigits writes the colors of the palette as hexadecimal digits.
//
// Parameters:
//   - m: the image.
func (d *document) paletteDigits(m *raster.Image) {
	for data := page.Palette(m); len(data) > 0; data = data[3:] {
		fmt.Fprintf(d, "%X\n", data[:3])
	}
}

// bits writes one bit for each pixel. A white pixel has the value 1.
//
// Parameters:
//   - m: the image.
func (l *level1) bits(m *raster.Image) {
	w := digits{document: l.document, margin: 2}
	line := make([]byte, (m.Width()+7)/8)
	for y := range m.Height() {
		rows.Bits(line, m, y, false)
		for _, v := range line {
			w.put(v)
		}
	}
	w.finish()
}

// maxRun is the largest number of pixels after the first pixel of a run.
const maxRun = 255

// runs calls a function for each run of equal pixels in a row. The last pixel of a row is always a run of its own.
//
// Parameters:
//   - width: the number of pixels.
//   - equal: tells if two pixels are equal.
//   - put: receives the first pixel of the run, the pixel after the run, and the length of the run.
func runs(width int, equal func(a, b int) bool, put func(first, after, length int)) {
	first := 0
	for x := 1; x < width; x++ {
		if x < width-1 && x-first <= maxRun && equal(first, x) {
			continue
		}
		put(first, x, x-first)
		first = x
	}
	put(first, width, width-first)
}

// colors writes three bytes for each pixel. Fully transparent pixels become white.
//
// Parameters:
//   - m: the image.
//   - packed: writes one color and a number for a run of equal pixels.
func (l *level1) colors(m *raster.Image, packed bool) {
	red, green, blue := m.ColorOffsets()
	alpha, step := m.Offset(raster.Alpha), len(m.Channels())
	w := digits{document: l.document, margin: 6}
	if packed {
		w.margin = 10
	}
	for y := range m.Height() {
		row := m.Row(y)
		hidden := func(x int) bool { return alpha >= 0 && x < m.Width() && row[x*step+alpha] == 0 }
		color := func(x int, transparent bool) [3]byte {
			if transparent {
				return [3]byte{0xff, 0xff, 0xff}
			}
			p := row[x*step:]
			return [3]byte{raster.To8(p[red]), raster.To8(p[green]), raster.To8(p[blue])}
		}
		if !packed {
			for x := range m.Width() {
				c := color(x, hidden(x))
				w.put(c[:]...)
			}
			continue
		}
		equal := func(a, b int) bool {
			p, q := row[a*step:][:step], row[b*step:][:step]
			return p[red] == q[red] && p[green] == q[green] && p[blue] == q[blue] && (alpha < 0 || p[alpha] == q[alpha])
		}
		runs(m.Width(), equal, func(first, after, length int) {
			// As in ImageMagick, the pixel after a run tells if the run is transparent.
			c := color(after-1, length > 1 && hidden(after))
			w.put(c[0], c[1], c[2], byte(length-1))
		})
	}
	w.finish()
}

// indexes writes the numbers of the colors.
//
// Parameters:
//   - m: the image.
//   - packed: writes one number and a length for a run of equal pixels.
func (l *level1) indexes(m *raster.Image, packed bool) {
	pixels := page.Pixels(m, true, false)
	if !packed {
		w := digits{document: l.document, margin: 4}
		for _, v := range pixels {
			w.put(v)
		}
		w.finish()
		return
	}
	w := digits{document: l.document, margin: 6}
	for ; len(pixels) > 0; pixels = pixels[m.Width():] {
		runs(m.Width(), func(a, b int) bool { return pixels[a] == pixels[b] }, func(first, _, length int) {
			w.put(pixels[first], byte(length-1))
		})
	}
	w.finish()
}

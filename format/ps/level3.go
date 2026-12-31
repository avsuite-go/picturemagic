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

// Changed: ported to Go from coders/ps3.c in ImageMagick 7.1.2-39.

package ps

import (
	"strings"

	"github.com/avsuite-go/picturemagic/channels"
	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/format/internal/filter"
	"github.com/avsuite-go/picturemagic/format/internal/page"
	"github.com/avsuite-go/picturemagic/format/internal/rows"
	"github.com/avsuite-go/picturemagic/raster"
)

// level3 writes the level 3 of the language, which can also show images with transparent pixels.
type level3 struct{ *document }

func (*level3) rules() page.Rules { return page.Rules{} }

func (l *level3) prepare(s *sheet) error {
	if s.number == 1 && filter.IsFax(s.compression) && (s.m.Has(raster.Alpha) || !rows.IsBlackWhite(s.m)) {
		l.compression = raster.CompressionRLE
		s.compression = l.compression
	}
	if s.m.Space != raster.CMYK {
		var err error
		if s.m, err = rows.Color(s.m); err != nil {
			return err
		}
		if rows.IsGray(s.m) {
			s.gray = raster.Grayscale
		}
	}
	if filter.IsFax(s.compression) && !l.oneChannel(s) {
		s.compression = raster.CompressionNone
	}
	return nil
}

// oneChannel tells if the page has one component for the brightness.
//
// Parameters:
//   - s: the page.
func (l *level3) oneChannel(s *sheet) bool {
	switch l.options.Type() {
	case raster.TrueColor, raster.TrueColorAlpha, raster.ColorSeparation, raster.ColorSeparationAlpha:
		return false
	}
	return s.gray != raster.TypeUnknown
}

// inks returns a comment with the inks of the page. The text is empty for an image with red, green and blue.
//
// Parameters:
//   - s: the page.
//   - name: the name of the comment.
func (*level3) inks(s *sheet, name string) string {
	switch {
	case s.m.Space == raster.CMYK:
		return "%%" + name + ": " + ink + "\n"
	case s.gray != raster.TypeUnknown:
		return "%%" + name + ": Black\n"
	}
	return ""
}

func (l *level3) header(s *sheet) {
	const inks = "DocumentProcessColors"
	l.bounds = s.area()
	l.print("%%%%Creator: ImageMagick 7.1.2\n%%%%Title: %s\n%%%%CreationDate: %s\n", page.Title(l.options.Path), date())
	if l.count > 1 {
		l.WriteString("%%BoundingBox: (atend)\n%%HiResBoundingBox: (atend)\n")
	} else {
		l.size()
		l.WriteString(l.inks(s, inks))
	}
	if s.Labels != nil {
		l.WriteString("%%DocumentNeededResources: font Helvetica\n")
	}
	l.WriteString("%%LanguageLevel: 3\n")
	l.pages()
	if s.m.Space == raster.CMYK {
		l.WriteString(l.inks(s, inks))
	}
	l.WriteString("%%EndComments\n%%BeginProlog\n" + procedure("level3-start"))
	l.labelProcedure(s, "\n  %% Labels.\n  /Helvetica  findfont pointsize scalefont setfont\n",
		"  currentfile buffer readline pop token pop\n", "show")
	l.WriteString(procedure("level3-end") + "%%EndProlog\n")
}

// size writes the rectangle that contains all pages.
func (l *level3) size() {
	l.print("%%%%BoundingBox: %v\n%%%%HiResBoundingBox: %v\n", l.bounds.rounded(), l.bounds)
}

func (l *level3) finish() {
	if l.count > 1 {
		l.size()
	}
}

// code returns the number of a compression in the procedures.
//
// Parameters:
//   - c: the compression.
func code(c raster.Compression) string {
	switch c {
	case raster.CompressionFax, raster.CompressionGroup4:
		return "1"
	case raster.CompressionJPEG:
		return "2"
	case raster.CompressionLZW:
		return "3"
	case raster.CompressionRLE:
		return "4"
	case raster.CompressionZip:
		return "5"
	}
	return "0"
}

// kind returns the type of the data for a compression.
//
// Parameters:
//   - c: the compression.
func kind(c raster.Compression) string {
	if code(c) == "0" {
		return "ASCII"
	}
	return "BINARY"
}

func (l *level3) sheet(s *sheet) error {
	l.print("%%%%Page: 1 %d\n%%%%PageBoundingBox: %s\n%s", s.number, s.wholeArea().exact(), l.inks(s, "PageProcessColors"))
	l.bounds.include(s.area())
	if s.Labels != nil {
		l.WriteString("%%PageResources: font Helvetica\n")
	}
	l.WriteString("/ClipImage {} def\n")
	if !l.standard {
		l.WriteString("userdict begin\n")
	}
	if code(s.compression) == "0" {
		s.compression = raster.CompressionNone // This level does not have the other methods.
	}
	if s.m.Has(raster.Alpha) {
		if err := l.mask(s); err != nil {
			return err
		}
	}
	return l.data(kind(s.compression), func() error { return l.image(s) })
}

// mask writes the image that tells which pixels are transparent. Its pixels are only black or white.
//
// Parameters:
//   - s: the page.
func (l *level3) mask(s *sheet) error {
	list, err := channels.Separate(s.m, raster.Select(raster.Alpha))
	if err != nil {
		return err
	}
	c := *s
	if c.m, err = colors.SetType(list[0], raster.Bilevel, colors.Riemersma); err != nil {
		return err
	}
	if c.compression == raster.CompressionJPEG {
		c.compression = raster.CompressionNone
	}
	err = l.data(kind(c.compression), func() error {
		l.print("currentfile %d %d %s ByteStreamDecodeFilter\n/ReusableStreamDecode filter\n", s.m.Width(), s.m.Height(),
			code(c.compression))
		return l.encodePixels(&c, func() []byte { return dark(c.m) })
	})
	l.WriteString("/mask_stream exch def\n")
	return err
}

// dark returns one bit for each pixel. A black pixel has the value 1.
//
// Parameters:
//   - m: the image.
func dark(m *raster.Image) []byte {
	size := (m.Width() + 7) / 8
	data := make([]byte, size*m.Height())
	for y := range m.Height() {
		rows.Bits(data[y*size:][:size], m, y, true)
	}
	return data
}

// image writes the position, the labels, the size and the pixels of a page.
//
// Parameters:
//   - s: the page.
func (l *level3) image(s *sheet) error {
	l.WriteString("DisplayImage\n")
	l.position(s)
	for _, label := range s.Labels {
		l.WriteString(text(label))
	}
	m, bilevel := s.m, rows.IsBlackWhite(s.m)
	_, stencil := l.options.Defines.Get("ps3:imagemask")
	l.print("false\n%t\n%d %d\n%d\n%t\n%t\n", l.standard, m.Width(), m.Height(), boolean(m.Space == raster.CMYK), m.Has(raster.Alpha),
		stencil && bilevel)
	gray := l.oneChannel(s)
	indexed := !gray && s.indexed() && s.compression != raster.CompressionJPEG
	l.print("%d\n%s\n", boolean(gray || indexed), code(s.compression))
	switch {
	case gray && bilevel:
		l.WriteString("0\n1\n")
	case gray:
		l.WriteString("0\n8\n")
	case indexed:
		l.print("%d\n", len(m.Palette))
		data := page.Palette(m)
		if s.compression == raster.CompressionNone {
			data = filter.ASCII85(data)
		}
		l.Write(data)
	}
	return l.encodePixels(s, func() []byte {
		if gray && bilevel {
			return dark(m)
		}
		return page.Pixels(m, indexed, gray)
	})
}

// text returns a line of the label as a text of PostScript. The line has only printable characters.
//
// Parameters:
//   - label: the line of the label.
func text(label string) string {
	var b strings.Builder
	b.WriteByte('(')
	for i := range len(label) {
		part := page.Escape(label[i:i+1], 0)
		if c := label[i]; c < ' ' || c > '~' {
			part = octal(c)
		}
		if b.Len()+1+len(part) > longestLabel {
			break
		}
		b.WriteString(part)
	}
	return b.String() + ")\n"
}

// octal returns the escape for a character, such as "\012".
//
// Parameters:
//   - c: the character.
func octal(c byte) string { return string([]byte{'\\', '0' + c>>6, '0' + c>>3&7, '0' + c&7}) }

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

// Changed: ported to Go from coders/ps2.c in ImageMagick 7.1.2-39.

package ps

import (
	"strings"

	"github.com/avsuite-go/picturemagic/format/internal/filter"
	"github.com/avsuite-go/picturemagic/format/internal/page"
	"github.com/avsuite-go/picturemagic/format/internal/rows"
	"github.com/avsuite-go/picturemagic/raster"
)

// level2 writes the level 2 of the language, which can read compressed pixels.
type level2 struct{ *document }

func (*level2) rules() page.Rules { return page.Rules{} }

func (l *level2) prepare(s *sheet) error {
	if filter.IsFax(s.compression) {
		s.gray = raster.Bilevel
	} else if l.options.Type() != raster.TrueColor && rows.IsGray(s.m) {
		s.gray = raster.Grayscale
	}
	return nil
}

func (l *level2) header(s *sheet) {
	l.comments(s.wholeArea())
	if l.count > 1 {
		l.WriteString("%%BoundingBox: (atend)\n")
	} else {
		l.finish()
	}
	if s.Labels != nil {
		l.WriteString("%%DocumentNeededResources: font Helvetica\n")
	}
	l.WriteString("%%LanguageLevel: 2\n")
	l.pages()
	if s.m.Space == raster.CMYK {
		l.WriteString("%%DocumentProcessColors: " + ink + "\n")
	}
	l.WriteString("%%EndComments\n\n%%BeginDefaults\n%%EndDefaults\n\n")
	reader := " " // The code for the fax methods is in the procedures.
	if !filter.IsFax(s.compression) {
		reader = "/" + filterName(s.compression) + " filter"
	}
	l.WriteString(strings.ReplaceAll(procedure("level2-start"), "FILTER", reader))
	l.labelProcedure(s, "  /Helvetica findfont pointsize scalefont setfont\n",
		"  /label 512 string def\n  currentfile label readline pop\n", "label show")
	l.WriteString(procedure("level2-end"))
	if l.standard {
		l.WriteString("  showpage\n")
	}
	l.WriteString("} bind def\n%%EndProlog\n")
}

// filterName returns the name of the filter for a compression that the levels 2 and 3 have.
//
// Parameters:
//   - c: the compression.
func filterName(c raster.Compression) string {
	switch c {
	case raster.CompressionNone, raster.CompressionJPEG, raster.CompressionLZW:
		return filter.Name(c)
	}
	return filter.Name(raster.CompressionRLE)
}

func (l *level2) finish() {
	l.print("%%%%BoundingBox: %s\n%%%%HiResBoundingBox: %v\n", l.bounds.rounded().exact(), l.bounds)
}

func (l *level2) sheet(s *sheet) error {
	l.start(s)
	if s.Labels != nil {
		l.WriteString("%%PageResources: font Helvetica\n")
	}
	if !l.standard {
		l.WriteString("userdict begin\n")
	}
	kind := "Binary"
	if s.compression == raster.CompressionNone {
		kind = "ASCII"
	}
	return l.data(kind, func() error { return l.image(s) })
}

// image writes the position, the labels, the size and the pixels of a page.
//
// Parameters:
//   - s: the page.
func (l *level2) image(s *sheet) error {
	l.WriteString("DisplayImage\n")
	l.position(s)
	for _, label := range s.Labels {
		l.WriteString(page.Escape(label, longestLabel) + " \n")
	}
	if s.compression == raster.CompressionZip || s.compression == raster.CompressionJPEG2000 {
		s.compression = raster.CompressionRLE // This level does not have these methods.
	}
	m, none := s.m, boolean(s.compression == raster.CompressionNone)
	gray := s.gray != raster.TypeUnknown
	indexed := !gray && s.indexed() && !m.Has(raster.Alpha) && s.compression != raster.CompressionJPEG
	l.print("%d %d\n%d\n%d\n", m.Width(), m.Height(), boolean(gray || indexed), boolean(m.Space == raster.CMYK))
	switch {
	case s.gray == raster.Bilevel:
		l.WriteString("0\n0\n1\n")
	case gray:
		l.WriteString("1\n0\n8\n")
	case indexed:
		l.print("%d\n%d\n", none, len(m.Palette))
		l.paletteDigits(m)
	default:
		l.print("%d\n", none)
	}
	return l.encodePixels(s, func() []byte {
		if !gray && m.Has(raster.Alpha) {
			return visible(m)
		}
		return page.Pixels(m, indexed, gray)
	})
}

// visible returns the pixels of an image as bytes, with the color white for pixels that are fully transparent.
//
// Parameters:
//   - m: the image.
func visible(m *raster.Image) []byte {
	pixels := page.Pixels(m, false, false)
	size := len(pixels) / (m.Width() * m.Height())
	out := pixels[:0]
	for y := range m.Height() {
		for i, v := range m.Row(y)[m.Offset(raster.Alpha):] {
			if i%len(m.Channels()) != 0 {
				continue
			}
			if color := pixels[:size]; v == 0 {
				// As in ImageMagick, a pixel with four inks also gets three bytes.
				out = append(out, 0xff, 0xff, 0xff)
			} else {
				out = append(out, color...)
			}
			pixels = pixels[size:]
		}
	}
	return out
}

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

// Changed: ported to Go from coders/ps.c, coders/ps2.c and coders/ps3.c in ImageMagick 7.1.2-39.

package ps

import (
	"bytes"
	"cmp"
	"embed"
	"fmt"
	"math"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/filter"
	"github.com/avsuite-go/picturemagic/format/internal/page"
	"github.com/avsuite-go/picturemagic/internal/filetime"
	"github.com/avsuite-go/picturemagic/raster"
)

// procedures has the PostScript code that reads the pixels. The code of a level has two parts. The code for the labels is between them.
//
//go:embed procedures
var procedures embed.FS

// procedure returns a part of the PostScript code.
//
// Parameters:
//   - name: the name of the file without its extension.
func procedure(name string) string {
	data, err := procedures.ReadFile("procedures/" + name + ".ps")
	if err != nil {
		panic(err) // The program is not complete.
	}
	return string(data)
}

// level writes the parts that are different for each level of the language.
type level interface {
	// rules returns the rules for the position of an image.
	rules() page.Rules
	// prepare changes the image to a color space that the level has, and can change the compression.
	prepare(s *sheet) error
	// header writes the comments and the procedures at the start of the document.
	header(s *sheet)
	// sheet writes one page, from its number to the last pixel.
	sheet(s *sheet) error
	// finish writes the size of all pages. The comment for the end of the file is after it.
	finish()
}

// box is a rectangle on the page. The origin is at the bottom left.
type box struct{ x1, y1, x2, y2 float64 }

// include makes the rectangle larger, so that it contains a different rectangle.
//
// Parameters:
//   - b: the other rectangle.
func (a *box) include(b box) {
	a.x1, a.y1, a.x2, a.y2 = min(a.x1, b.x1), min(a.y1, b.y1), max(a.x2, b.x2), max(a.y2, b.y2)
}

// rounded returns the rectangle with integers.
func (a box) rounded() box {
	return box{math.Ceil(a.x1 - 0.5), math.Ceil(a.y1 - 0.5), math.Floor(a.x2 + 0.5), math.Floor(a.y2 + 0.5)}
}

// String returns the numbers with six digits.
func (a box) String() string {
	return page.Number(a.x1) + " " + page.Number(a.y1) + " " + page.Number(a.x2) + " " + page.Number(a.y2)
}

// exact returns the numbers with all digits.
func (a box) exact() string {
	return page.Exact(a.x1) + " " + page.Exact(a.y1) + " " + page.Exact(a.x2) + " " + page.Exact(a.y2)
}

// sheet is an image on its page.
type sheet struct {
	*page.Layout
	m           *raster.Image
	number      int // The number of the page. The first page has the number 1.
	compression raster.Compression
	gray        raster.Type // The type of an image without colors, or [raster.TypeUnknown].
}

// area returns the rectangle of the image and its label.
func (s *sheet) area() box {
	x, y := float64(s.X), float64(s.Y)
	return box{x, y, x + s.ScaleX, y + (s.ScaleY + float64(s.LabelSize))}
}

// wholeArea returns the same rectangle as [sheet.area], but with an integer size.
func (s *sheet) wholeArea() box {
	return box{float64(s.X), float64(s.Y), float64(s.X + s.Width), float64(s.Y + s.Height + s.LabelSize)}
}

// indexed tells if the page has the numbers of the colors in a palette.
func (s *sheet) indexed() bool { return s.m.Has(raster.Index) && len(s.m.Palette) <= 256 }

// quality returns the quality that selects the level of the compression.
//
// Parameters:
//   - o: the options.
func (s *sheet) quality(o *format.EncodeOptions) int { return cmp.Or(o.Quality, s.m.Quality) }

// document has the parts that are the same for all levels.
type document struct {
	bytes.Buffer
	options  *format.EncodeOptions
	standard bool // The document is a normal document. If it is false, it is a picture for a different document (EPS).
	count    int  // The number of the pages.
	bounds   box  // The rectangle that contains all pages.
	// compression is the method for all pages. The first image selects it.
	compression raster.Compression
}

// print adds text.
//
// Parameters:
//   - pattern, values: refer to [fmt.Printf].
func (d *document) print(pattern string, values ...any) { fmt.Fprintf(d, pattern, values...) }

// write writes the complete document.
//
// Parameters:
//   - l: the level of the language.
//   - images: the images.
func (d *document) write(l level, images []*raster.Image) error {
	d.compression = cmp.Or(d.options.Compression, images[0].Compression)
	for i, m := range images {
		s := &sheet{m: m, number: i + 1, compression: d.compression}
		var err error
		if s.Layout, err = page.New(m, d.options, l.rules()); err != nil {
			return err
		}
		if err := l.prepare(s); err != nil {
			return err
		}
		if i == 0 {
			d.WriteString("%!PS-Adobe-3.0")
			if !d.standard {
				d.WriteString(" EPSF-3.0")
			}
			d.WriteByte('\n')
			l.header(s)
		}
		if err := l.sheet(s); err != nil {
			return err
		}
		if !d.standard {
			d.WriteString("end\n")
		}
		d.WriteString("%%PageTrailer\n")
	}
	d.WriteString("%%Trailer\n")
	l.finish()
	d.WriteString("%%EOF\n")
	return nil
}

// comments writes the comments at the start that are the same for the levels 1 and 2.
//
// Parameters:
//   - area: the rectangle of the first page.
func (d *document) comments(area box) {
	d.bounds = area
	d.print("%%%%Creator: (ImageMagick)\n%%%%Title: (%s)\n%%%%CreationDate: (%s)\n", page.Title(d.options.Path), date())
}

// date returns the time of the document.
func date() string { return filetime.Now().Format("2006-01-02T15:04:05") + "+00:00" }

// pages writes the comments with the number of the pages.
func (d *document) pages() {
	if d.standard {
		d.print("%%%%Orientation: Portrait\n%%%%PageOrder: Ascend\n%%%%Pages: %d\n", d.count)
	} else {
		d.WriteString("%%Pages: 1\n")
	}
}

// start writes the comments at the start of a page that are the same for the levels 1 and 2.
//
// Parameters:
//   - s: the page.
func (d *document) start(s *sheet) {
	area := s.wholeArea()
	d.print("%%%%Page:  1 %d\n%%%%PageBoundingBox: %s\n", s.number, area.exact())
	area.x2, area.y2 = area.x2-1, area.y2-1
	d.bounds.include(area)
}

// ink is the comment for the documents that use the inks of a printer.
const ink = "Cyan Magenta Yellow Black"

// labelProcedure writes the code that reads the lines of the label and draws them.
//
// Parameters:
//   - s: the first page.
//   - start, line: the code for the font, and the code before each line.
//   - show: the code that draws a line.
func (d *document) labelProcedure(s *sheet, start, line, show string) {
	if s.Labels == nil {
		return
	}
	d.WriteString(start)
	for i := s.LabelRows - 1; i >= 0; i-- {
		d.print("%s  0 y %s add moveto %s pop\n", line, page.Number(s.LabelY(i)), show)
	}
}

// position writes the position and the size of the image, and the size of the letters of the label.
//
// Parameters:
//   - s: the page.
func (d *document) position(s *sheet) {
	d.print("%d %d\n%s %s\n%s\n", s.X, s.Y, page.Number(s.ScaleX), page.Number(s.ScaleY), page.Number(s.FontSize))
}

// data writes the binary data of a page, with comments that have the size of the data. Programs that do not know PostScript use them.
//
// Parameters:
//   - kind: the name of the type of the data.
//   - write: adds the data to the document.
func (d *document) data(kind string, write func() error) error {
	head := d.Len()
	d.print("%%%%BeginData:%13d %s Bytes\n", 0, kind)
	start := d.Len()
	if err := write(); err != nil {
		return err
	}
	d.WriteByte('\n')
	copy(d.Bytes()[head:], fmt.Sprintf("%%%%BeginData:%13d", d.Len()-start))
	d.WriteString("%%EndData\n")
	return nil
}

// encodePixels adds the compressed pixels.
//
// Parameters:
//   - s: the page.
//   - pixels: makes the bytes for the methods without a loss.
func (d *document) encodePixels(s *sheet, pixels func() []byte) error {
	if filter.IsFax(s.compression) || s.compression == raster.CompressionJPEG {
		return filter.WritePixels(d, s.m, s.compression, d.options)
	}
	d.Write(filter.Encode(pixels(), s.compression, s.quality(d.options)))
	return nil
}

// boolean returns 1 for true and 0 for false.
func boolean(v bool) int {
	if v {
		return 1
	}
	return 0
}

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

// Package pcl changes documents for printers to PDF documents that exist only in the memory. It knows the languages PCL 5, HP-GL/2 and
// PCL XL, which is also known as PCL 6.
package pcl

import (
	"bytes"
	"errors"
	"fmt"
	"strings"

	"github.com/avsuite-go/picturemagic/media/internal/pdffile"
	"github.com/avsuite-go/picturemagic/media/internal/samples"
	"github.com/avsuite-go/picturemagic/media/internal/shape"
)

// These are the limits for the drawing of the pages.
const (
	maxOutput = 1 << 29 // The largest number of bytes of the drawing commands and pictures.
	maxWork   = 1 << 30 // The largest number of bytes that the package can read again.
	maxPages  = 1 << 16
	maxClips  = 1000 // The largest number of areas that limit each other.
)

// These are the errors for documents that the package cannot draw.
var (
	ErrSize     = errors.New("PCL: the document is too large")
	errLanguage = errors.New("PCL: the document has a different language")
)

// points is the number of points in an inch.
const points = 72

// Options has the settings for a document.
type Options struct {
	Pixel    float64          // The size of a pixel in points.
	Selected func(i int) bool // Tells if the user selected a page. The first page has the number 0.
}

// ink is a color or a pattern for an area.
type ink struct {
	color  [3]byte
	alpha  float64
	tile   *tile       // A pattern that replaces the color, or nil.
	at     shape.Point // The position of the first pixel of the pattern on the PDF page.
	opaque bool        // The white pixels of the pattern hide the page.
}

// sheet draws on the current page. The interpreters of the languages embed it.
type sheet struct {
	*pdffile.Document
	*pdffile.Canvas
	options       Options
	width, height float64       // The size of the paper in points.
	area          *pdffile.Clip // Limits the painted area.
	used          int           // The number of bytes of the finished pages and pictures.
	mosaic        mosaic
	work          int // The number of bytes that the package read again, for example in macros.
}

// Document changes the file. The result is a PDF file with the same number of pages. The pages that the user did not select are empty.
//
// Parameters:
//   - data: the document.
//   - o: the settings.
func Document(data []byte, o Options) ([]byte, error) {
	s := &sheet{Document: pdffile.New(), Canvas: pdffile.NewCanvas(), options: o, width: 8.5 * points, height: 11 * points}
	p := newPrinter(s)
	err := splitJobs(data, func(language string, job []byte) error {
		switch language {
		case "PCL":
			return p.job(job)
		case "PCLXL":
			return newStream(s).job(job)
		}
		return errLanguage
	})
	switch {
	case s.Pages() == 0 && err == nil:
		return nil, errors.New("PCL: the document has no pages")
	case s.Pages() == 0 || errors.Is(err, ErrSize):
		return nil, err
	}
	return s.File(), nil // A printer also prints the pages before an error.
}

// exitLanguage is the text that ends a job.
const exitLanguage = "\x1b%-12345X"

// binaryMark starts a document in the language PCL XL.
const binaryMark = " HP-PCL XL;"

// splitJobs divides a file into parts that have one language. The commands of the Printer Job Language can select the language.
//
// Parameters:
//   - data: the file.
//   - run: receives the name of the language and the part.
func splitJobs(data []byte, run func(language string, job []byte) error) error {
	const mark = "@PJL"
	for len(data) > 0 {
		data = bytes.TrimPrefix(data, []byte(exitLanguage))
		language := ""
		for bytes.HasPrefix(data, []byte(mark)) {
			line, rest, _ := bytes.Cut(data, []byte("\n"))
			data = rest
			words := strings.Fields(strings.ToUpper(strings.ReplaceAll(string(line), "=", " ")))
			if len(words) > 3 && words[1] == "ENTER" && words[2] == "LANGUAGE" {
				language = words[3]
				break
			}
		}
		if len(data) > 0 && bytes.HasPrefix(data[1:], []byte(binaryMark)) {
			language = "PCLXL"
		} else if language == "" || language == "PCL5" || language == "PCL5E" || language == "PCL5C" {
			language = "PCL"
		}
		job, next := data, []byte(nil)
		// A stream of PCL XL can contain the text only in pictures, and there it is not probable.
		if i := bytes.Index(data, []byte(exitLanguage)); i >= 0 {
			job, next = data[:i], data[i:]
		}
		if data = next; len(job) == 0 {
			continue
		}
		if err := run(language, job); err != nil {
			return err
		}
	}
	return nil
}

// use counts the bytes of the result. It returns an error if there are too many.
func (s *sheet) use(count int) error {
	if s.used += count; s.used > maxOutput || s.used+len(s.Commands) > maxOutput {
		return ErrSize
	}
	return nil
}

// spend counts the bytes that the package reads again. It returns an error if there are too many.
func (s *sheet) spend(count int) error {
	if s.work += count; s.work > maxWork {
		return ErrSize
	}
	return nil
}

// eject ends the current page.
func (s *sheet) eject() error {
	if s.Pages() >= maxPages {
		return ErrSize
	}
	if err := s.finishMosaic(); err != nil {
		return err
	}
	commands := s.Finish()
	if !s.options.Selected(s.Pages()) {
		commands = nil
	}
	s.Page(commands, [4]float64{0, 0, s.width, s.height})
	s.Canvas, s.area = pdffile.NewCanvas(), nil
	return s.use(len(commands))
}

// paint paints an area.
//
// Parameters:
//   - area: the area on the PDF page.
//   - evenOdd: an area with an even number of lines around it is not a part of the path.
//   - with: the color.
func (s *sheet) paint(area *shape.Path, evenOdd bool, with ink) error {
	if len(area.Segments) == 0 || with.alpha <= 0 {
		return nil
	}
	s.Marked = true
	p, thin := thinPiece(area, with, s.options.Pixel)
	if thin && s.mosaic.add(p, s.area) {
		return s.use(8) // This limits the memory for the pieces.
	}
	if err := s.finishMosaic(); err != nil {
		return err
	}
	if thin && s.mosaic.add(p, s.area) {
		return nil
	}
	if with.tile != nil {
		return s.paintTiles(area, evenOdd, with)
	}
	return s.fill(area, evenOdd, with)
}

// fill is the same as [sheet.paint], but it writes the area immediately. The color must not have a pattern.
func (s *sheet) fill(area *shape.Path, evenOdd bool, with ink) error {
	s.Limit(s.area)
	c := with.color
	command := pdffile.Numbers(float64(c[0])/255, float64(c[1])/255, float64(c[2])/255) + " rg"
	command += " " + s.Resource("ExtGState", fmt.Appendf(nil, "<</ca %s>>", pdffile.Number(min(with.alpha, 1)))) + " gs"
	s.Set(&s.Top().Fill, command)
	s.Fill(area, evenOdd)
	s.Marked = true
	return s.use(0)
}

// picture draws a picture.
//
// Parameters:
//   - colors, shades: the picture. Refer to [pdffile.Document.Picture].
//   - m: changes a square with the size 1 to the area of the picture. The first row of the picture is at the vertical position 1.
func (s *sheet) picture(colors, shades *samples.Picture, m shape.Matrix) error {
	if m.Determinant() == 0 {
		return nil
	}
	if err := s.finishMosaic(); err != nil {
		return err
	}
	return s.show(colors, shades, m)
}

// show is the same as [sheet.picture], but it writes the picture immediately.
func (s *sheet) show(colors, shades *samples.Picture, m shape.Matrix) error {
	s.Limit(s.area)
	name := s.Picture(colors, shades, m, s.options.Pixel)
	solid := s.Resource("ExtGState", []byte("<</ca 1>>"))
	s.Commands = fmt.Appendf(s.Commands, "q %s gs %s cm %s Do Q\n", solid, pdffile.Numbers(m[:]...), name)
	s.Marked = true
	size := 0
	if shades != nil {
		size = len(shades.Pix)
	}
	return s.use((size + len(colors.Pix)) / 8) // The pictures are usually smaller in the file.
}

// limitTo makes an area a new limit of the painted area.
//
// Parameters:
//   - area: the area on the PDF page.
//   - evenOdd: refer to [sheet.paint].
func (s *sheet) limitTo(area shape.Path, evenOdd bool) error {
	if err := s.finishMosaic(); err != nil {
		return err
	}
	s.area = s.area.Within(area, evenOdd)
	if s.area.Depth > maxClips {
		return ErrSize
	}
	return s.use(100 * len(area.Segments) / 10)
}

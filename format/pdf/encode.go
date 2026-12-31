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

// Changed: ported to Go from coders/pdf.c in ImageMagick 7.1.2-39.

package pdf

import (
	"bytes"
	"cmp"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/filter"
	"github.com/avsuite-go/picturemagic/format/internal/page"
	"github.com/avsuite-go/picturemagic/format/internal/rows"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/statistics"
	"github.com/avsuite-go/picturemagic/transform"
)

// archive is the name of the format for documents that must stay readable for a long time (PDF/A).
const archive = "PDFA"

// objectsPerPage is the number of objects for a page. A color profile needs two more.
const objectsPerPage = 14

// maxColors is the largest palette in a document.
const maxColors = 256

// writer makes a document. An object has a number, and the table at the end of the document has the positions of all objects.
type writer struct {
	bytes.Buffer
	options *format.EncodeOptions
	archive bool
	offsets []int // The position of each object. The first object has the number 1.
	length  int   // The length of the last stream.
}

// encode writes one page for each image. It is the function [format.Format.Encode].
func encode(w io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
	d := &writer{options: o, archive: o.Name == archive}
	sheets := make([]*sheet, len(images))
	for i, m := range images {
		var err error
		if sheets[i], err = d.newSheet(m, i); err != nil {
			return err
		}
	}
	d.header(sheets)
	root := d.catalog()
	parent := d.pages(sheets)
	for _, s := range sheets {
		if err := s.write(parent); err != nil {
			return err
		}
	}
	info := d.information()
	if err := d.trailer(root, info, sheets[len(sheets)-1]); err != nil {
		return err
	}
	_, err := d.WriteTo(w)
	return err
}

// define returns a special setting, or the usual value.
//
// Parameters:
//   - name: the name of the setting without "pdf:".
//   - usual: the usual value.
func (d *writer) define(name, usual string) string {
	if text, found := d.options.Defines.Get("pdf:" + name); found {
		return text
	}
	return usual
}

// print adds text.
//
// Parameters:
//   - pattern, values: refer to [fmt.Printf].
func (d *writer) print(pattern string, values ...any) { fmt.Fprintf(d, pattern, values...) }

// begin starts an object and returns its number. The text "endobj" ends the object.
func (d *writer) begin() int {
	d.offsets = append(d.offsets, d.Len())
	d.print("%d 0 obj\n", len(d.offsets))
	return len(d.offsets)
}

// next returns the number of the next object.
func (d *writer) next() int { return len(d.offsets) + 1 }

// object adds a complete object.
//
// Parameters:
//   - text: the contents, with a line end.
func (d *writer) object(text string) {
	d.begin()
	d.WriteString(text + "endobj\n")
}

// stream adds a stream to the dictionary of the current object, and ends the object. The next object is the length of the stream.
//
// Parameters:
//   - data: the data of the stream.
func (d *writer) stream(data []byte) {
	d.print("/Length %d 0 R\n>>\nstream\n", d.next())
	d.Write(data)
	d.WriteString("\nendstream\nendobj\n")
	d.length = len(data)
	d.putLength()
}

// putLength adds an object with the length of the last stream.
func (d *writer) putLength() { d.object(strconv.Itoa(d.length) + "\n") }

// header adds the first line, which has the version of the format.
//
// Parameters:
//   - sheets: the pages.
func (d *writer) header(sheets []*sheet) {
	version := 1.3
	for _, s := range sheets {
		if s.m.Has(raster.Alpha) {
			version = 1.4
		}
	}
	if d.options.Compression == raster.CompressionJPEG2000 {
		version = 1.5
	}
	if d.archive {
		version = 1.6
	}
	for _, s := range sheets {
		if s.profiled {
			version = 1.7
		}
	}
	if text := d.define("version", ""); text != "" {
		v, _ := strconv.ParseFloat(text, 64)
		version = max(version, min(1.7, v))
	}
	d.print("%%PDF-%.1f\n", version)
	if d.archive {
		d.WriteString("%\xe2\xe3\xcf\xd3\n") // These bytes tell that the file is not a text.
	}
}

// catalog adds the first object of the document and returns its number.
func (d *writer) catalog() int {
	root := d.begin()
	d.WriteString("<<\n")
	if d.archive {
		d.print("/Metadata %d 0 R\n", d.next())
		d.print("/Pages %d 0 R\n", d.next()+1)
	} else {
		d.print("/Pages %d 0 R\n", d.next())
	}
	d.WriteString("/Type /Catalog")
	if strings.EqualFold(d.define("page-direction", ""), "right-to-left") {
		d.WriteString("/ViewerPreferences<</PageDirection/R2L>>\n")
	}
	d.WriteString("\n>>\nendobj\n")
	if d.archive {
		d.metadata()
	}
	return root
}

// pages adds the list of the pages and returns its number.
//
// Parameters:
//   - sheets: the pages.
func (d *writer) pages(sheets []*sheet) int {
	parent := d.begin()
	d.WriteString("<<\n/Type /Pages\n/Kids [ ")
	number := d.next()
	for _, s := range sheets {
		d.print("%d 0 R ", number)
		if number += objectsPerPage; s.profile != nil {
			number += 2
		}
	}
	d.print("]\n/Count %d\n>>\nendobj\n", len(sheets))
	return parent
}

// trailer adds the table with the positions of the objects, and the end of the document.
//
// Parameters:
//   - root, info: the numbers of two objects.
//   - last: the last page.
func (d *writer) trailer(root, info int, last *sheet) error {
	start := d.Len()
	d.print("xref\n0 %d\n0000000000 65535 f \n", d.next())
	for _, offset := range d.offsets {
		d.print("%010d 00000 n \n", offset)
	}
	d.print("trailer\n<<\n/Size %d\n/Info %d 0 R\n/Root %d 0 R\n", d.next(), info, root)
	if d.archive || format.Disabled(&d.options.Defines, "pdf:no-identifier") {
		m := last.m
		if last.gray && !m.Space.IsGray() { // The signature of a gray image has only one channel for the colors.
			var err error
			if m, err = colors.Convert(m, raster.GRAY, colors.Options{}); err != nil {
				return err
			}
		}
		id := statistics.Signature(m, 0)
		d.print("/ID [<%s> <%s>]\n", id, id)
	}
	d.print(">>\nstartxref\n%d\n%%%%EOF\n", start)
	return nil
}

// sheet writes the objects of one page.
type sheet struct {
	*writer
	m           *raster.Image
	index       int
	compression raster.Compression
	gray        bool
	indexed     bool
	profile     []byte // The color profile of the image, or nil.
	profiled    bool   // The image had a color profile before the change of its color space.
	mask        bool   // The image has an alpha channel.
}

// newSheet prepares an image for the document.
//
// Parameters:
//   - m: the image.
//   - index: the number of the page.
func (d *writer) newSheet(m *raster.Image, index int) (*sheet, error) {
	s := &sheet{writer: d, index: index, compression: cmp.Or(d.options.Compression, m.Compression), mask: m.Has(raster.Alpha)}
	s.profiled = profile(m, m.Space) != nil
	var err error
	if m.Space != raster.CMYK || s.compression == raster.CompressionJPEG2000 {
		if m, err = rows.Color(m); err != nil {
			return nil, err
		}
	}
	s.gray = m.Space != raster.CMYK && rows.IsGray(m)
	space := m.Space
	if s.gray {
		space = raster.GRAY
	}
	s.profile = profile(m, space)
	s.indexed = m.Has(raster.Index) && len(m.Palette) <= maxColors && !s.profiled
	if m.Has(raster.Index) && !s.indexed {
		if m, err = m.Direct(false, false); err != nil {
			return nil, err
		}
	}
	s.m = m
	switch s.compression {
	case raster.CompressionFax, raster.CompressionGroup4:
		if s.mask || !rows.IsBlackWhite(m) {
			s.compression = raster.CompressionRLE
		}
	case raster.CompressionLZW, raster.CompressionNone:
		if d.archive { // The rules of PDF/A do not permit these methods.
			s.compression = raster.CompressionRLE
		}
	}
	return s, nil
}

// spaces has the color spaces that a profile can have, with the names in its header.
var spaces = map[string]raster.Colorspace{
	"XYZ ": raster.XYZ, "Lab ": raster.Lab, "Luv ": raster.Luv, "YCbr": raster.YCbCr, "GRAY": raster.GRAY, "HSV ": raster.HSV,
	"CMYK": raster.CMYK, "CMY ": raster.CMY,
}

// profile returns the color profile of an image. The result is nil if the profile is for a different color space.
//
// Parameters:
//   - m: the image.
//   - space: the color space of the image.
func profile(m *raster.Image, space raster.Colorspace) []byte {
	data, _ := m.Profiles.Get("icc")
	if len(data) <= 20 {
		return nil
	}
	switch name := string(data[16:20]); {
	case name == "RGB " && (space == raster.SRGB || space == raster.RGB):
		return data
	case name != "RGB ":
		if wanted, found := spaces[name]; found && wanted == space {
			return data
		}
	}
	return nil
}

// isFax tells if the page has one bit for each pixel.
func (s *sheet) isFax() bool { return filter.IsFax(s.compression) }

// write adds the objects of the page.
//
// Parameters:
//   - parent: the number of the list of the pages.
func (s *sheet) write(parent int) error {
	l, err := page.New(s.m, s.options, page.Rules{Paper: s.options.Name == "PDF", Truncate: true, Divide: true})
	if err != nil {
		return err
	}
	s.describe(l, parent)
	s.contents(l)
	kind := "ImageC"
	if s.isFax() {
		kind = "ImageB"
	} else if s.indexed {
		kind = "ImageI"
	}
	s.object("[ /PDF /Text /" + kind + " ]\n")
	font := ""
	if l.Labels != nil {
		font = fmt.Sprintf("/Type /Font\n/Subtype /Type1\n/Name /F%d\n/BaseFont /Helvetica\n/Encoding /MacRomanEncoding\n", s.index)
	}
	s.object("<<\n" + font + ">>\n")

	number := s.begin()
	s.print("<<\n/Type /XObject\n/Subtype /Image\n/Name /Im%d\n", s.index)
	s.describePixels(s.m, number+2)
	if s.mask {
		skip := 7
		if s.profile != nil {
			skip = 9
		}
		s.print("/SMask %d 0 R\n", number+skip)
	}
	pixels, err := s.pixels(s.m)
	if err != nil {
		return err
	}
	s.stream(pixels)
	s.colorSpace()
	if err := s.thumbnail(); err != nil {
		return err
	}
	s.palette()
	s.softMask()
	return nil
}

// describe adds the object with the description of the page.
//
// Parameters:
//   - l: the position of the image.
//   - parent: the number of the list of the pages.
func (s *sheet) describe(l *page.Layout, parent int) {
	first := s.begin()
	s.print("<<\n/Type /Page\n/Parent %d 0 R\n/Resources <<\n", parent)
	if l.Labels != nil {
		s.print("/Font << /F%d %d 0 R >>\n", s.index, first+4)
	}
	s.print("/XObject << /Im%d %d 0 R >>\n/ProcSet %d 0 R >>\n", s.index, first+5, first+3)
	width := page.Number(page.Points * float64(l.PageWidth) * number.Reciprocal(l.Resolution.X))
	height := page.Number(page.Points * float64(l.PageHeight) * number.Reciprocal(l.Resolution.Y))
	s.print("/MediaBox [0 0 %s %s]\n/CropBox [0 0 %[1]s %[2]s]\n", width, height)
	thumbnail := first + 8
	if s.profile != nil {
		thumbnail += 2
	}
	s.print("/Contents %d 0 R\n/Thumb %d 0 R\n>>\nendobj\n", first+1, thumbnail)
}

// contents adds the object with the commands that draw the image and its label.
//
// Parameters:
//   - l: the position of the image.
func (s *sheet) contents(l *page.Layout) {
	var b strings.Builder
	b.WriteString("q\n")
	for i, label := range l.Labels {
		y := float64(l.Y+l.Height) + float64(float64(i)*l.FontSize) + page.LabelMargin
		fmt.Fprintf(&b, "BT\n/F%d %s Tf\n%d %s Td\n(%s) Tj\nET\n", s.index, page.Number(l.FontSize), l.X, page.Exact(y),
			page.Escape(label, 0))
	}
	fmt.Fprintf(&b, "%s 0 0 %s %d %d cm\n/Im%d Do\nQ\n", page.Number(l.ScaleX), page.Number(l.ScaleY), l.X, l.Y, s.index)
	s.begin()
	s.WriteString("<<\n")
	s.stream([]byte(b.String()))
}

// describePixels adds the lines about the pixels to the dictionary of an image.
//
// Parameters:
//   - m: the image.
//   - space: the number of the object with the color space.
func (s *sheet) describePixels(m *raster.Image, space int) {
	s.print("/Filter [ /%s ]\n", filter.Name(s.compression))
	bits := 8
	switch {
	case s.isFax():
		bits = 1
		s.print("/DecodeParms [ << /K -1 /BlackIs1 false /Columns %d /Rows %d >> ]\n", m.Width(), m.Height())
	case (s.compression == raster.CompressionJPEG || s.compression == raster.CompressionJPEG2000) && m.Space == raster.CMYK:
		s.WriteString("/Decode [1 0 1 0 1 0 1 0]\n")
	}
	s.print("/Width %d\n/Height %d\n/ColorSpace %d 0 R\n/BitsPerComponent %d\n", m.Width(), m.Height(), space, bits)
}

// pixels returns the compressed pixels.
//
// Parameters:
//   - m: the image of the page, or its thumbnail.
func (s *sheet) pixels(m *raster.Image) ([]byte, error) {
	var out bytes.Buffer
	switch s.compression {
	case raster.CompressionFax, raster.CompressionGroup4:
		o := *s.options
		o.Defines = o.Defines.Clone()
		o.Defines.Set("tiff:photometric", "min-is-white")
		err := filter.WritePixels(&out, m, s.compression, &o)
		return out.Bytes(), err
	case raster.CompressionJPEG, raster.CompressionJPEG2000:
		err := filter.WritePixels(&out, m, s.compression, s.options)
		return out.Bytes(), err
	}
	indexed := m.Has(raster.Index) && len(m.Palette) <= maxColors
	data := page.Pixels(m, indexed && !rows.IsGray(m), m.Space != raster.CMYK && rows.IsGray(m))
	return filter.Encode(data, s.compression, cmp.Or(s.options.Quality, m.Quality)), nil
}

// colorSpace adds the object with the color space, and the objects with the color profile.
func (s *sheet) colorSpace() {
	device, channels := "DeviceRGB", 0
	switch {
	case s.m.Space == raster.CMYK:
		device, channels = "DeviceCMYK", 4
	case s.isFax() || s.gray:
		device, channels = "DeviceGray", 1
	case !s.indexed || s.compression == raster.CompressionJPEG || s.compression == raster.CompressionJPEG2000:
		channels = 3
	}
	switch {
	case s.profile != nil:
		s.object(fmt.Sprintf("[/ICCBased %d 0 R]\n", s.next()+1))
		number := s.begin()
		data := filter.ASCII85(s.profile)
		s.print("<<\n/N %d\n/Filter /ASCII85Decode\n/Length %d 0 R\n/Alternate /%s\n>>\nstream\n%sendstream\nendobj\n",
			channels, number+1, device, data)
		s.length = len(data) - 1
		s.putLength()
	case channels != 0:
		s.object("/" + device + "\n")
	default:
		s.object(fmt.Sprintf("[ /Indexed /%s %d %d 0 R ]\n", device, len(s.m.Palette)-1, s.next()+3))
	}
}

// thumbnail adds the object with a small image of the page.
func (s *sheet) thumbnail() error {
	size := "1x1>"
	if format.Enabled(&s.options.Defines, "pdf:thumbnail") {
		size = "106x106>"
	}
	r, _, err := geometry.Region(size, s.m.Width(), s.m.Height())
	if err != nil {
		return err
	}
	m, err := transform.Thumbnail(s.m, r.Width, r.Height, transform.FilterOptions{})
	if err != nil {
		return err
	}
	if s.isFax() {
		m.Type = raster.Bilevel // As in ImageMagick, then the nearest color replaces the gray pixels, without a dither pattern.
	}
	pixels, err := s.pixels(m)
	if err != nil {
		return err
	}
	space := s.next() - 1
	if s.profile != nil {
		space -= 2
	}
	s.begin()
	s.WriteString("<<\n")
	s.describePixels(m, space)
	s.stream(pixels)
	return nil
}

// palette adds the object with the colors of an indexed image. For other images, the object is empty.
func (s *sheet) palette() {
	if !s.indexed || s.isFax() {
		s.object("<<\n>>\n")
		s.putLength() // As in ImageMagick, this is the length of a different stream.
		return
	}
	data := page.Palette(s.m)
	s.begin()
	s.WriteString("<<\n")
	if s.compression == raster.CompressionNone {
		s.WriteString("/Filter [ /ASCII85Decode ]\n")
		data = filter.ASCII85(data)
	}
	s.stream(data)
}

// softMask adds the object with the alpha channel. For images without alpha, the object is empty.
func (s *sheet) softMask() {
	if !s.mask {
		s.object("<<\n>>\n")
		s.putLength()
		return
	}
	compression := s.compression
	switch compression {
	case raster.CompressionNone, raster.CompressionLZW, raster.CompressionZip:
	default:
		compression = raster.CompressionRLE
	}
	s.begin()
	s.print("<<\n/Type /XObject\n/Subtype /Image\n/Name /Ma%d\n/Filter [ /%s ]\n/Width %d\n/Height %d\n/ColorSpace /DeviceGray\n"+
		"/BitsPerComponent 8\n", s.index, filter.Name(compression), s.m.Width(), s.m.Height())
	data := make([]byte, s.m.Width()*s.m.Height())
	for y := range s.m.Height() {
		rows.WritePlane(data[y*s.m.Width():][:s.m.Width()], s.m, y, s.m.Offset(raster.Alpha))
	}
	s.stream(filter.Encode(data, compression, cmp.Or(s.options.Quality, s.m.Quality)))
}

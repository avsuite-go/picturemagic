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
// Changed: ported to Go from coders/pdf.c in ImageMagick 7.1.2-39. The library go-pdfkit draws the pages, and not Ghostscript.

// Package pdf adds a reader to the formats PDF, PDFA, AI and EPDF. The writers are in the package format/pdf of the main module.
package pdf

import (
	"fmt"
	"image/color"
	"math"
	"strconv"
	"strings"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/pdf" // It registers the formats.
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
	"github.com/go-pdfkit/reader"
	"github.com/go-pdfkit/render"
)

// points is the number of units of a document in an inch. It is also the usual resolution.
const points = 72

// maxPages is the largest number of pages.
const maxPages = 1 << 16

func init() {
	for _, name := range []string{"PDF", "PDFA", "AI", "EPDF"} {
		f := format.Find(name)
		f.Decode, f.ByName = decode, name != "PDF"
	}
	format.Find("PDF").Detect = func(start []byte) bool { return strings.HasPrefix(string(start), "%PDF-") }
}

// document is an open file with the settings for its pages.
type document struct {
	*reader.Document
	options    *format.DecodeOptions
	resolution raster.Resolution
	box        reader.Name // The name of the rectangle that becomes the image.
}

// decode reads the pages. It draws only the pages that the user selected. The others are images with one pixel, as in ImageMagick.
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	password, _ := o.Defines.Get("authenticate")
	file, err := reader.OpenWithPassword(s.Next(s.Left()), password)
	if err != nil {
		return nil, err
	}
	d := &document{Document: file, options: o, resolution: density(o), box: "MediaBox"}
	switch {
	case format.Enabled(&o.Defines, "pdf:use-cropbox"):
		d.box = "CropBox"
	case format.Enabled(&o.Defines, "pdf:use-trimbox"):
		d.box = "TrimBox"
	}
	count := d.PageCount()
	if count == 0 || count > maxPages {
		return nil, fmt.Errorf("the document has %d pages", count)
	}
	selected := selection(o.Scenes)
	images := make([]*raster.Image, count)
	for i := range images {
		if selected(i) {
			images[i], err = d.page(i + 1)
		} else {
			images[i], err = o.NewImage(1, 1, raster.SRGB)
		}
		if err != nil {
			return nil, fmt.Errorf("page %d: %w", i+1, err)
		}
	}
	return images, nil
}

// density returns the number of pixels in an inch from the setting "density".
func density(o *format.DecodeOptions) raster.Resolution {
	r := raster.Resolution{X: points, Y: points}
	text, _ := o.Defines.Get("density")
	g, flags := geometry.Parse(text)
	if flags.Has(geometry.HasWidth) && g.Rho > 0 {
		r.X, r.Y = g.Rho, g.Rho
	}
	if flags.Has(geometry.HasHeight) && g.Sigma > 0 {
		r.Y = g.Sigma
	}
	return r
}

// selection returns a function that tells if the user selected an image.
//
// Parameters:
//   - scenes: the list, such as "0,2-4". If it is empty or has other forms, all images are selected.
func selection(scenes string) func(i int) bool {
	type span struct{ first, last int }
	var list []span
	for part := range strings.SplitSeq(scenes, ",") {
		start, end, found := strings.Cut(part, "-")
		if !found {
			end = start
		}
		first, err := strconv.ParseUint(start, 10, 31)
		last, err2 := strconv.ParseUint(end, 10, 31)
		if err != nil || err2 != nil {
			return func(int) bool { return true }
		}
		list = append(list, span{int(min(first, last)), int(max(first, last))})
	}
	return func(i int) bool {
		for _, s := range list {
			if s.first <= i && i <= s.last {
				return true
			}
		}
		return false
	}
}

// page draws a page.
//
// Parameters:
//   - number: the number of the page. The first page has the number 1.
func (d *document) page(number int) (*raster.Image, error) {
	bounds, err := d.crop(number)
	if err != nil {
		return nil, err
	}
	larger := max(d.resolution.X, d.resolution.Y) // The library has only one resolution.
	inches := func(v float64) float64 { return v / points }
	width, height := math.Ceil(inches(bounds[2]-bounds[0])*larger), math.Ceil(inches(bounds[3]-bounds[1])*larger)
	if err := d.options.Reserve(1, int(min(width, math.MaxInt32)), int(min(height, math.MaxInt32)), 4); err != nil {
		return nil, err
	}
	drawn, err := render.Page(d.Document, number, render.Options{
		DPI: larger, Background: &color.RGBA{}, MaxPixels: math.MaxInt, MaxBytes: maxMemory(int(width) * int(height)),
		NoAnnotations: format.Enabled(&d.options.Defines, "pdf:hide-annotations"),
	})
	if err != nil {
		return nil, err
	}
	m, err := d.options.NewImage(drawn.W, drawn.H, raster.SRGB, raster.Alpha)
	if err != nil {
		return nil, err
	}
	copyPixels(m, drawn.Pix)
	if m, err = d.fit(m, inches(bounds[2]-bounds[0]), inches(bounds[3]-bounds[1]), larger); err != nil {
		return nil, err
	}
	m.Resolution = d.resolution
	m.Properties.Set("pdf:Version", "PDF-"+d.Version())
	m.Properties.Set("pdf:HiResBoundingBox", fmt.Sprintf("%sx%s%s%s", digits(bounds[2]-bounds[0], 6), digits(bounds[3]-bounds[1], 6),
		signed(bounds[0]), signed(bounds[1])))
	return m, nil
}

// fit gives the image of a page the size that it has in ImageMagick. The library makes one more pixel for a part of a pixel, and it does
// not have different resolutions for the two directions.
//
// Parameters:
//   - m: the image.
//   - width, height: the size of the page in inches, before its rotation.
//   - drawn: the resolution of the image.
func (d *document) fit(m *raster.Image, width, height, drawn float64) (*raster.Image, error) {
	if (m.Width() > m.Height()) != (width > height) {
		width, height = height, width
	}
	size := func(v float64) int { return max(int(math.Ceil(v-0.5)), 1) }
	m, err := transform.Crop(m, min(size(width*drawn), m.Width()), min(size(height*drawn), m.Height()), 0, 0)
	if err != nil {
		return nil, err
	}
	m.Page = raster.Page{}
	if d.resolution.X == d.resolution.Y {
		return m, nil
	}
	return transform.Resize(m, size(width*d.resolution.X), size(height*d.resolution.Y), transform.FilterOptions{Filter: transform.FilterBox})
}

// maxMemory returns the largest number of bytes that the library can use for a page.
//
// Parameters:
//   - pixels: the number of pixels of the page.
func maxMemory(pixels int) int64 { return 1<<30 + 32*int64(pixels) }

// copyPixels changes the pixels of the library to samples. The library multiplies the colors with the alpha value. As in Ghostscript, the
// transparent pixels are white.
//
// Parameters:
//   - m: the image.
//   - pixels: four bytes for each pixel.
func copyPixels(m *raster.Image, pixels []byte) {
	const step = raster.Max / math.MaxUint8
	for i := 0; i < len(pixels); i += 4 {
		p, q := pixels[i:][:4], m.Pix[i:][:4]
		q[3] = float32(p[3]) * step
		if p[3] == 0 {
			q[0], q[1], q[2] = raster.Max, raster.Max, raster.Max
			continue
		}
		for c := range 3 {
			q[c] = min(float32(p[c])*raster.Max/float32(p[3]), raster.Max)
		}
	}
}

// crop selects the rectangle that becomes the image, and returns it as the left, lower, right and upper position. The library uses the
// entry "CropBox" of a page, but ImageMagick usually uses "MediaBox".
//
// Parameters:
//   - number: the number of the page.
func (d *document) crop(number int) (box [4]float64, err error) {
	page, err := d.Page(number)
	if err != nil {
		return box, err
	}
	value := page.Get(d.box)
	box, ok := d.rectangle(value)
	if !ok {
		value = page.Get("MediaBox")
		if box, ok = d.rectangle(value); !ok {
			return [4]float64{0, 0, 612, 792}, nil // The library uses the same size.
		}
	}
	ref, _ := d.PageRef(number)
	object, err := d.Get(ref)
	if err != nil {
		return box, err
	}
	if own, ok := reader.ToDict(object); ok {
		own["CropBox"] = value
	}
	return box, nil
}

// rectangle reads the four numbers of a rectangle. The result is false if they are not correct.
func (d *document) rectangle(o reader.Object) (box [4]float64, ok bool) {
	resolved, err := d.Resolve(o)
	list, ok := reader.ToArray(resolved)
	if err != nil || !ok || len(list) < len(box) {
		return box, false
	}
	for i := range box {
		v, err := d.Resolve(list[i])
		if box[i], ok = reader.ToFloat(v); err != nil || !ok {
			return box, false
		}
	}
	box = [4]float64{min(box[0], box[2]), min(box[1], box[3]), max(box[0], box[2]), max(box[1], box[3])}
	return box, box[0] < box[2] && box[1] < box[3]
}

// digits writes a number as the format "%g" of the language C does.
//
// Parameters:
//   - v: the number.
//   - precision: the number of digits.
func digits(v float64, precision int) string { return strconv.FormatFloat(v, 'g', precision, 64) }

// signed writes a number that always has a sign.
func signed(v float64) string {
	if v < 0 {
		return digits(v, 15)
	}
	return "+" + digits(v, 15)
}

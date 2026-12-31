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

// Package pages makes images from the pages of a PDF document. The readers of documents use it.
package pages

import (
	"fmt"
	"image/color"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
	library "github.com/go-gfx/gfx/raster"
	"github.com/go-pdfkit/reader"
	"github.com/go-pdfkit/render"
)

// Points is the number of units of a document in an inch. It is also the usual resolution.
const Points = 72

// maxPages is the largest number of pages.
const maxPages = 1 << 16

// Document is an open file with the settings for its pages.
type Document struct {
	*reader.Document
	Options    *format.DecodeOptions
	Resolution raster.Resolution
	// Bounds selects the rectangle of a page that becomes the image, and returns it as the left, lower, right and upper position.
	Bounds func(page int) ([4]float64, error)
	// Finish adds the properties of the file to the image of a page.
	Finish        func(m *raster.Image, bounds [4]float64)
	Transparent   bool // The pages can contain transparent parts that the library does not draw correctly on a transparent page.
	NoAnnotations bool // The images do not have notes and form fields.
}

// Drawn draws the pages of a document that a different package of this module made. The images have the size of the pages.
//
// Parameters:
//   - document: the PDF file.
//   - o: the options.
func Drawn(document []byte, o *format.DecodeOptions) ([]*raster.Image, error) {
	file, err := reader.Open(document)
	if err != nil {
		return nil, err
	}
	d := Document{Document: file, Options: o, Resolution: Density(o), Transparent: true, Finish: func(*raster.Image, [4]float64) {}}
	d.Bounds = func(number int) (box [4]float64, err error) {
		page, err := file.Page(number)
		if err != nil {
			return box, err
		}
		list, _ := reader.ToArray(page.Get("MediaBox"))
		for i := range min(len(list), len(box)) {
			box[i], _ = reader.ToFloat(list[i])
		}
		return box, nil
	}
	return d.Images()
}

// Images draws the pages. It draws only those that the user selected. The others are images with one pixel, as in ImageMagick.
func (d *Document) Images() ([]*raster.Image, error) {
	count := d.PageCount()
	if count == 0 || count > maxPages {
		return nil, fmt.Errorf("the document has %d pages", count)
	}
	selected := Selection(d.Options.Scenes)
	images := make([]*raster.Image, count)
	var err error
	for i := range images {
		if selected(i) {
			images[i], err = d.page(i + 1)
		} else {
			images[i], err = d.Options.NewImage(1, 1, raster.SRGB)
		}
		if err != nil {
			return nil, fmt.Errorf("page %d: %w", i+1, err)
		}
	}
	return images, nil
}

// Density returns the number of pixels in an inch from the setting "density".
func Density(o *format.DecodeOptions) raster.Resolution {
	r := raster.Resolution{X: Points, Y: Points}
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

// span is a range of images, with the first and the last number.
type span struct{ first, last int }

// spans returns the ranges of a list, or nil if the list is empty or has other forms.
//
// Parameters:
//   - scenes: the list, such as "0,2-4".
func spans(scenes string) []span {
	var list []span
	for part := range strings.SplitSeq(scenes, ",") {
		start, end, found := strings.Cut(part, "-")
		if !found {
			end = start
		}
		first, err := strconv.ParseUint(start, 10, 31)
		last, err2 := strconv.ParseUint(end, 10, 31)
		if err != nil || err2 != nil {
			return nil
		}
		list = append(list, span{int(min(first, last)), int(max(first, last))})
	}
	return list
}

// Selection returns a function that tells if the user selected an image.
//
// Parameters:
//   - scenes: the list, such as "0,2-4". If it is empty or has other forms, all images are selected.
func Selection(scenes string) func(i int) bool {
	list := spans(scenes)
	return func(i int) bool {
		return list == nil || slices.ContainsFunc(list, func(s span) bool { return s.first <= i && i <= s.last })
	}
}

// Range returns the smallest and the largest number of an image that the user selected. The last result is false if all images are
// selected.
//
// Parameters:
//   - scenes: the list, such as "0,2-4".
func Range(scenes string) (first, last int, ok bool) {
	list := spans(scenes)
	if list == nil {
		return 0, 0, false
	}
	first, last = list[0].first, list[0].last
	for _, s := range list {
		first, last = min(first, s.first), max(last, s.last)
	}
	return first, last, true
}

// page draws a page.
//
// Parameters:
//   - number: the number of the page. The first page has the number 1.
func (d *Document) page(number int) (*raster.Image, error) {
	bounds, err := d.Bounds(number)
	if err != nil {
		return nil, err
	}
	larger := max(d.Resolution.X, d.Resolution.Y) // The library has only one resolution.
	inches := func(v float64) float64 { return v / Points }
	width, height := math.Ceil(inches(bounds[2]-bounds[0])*larger), math.Ceil(inches(bounds[3]-bounds[1])*larger)
	if err := d.Options.Reserve(1, int(min(width, math.MaxInt32)), int(min(height, math.MaxInt32)), 4); err != nil {
		return nil, err
	}
	draw := func(background color.RGBA) (*library.Image, error) {
		return render.Page(d.Document, number, render.Options{
			DPI: larger, Background: &background, MaxPixels: math.MaxInt, MaxBytes: maxMemory(int(width) * int(height)),
			NoAnnotations: d.NoAnnotations,
		})
	}
	var drawn, light *library.Image
	pictures := d.prepare(number)
	defer pictures.restore()
	if pictures.found || d.Transparent { // On a transparent page, the library makes all pixels of a picture opaque, also those at the edge of a clipping area.
		if drawn, err = draw(color.RGBA{A: math.MaxUint8}); err == nil {
			light, err = draw(color.RGBA{math.MaxUint8, math.MaxUint8, math.MaxUint8, math.MaxUint8})
		}
		if err == nil {
			restoreAlpha(drawn.Pix, light.Pix)
		}
	} else {
		drawn, err = draw(color.RGBA{})
	}
	if err != nil {
		return nil, err
	}
	m, err := d.Options.NewImage(drawn.W, drawn.H, raster.SRGB, raster.Alpha)
	if err != nil {
		return nil, err
	}
	copyPixels(m, drawn.Pix)
	if m, err = d.fit(m, inches(bounds[2]-bounds[0]), inches(bounds[3]-bounds[1]), larger); err != nil {
		return nil, err
	}
	m.Resolution = d.Resolution
	d.Finish(m, bounds)
	return m, nil
}

// restoreAlpha calculates the alpha values of a page from its pixels on a black page and on a white page.
//
// Parameters:
//   - dark: the pixels on the black page. They receive the alpha values. Their colors are already multiplied with it.
//   - light: the pixels on the white page.
func restoreAlpha(dark, light []byte) {
	for i := 0; i < len(dark); i += 4 {
		p, q := dark[i:][:4], light[i:][:4]
		clear := 0 // The largest difference. A different value than in the other colors is only an effect of a blend mode.
		for c := range 3 {
			clear = max(clear, int(q[c])-int(p[c]))
		}
		p[3] = byte(math.MaxUint8 - clear)
	}
}

// fit gives the image of a page the size that it has in ImageMagick. The library makes one more pixel for a part of a pixel, and it does
// not have different resolutions for the two directions.
//
// Parameters:
//   - m: the image.
//   - width, height: the size of the page in inches, before its rotation.
//   - drawn: the resolution of the image.
func (d *Document) fit(m *raster.Image, width, height, drawn float64) (*raster.Image, error) {
	if (m.Width() > m.Height()) != (width > height) {
		width, height = height, width
	}
	size := func(v float64) int { return max(int(math.Ceil(v-0.5)), 1) }
	m, err := transform.Crop(m, min(size(width*drawn), m.Width()), min(size(height*drawn), m.Height()), 0, 0)
	if err != nil {
		return nil, err
	}
	m.Page = raster.Page{}
	if d.Resolution.X == d.Resolution.Y {
		return m, nil
	}
	return transform.Resize(m, size(width*d.Resolution.X), size(height*d.Resolution.Y), transform.FilterOptions{Filter: transform.FilterBox})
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

// BoxText returns the size and the position of a rectangle for a property such as "pdf:HiResBoundingBox".
//
// Parameters:
//   - box: the left, lower, right and upper position.
func BoxText(box [4]float64) string {
	// signed writes a number that always has a sign.
	signed := func(v float64) string {
		text := strconv.FormatFloat(v, 'g', 15, 64)
		if v < 0 {
			return text
		}
		return "+" + text
	}
	size := func(v float64) string { return strconv.FormatFloat(v, 'g', 6, 64) }
	return size(box[2]-box[0]) + "x" + size(box[3]-box[1]) + signed(box[0]) + signed(box[1])
}

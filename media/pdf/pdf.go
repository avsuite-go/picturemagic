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
	"strings"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/pdf" // It registers the formats.
	"github.com/avsuite-go/picturemagic/media/internal/pages"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/go-pdfkit/reader"
)

func init() {
	for _, name := range []string{"PDF", "PDFA", "AI", "EPDF"} {
		f := format.Find(name)
		f.Decode, f.ByName = decode, name != "PDF"
	}
	format.Find("PDF").Detect = func(start []byte) bool { return strings.HasPrefix(string(start), "%PDF-") }
}

// document is an open file.
type document struct {
	pages.Document
	box reader.Name // The name of the rectangle that becomes the image.
}

// decode reads the pages.
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	password, _ := o.Defines.Get("authenticate")
	file, err := reader.OpenWithPassword(s.Next(s.Left()), password)
	if err != nil {
		return nil, err
	}
	d := &document{box: "MediaBox"}
	d.Document = pages.Document{Document: file, Options: o, Resolution: pages.Density(o), Bounds: d.crop,
		NoAnnotations: format.Enabled(&o.Defines, "pdf:hide-annotations"),
		Finish: func(m *raster.Image, bounds [4]float64) {
			m.Properties.Set("pdf:Version", "PDF-"+file.Version())
			m.Properties.Set("pdf:HiResBoundingBox", pages.BoxText(bounds))
		}}
	switch {
	case format.Enabled(&o.Defines, "pdf:use-cropbox"):
		d.box = "CropBox"
	case format.Enabled(&o.Defines, "pdf:use-trimbox"):
		d.box = "TrimBox"
	}
	return d.Images()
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

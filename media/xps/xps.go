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

// Changed: ported to Go from coders/xps.c in ImageMagick 7.1.2-39. This module draws the pages, and not GhostXPS.

// Package xps reads the formats XPS and OXPS.
package xps

import (
	"bytes"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/jpeg" // For the pictures in the documents.
	_ "github.com/avsuite-go/picturemagic/format/png"
	_ "github.com/avsuite-go/picturemagic/format/tiff"
	"github.com/avsuite-go/picturemagic/media/internal/pages"
	"github.com/avsuite-go/picturemagic/media/internal/xps"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/go-pdfkit/reader"
)

// maxPictures is the largest number of bytes for all pictures in a document.
const maxPictures = 4 << 30

func init() {
	format.Register(&format.Format{Name: "XPS", Description: "Microsoft XML Paper Specification", MIME: "application/oxps", Decode: decode, Detect: detect})
}

// detect tells if a file is a ZIP file with the first entry of an XPS document.
func detect(start []byte) bool {
	return bytes.HasPrefix(start, []byte("PK\x03\x04")) && (bytes.Contains(start, []byte("FixedDoc")) || bytes.Contains(start, []byte(".fpage")))
}

// decode reads the pages.
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	resolution := pages.Density(o)
	limits := format.DefaultLimits
	if o.Limits != nil {
		limits = *o.Limits
	}
	if limits.Memory <= 0 || limits.Memory > maxPictures {
		limits.Memory = maxPictures
	}
	document, err := xps.Document(s.Next(s.Left()), xps.Options{Pixel: pages.Points / max(resolution.X, resolution.Y),
		Selected: pages.Selection(o.Scenes), Pictures: &format.DecodeOptions{Limits: &limits}})
	if err != nil {
		return nil, err
	}
	file, err := reader.Open(document)
	if err != nil {
		return nil, err
	}
	d := pages.Document{Document: file, Options: o, Resolution: resolution, Transparent: true, Finish: func(*raster.Image, [4]float64) {}}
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

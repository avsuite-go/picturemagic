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
// Changed: ported to Go from coders/ps.c and coders/ept.c in ImageMagick 7.1.2-39. An interpreter in this module draws the pages, and not
// Ghostscript.

// Package ps adds a reader to the formats PS, EPS, EPSF, EPI, EPSI and EPT. The writers are in the package format/ps of the main module.
package ps

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"strings"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/ps"   // It registers the formats.
	_ "github.com/avsuite-go/picturemagic/format/tiff" // For the preview of the format EPT.
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/media/internal/pages"
	"github.com/avsuite-go/picturemagic/media/internal/postscript/draw"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/go-pdfkit/reader"
)

// previewMark is at the start of a file with the format EPT.
const previewMark = "\xc5\xd0\xd3\xc6"

func init() {
	for _, name := range []string{"PS", "EPS", "EPSF", "EPI", "EPSI"} {
		f := format.Find(name)
		f.Decode = func(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
			return decode(s.Next(s.Left()), o, name != "PS")
		}
		f.ByName = name != "PS"
	}
	format.Find("PS").Detect = func(start []byte) bool {
		return strings.HasPrefix(strings.TrimPrefix(string(start), "\x04"), "%!")
	}
	for _, name := range []string{"EPT", "EPT2", "EPT3"} {
		f := format.Find(name)
		f.Decode, f.ByName = decodePreview, name != "EPT"
	}
	format.Find("EPT").Detect = func(start []byte) bool { return strings.HasPrefix(string(start), previewMark) }
}

// decode reads the pages of a program.
//
// Parameters:
//   - program: the text of the program.
//   - o: the options.
//   - encapsulated: the program is a picture for a different document. Then the image has exactly the size of the bounding box.
func decode(program []byte, o *format.DecodeOptions, encapsulated bool) ([]*raster.Image, error) {
	page, hasPage := o.Defines.Get("page")
	c := readComments(program)
	box, ok := c.box, c.hasBox() && (encapsulated || !hasPage)
	if !ok { // The size of the paper, as in ImageMagick.
		size := geometry.Rect{Width: 612, Height: 792}
		if hasPage {
			geometry.Absolute(page, &size)
		}
		box = [4]float64{0, 0, float64(size.Width), float64(size.Height)}
	}
	crop, found := o.Defines.Get("eps:use-cropbox")
	resolution := pages.Density(o)
	area := box
	for i, density := range []float64{resolution.X, resolution.Y} {
		pixels := (box[2+i] - box[i]) * density / pages.Points
		if encapsulated && (!found || crop == "" || format.Enabled(&o.Defines, "eps:use-cropbox")) {
			pixels = math.Floor(pixels + 0.5)
		} else {
			pixels = math.Floor(pixels - 0.5)
		}
		area[2+i] = box[i] + max(pixels, 1)*pages.Points/density
	}
	document, err := draw.Document(bytes.NewReader(program), draw.Options{Box: area,
		Pixel: pages.Points / max(resolution.X, resolution.Y), Limits: draw.Limits})
	if err != nil {
		return nil, err
	}
	file, err := reader.Open(document)
	if err != nil {
		return nil, err
	}
	d := pages.Document{Document: file, Options: o, Resolution: resolution,
		Bounds: func(int) ([4]float64, error) { return area, nil },
		Finish: func(m *raster.Image, _ [4]float64) {
			for name, value := range c.properties.All {
				m.Properties.Set(name, value)
			}
			if ok && !hasPage {
				m.Properties.Set("ps:HiResBoundingBox", pages.BoxText(box))
			}
			for name, data := range c.profiles {
				m.SetProfile(name, data)
			}
		}}
	return d.Images()
}

// decodePreview reads a file that contains a PostScript program and a TIFF image. The result has the images of both.
func decodePreview(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	const header = 30
	data := s.Next(s.Left())
	if len(data) < header || !strings.HasPrefix(string(data), previewMark) {
		return nil, fmt.Errorf("the file is too short")
	}
	// part returns the bytes of a part. The header has its position and its size.
	part := func(at int) ([]byte, error) {
		start, size := uint64(binary.LittleEndian.Uint32(data[at:])), uint64(binary.LittleEndian.Uint32(data[at+4:]))
		if size == 0 {
			return nil, nil
		}
		if start < header || start+size > uint64(len(data)) {
			return nil, fmt.Errorf("the header has an incorrect position")
		}
		return data[start:][:size], nil
	}
	program, err := part(4)
	if err != nil {
		return nil, err
	}
	preview, err := part(20)
	if err != nil {
		return nil, err
	}
	if program == nil && preview == nil {
		return nil, fmt.Errorf("the file has no image")
	}
	var images []*raster.Image
	if program != nil {
		if images, err = decode(program, o, true); err != nil && preview == nil {
			return nil, err
		}
	}
	if preview != nil {
		more, err := format.Find("TIFF").Read(preview, o)
		if err != nil && len(images) == 0 {
			return nil, err
		}
		images = append(images, more...)
	}
	return images, nil
}

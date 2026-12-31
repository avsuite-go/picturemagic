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

// Changed: ported to Go from coders/djvu.c in ImageMagick 7.1.2-39. A changed copy of go-djvu decodes the pages, and not DjVuLibre.

// Package djvu reads the format DJVU, which is for scanned books.
//
// The file DETAILS.md gives the technical information.
package djvu

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"math"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/geometry"
	library "github.com/avsuite-go/picturemagic/media/internal/djvu"
	"github.com/avsuite-go/picturemagic/media/internal/pages"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// start is the first part of a file.
const start = "AT&TFORM"

// step changes a sample with 8 bits to a sample of an image.
const step = raster.Max / math.MaxUint8

// threshold is the brightness from which a gray pixel becomes white. This value gives the smallest difference from ImageMagick.
const threshold = 0.7

func init() {
	format.Register(&format.Format{Name: "DJVU", Description: "Deja vu", MIME: "image/vnd.djvu", SizeInFirst: true, Decode: decode,
		Detect: func(data []byte) bool { return bytes.HasPrefix(data, []byte(start)) }})
}

// decode reads the pages. It draws only those that the user selected. The others are images with one pixel. It is the function
// [format.Format.Decode].
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	document, err := library.Parse(s.Next(s.Left()))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", format.ErrCorrupt, err)
	}
	defer document.Close()
	if document.PageCount() == 0 {
		return nil, fmt.Errorf("%w: the document has no pages", format.ErrCorrupt)
	}
	selected := pages.Selection(o.Scenes)
	images := make([]*raster.Image, document.PageCount())
	for i := range images {
		if images[i], err = page(document, i, selected(i), o); err != nil {
			return nil, fmt.Errorf("page %d: %w", i+1, err)
		}
	}
	return images, nil
}

// page reads a page.
//
// Parameters:
//   - document: the file.
//   - number: the number of the page. The first page has the number 0.
//   - draw: tells if the image gets the picture. If not, it is an image with one pixel.
//   - o: the options.
func page(document *library.Document, number int, draw bool, o *format.DecodeOptions) (*raster.Image, error) {
	if !draw {
		return o.NewImage(1, 1, raster.SRGB)
	}
	info, err := document.PageInfo(number)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", format.ErrCorrupt, err)
	}
	content, err := document.Page(number)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", format.ErrCorrupt, err)
	}
	width, height, resolution := size(info, o)
	shrink := width <= info.Width && height <= info.Height
	drawn := library.PageInfo{Width: width, Height: height}
	if !shrink {
		drawn = info
	}
	if err := o.Reserve(1, info.Width, info.Height, 4); err != nil { // The library uses this memory.
		return nil, err
	}
	picture, err := document.Render(number, drawn.Width, drawn.Height)
	if errors.Is(err, library.ErrLayer) {
		return nil, fmt.Errorf("%w: %w", format.ErrUnsupported, err)
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %w", format.ErrCorrupt, err)
	}
	m, err := colors(picture, o)
	if err == nil && !shrink { // The library enlarges a page without new colors between the pixels.
		if err = o.Reserve(1, width, height, len(m.Channels())); err == nil {
			m, err = transform.Resize(m, width, height, transform.FilterOptions{Filter: transform.FilterTriangle})
		}
	}
	if err == nil && content.Bitonal() {
		m, err = blackWhite(m, o)
	}
	if err != nil {
		return nil, err
	}
	m.Resolution, m.Depth = resolution, 8
	return m, nil
}

// colors makes an image from the pixels of the library. As in ImageMagick, its color space is RGB.
//
// Parameters:
//   - picture: the pixels.
//   - o: the options.
func colors(picture *image.RGBA, o *format.DecodeOptions) (*raster.Image, error) {
	m, err := o.NewImage(picture.Rect.Dx(), picture.Rect.Dy(), raster.RGB)
	if err != nil {
		return nil, err
	}
	for i, j := 0, 0; i < len(picture.Pix); i, j = i+4, j+3 {
		for c := range 3 {
			m.Pix[j+c] = float32(picture.Pix[i+c]) * step
		}
	}
	return m, nil
}

// blackWhite makes the image of a page that has only a black layer. A page with a different size has gray pixels, which become black or
// white.
//
// Parameters:
//   - m: the page.
//   - o: the options.
func blackWhite(m *raster.Image, o *format.DecodeOptions) (*raster.Image, error) {
	result, err := o.NewImage(m.Width(), m.Height(), raster.GRAY, raster.Index)
	if err != nil {
		return nil, err
	}
	result.Palette = []raster.Color{{Alpha: raster.Max}, {Red: raster.Max, Green: raster.Max, Blue: raster.Max, Alpha: raster.Max}}
	gray, index := result.Offset(raster.Gray), result.Offset(raster.Index)
	for i, j := 0, 0; i < len(m.Pix); i, j = i+3, j+2 {
		if m.Pix[i] > threshold*raster.Max {
			result.Pix[j+gray], result.Pix[j+index] = raster.Max, 1
		}
	}
	return result, nil
}

// size returns the size and the resolution of the image of a page. The setting "density" changes them.
//
// Parameters:
//   - info: the properties of the page.
//   - o: the options.
func size(info library.PageInfo, o *format.DecodeOptions) (width, height int, resolution raster.Resolution) {
	resolution = raster.Resolution{X: float64(info.DPI), Y: float64(info.DPI)}
	text, found := o.Defines.Get("density")
	g, flags := geometry.Parse(text)
	if !found || !flags.Has(geometry.HasWidth) || g.Rho <= 0 || info.DPI <= 0 {
		return info.Width, info.Height, resolution
	}
	resolution.X, resolution.Y = g.Rho, g.Rho
	if flags.Has(geometry.HasHeight) && g.Sigma > 0 {
		resolution.Y = g.Sigma
	}
	scale := func(pixels int, wanted float64) int { return int(float64(pixels) * (wanted / float64(info.DPI))) }
	return scale(info.Width, resolution.X), scale(info.Height, resolution.Y), resolution
}

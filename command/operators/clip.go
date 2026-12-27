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

// Changed: ported to Go from ClipImagePath in MagickCore/image.c in ImageMagick 7.1.2-39.

package operators

import (
	"encoding/xml"
	"fmt"
	"io"
	"strings"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/command"
	drawing "github.com/avsuite-go/picturemagic/draw"
	"github.com/avsuite-go/picturemagic/metadata"
	"github.com/avsuite-go/picturemagic/raster"
)

// clipMask makes a mask from a path in the Photoshop resources of the image. "-clip" uses the first path, and "-clip-path" has the
// name of the path. The mask is white in the path, but for "+clip-path" it is black there.
func clipMask(c *command.Call, p *command.Picture) ([]float32, error) {
	name := "#1"
	if c.Option.Name != "-clip" {
		name = c.Arg()
	}
	key := metadata.ClippingPath + name
	text, found := metadata.Property(p.Image, key)
	if !found {
		return nil, fmt.Errorf("no clip path defined '%s'", p.File)
	}
	p.Properties.Set(key, text) // As in ImageMagick, the path becomes a property of the image.
	m, err := drawPath(text)
	if err != nil {
		return nil, fmt.Errorf("the clipping path in '%s': %w", p.File, err)
	}
	if !c.Plus() {
		m = colors.Negate(m, false, 0)
	}
	return m.Mask(p.Width(), p.Height(), colors.Meter(m)), nil
}

// pathImage is an SVG image from the function [metadata.Property].
type pathImage struct {
	Width  int `xml:"width,attr"`
	Height int `xml:"height,attr"`
	Path   struct {
		Data string `xml:"d,attr"`
	} `xml:"g>path"`
}

// drawPath draws the path of an SVG image in black on a white image.
//
// Parameters:
//   - text: the SVG image.
func drawPath(text string) (*raster.Image, error) {
	var image pathImage
	decoder := xml.NewDecoder(strings.NewReader(text))
	decoder.CharsetReader = func(_ string, r io.Reader) (io.Reader, error) { return r, nil } // The text has only ASCII characters.
	if err := decoder.Decode(&image); err != nil {
		return nil, err
	}
	m, err := raster.New(image.Width, image.Height, raster.SRGB)
	if err != nil {
		return nil, err
	}
	for i := range m.Pix {
		m.Pix[i] = raster.Max
	}
	return drawing.Commands(m, `fill black stroke black stroke-width 0 stroke-antialias 0 fill-rule evenodd path "`+image.Path.Data+`"`,
		drawing.NewSettings())
}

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

// Changed: ported to Go from CLIListOperatorImages in MagickWand/operation.c in ImageMagick 7.1.2-39.

package operators

import (
	"fmt"

	"github.com/avsuite-go/picturemagic/command"
	"github.com/avsuite-go/picturemagic/lookup"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// init registers the options that use an image as a table of colors.
func init() {
	command.Register("clut", command.Handler{List: func(c *command.Call, images []*command.Picture) ([]*command.Picture, error) {
		// If there are more images, the C program removes them.
		return replaceColors(c, images[0], images[min(1, len(images)-1)], images[0], lookup.Clut)
	}})
	command.Register("hald-clut", command.Handler{List: func(c *command.Call, images []*command.Picture) ([]*command.Picture, error) {
		table := images[len(images)-1]
		return replaceColors(c, images[0], table, table, haldMasked)
	}})
}

// haldMasked is the same as [lookup.Hald], but it obeys the write mask. The calculation adds an alpha channel. For an image with a mask,
// this is a separate step before the change of the colors.
func haldMasked(m, table *raster.Image, o lookup.Options) (*raster.Image, error) {
	if m.WriteMask == nil {
		return lookup.Hald(m, table, o)
	}
	return m.Steps(o.Channels, (*raster.Image).Blended, func(m *raster.Image) (*raster.Image, error) { return lookup.Hald(m, table, o) })
}

// replaceColors changes the colors of an image with a table, and returns a list with only the new image.
//
// Parameters:
//   - p, table: the image and the table. If they are the same, the table is missing.
//   - method: the image with the setting for the interpolation.
//   - work: the function of the package lookup.
func replaceColors(c *command.Call, p, table, method *command.Picture,
	work func(m, table *raster.Image, o lookup.Options) (*raster.Image, error)) ([]*command.Picture, error) {
	if p == table {
		return nil, fmt.Errorf("image sequence is required '%s'", c.Option.Name)
	}
	m, err := work(p.Image, table.Image, lookup.Options{
		Virtual:       named(c, table, "virtual-pixel", "virtualpixel", transform.ParseVirtualPixel),
		Interpolation: interpolation(c, method),
		Channels:      p.Selection,
	})
	if err == nil {
		m, err = m.Protect(p.Image, p.Selection)
	}
	if err != nil {
		return nil, err
	}
	return []*command.Picture{p.With(m)}, nil
}

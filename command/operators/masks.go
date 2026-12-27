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

// Changed: ported to Go from CLISimpleOperatorImage in MagickWand/operation.c, and from ClipImagePath in MagickCore/image.c in
// ImageMagick 7.1.2-39.

package operators

import (
	"errors"
	"fmt"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/command"
	"github.com/avsuite-go/picturemagic/raster"
)

// init registers the options for the masks and for the region that operations can change.
func init() {
	command.Register("read-mask", command.Handler{Image: masking(fileMask, func(m *raster.Image, mask []float32) *raster.Image {
		if mask == nil {
			return m.SetMasks(nil, nil) // As in ImageMagick, "+read-mask" also stops the write mask.
		}
		return m.SetMasks(mask, m.WriteMask)
	})})
	for name, source := range map[string]maskSource{
		"write-mask": fileMask, "clip-mask": fileMask, "region": regionMask, "clip": clipMask, "clip-path": clipMask,
	} {
		command.Register(name, command.Handler{Image: masking(source, func(m *raster.Image, mask []float32) *raster.Image {
			return m.SetMasks(m.ReadMask, mask)
		})})
	}
}

// maskSource makes the mask of an option for an image.
type maskSource func(c *command.Call, p *command.Picture) ([]float32, error)

// masking makes the function [command.Handler.Image] for an option that sets a mask. The sign "+" removes the mask, but
// "+clip-path" also sets one.
//
// Parameters:
//   - source: makes the mask.
//   - set: returns the image with the new mask.
func masking(source maskSource, set func(*raster.Image, []float32) *raster.Image) func(*command.Call, *command.Picture) (
	[]*command.Picture, error) {
	return func(c *command.Call, p *command.Picture) ([]*command.Picture, error) {
		var mask []float32
		if !c.Plus() || c.Option.Name == "+clip-path" {
			var err error
			if mask, err = source(c, p); err != nil {
				return nil, err
			}
		}
		result := p.Clone()
		m := *set(p.Image, mask)
		m.Type = raster.TypeUnknown
		result.Image, result.Tainted = &m, true
		return []*command.Picture{result}, nil
	}
}

// fileMask makes a mask from the brightness of the image in a file.
func fileMask(c *command.Call, p *command.Picture) ([]float32, error) {
	images, err := c.Read(c.Arg())
	if err != nil {
		return nil, err
	}
	if len(images) == 0 {
		return nil, c.Invalid(c.Arg())
	}
	m := images[0].Image
	return m.Mask(p.Width(), p.Height(), colors.Meter(m)), nil
}

// regionMask makes a mask that is black in an area of the image and white around it. Thus operations change only the area.
func regionMask(c *command.Call, p *command.Picture) ([]float32, error) {
	r, _, err := aligned(c, p)
	if err != nil {
		return nil, err
	}
	mask := make([]float32, p.Width()*p.Height())
	for i := range mask {
		if x, y := i%p.Width()-r.X, i/p.Width()-r.Y; x < 0 || x >= r.Width || y < 0 || y >= r.Height {
			mask[i] = raster.Max
		}
	}
	return mask, nil
}

// clipMask makes a mask from a path in the Photoshop resources of the image. The port cannot draw such a path yet.
func clipMask(_ *command.Call, p *command.Picture) ([]float32, error) {
	resources, _ := p.Profiles.Get("8bim")
	for id := range raster.Resources(resources) {
		if id >= 1999 && id <= 2998 {
			return nil, fmt.Errorf("the clipping path in '%s': %w", p.File, errors.ErrUnsupported)
		}
	}
	return nil, fmt.Errorf("no clip path defined '%s'", p.File)
}

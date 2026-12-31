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

// Changed: ported to Go from MagickWand/operation.c in ImageMagick 7.1.2-39.

package operators

import (
	"github.com/avsuite-go/picturemagic/command"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/internal/random"
	"github.com/avsuite-go/picturemagic/montage"
	"github.com/avsuite-go/picturemagic/raster"
)

// init registers the option.
func init() { register("polaroid", polaroid) }

// polaroid makes an image look like a photo from an instant camera. The argument is the angle. The option "+polaroid" uses a random
// angle. The property "caption" of the image is the text below the picture.
func polaroid(c *command.Call, p *command.Picture) (*raster.Image, error) {
	angle := 0.0
	if c.Plus() {
		angle = 22.5 * (random.New(c.Seed(p)).Next() - 0.5)
	} else {
		v, flags := geometry.Parse(c.Arg())
		if !flags.Has(geometry.HasWidth) {
			return nil, c.Invalid(c.Arg())
		}
		angle = v.Rho
	}
	caption, _ := p.Properties.Get("caption")
	caption, err := c.Expand(p, caption)
	if err != nil {
		return nil, err
	}
	rotation, err := distortion(c, p)
	if err != nil {
		return nil, err
	}
	return montage.Polaroid(p.Image, montage.PolaroidOptions{Caption: caption, Text: c.DrawSettings(p), BorderColor: borderColor(c, p),
		Angle: angle, Compose: composition(c, p), Effects: effectOptions(c, p), Rotate: rotation, Trim: trimOptions(c, p), Warn: c.Warn})
}

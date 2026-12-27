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

// Changed: ported to Go from CLISimpleOperatorImage and CLIListOperatorImages in MagickWand/operation.c in ImageMagick 7.1.2-39.

package operators

import (
	"github.com/avsuite-go/picturemagic/command"
	"github.com/avsuite-go/picturemagic/fx"
	"github.com/avsuite-go/picturemagic/raster"
)

// init registers the option that calculates an image with an expression. With "-", all images become one image. With "+", each image
// gets a new value.
func init() {
	command.Register("fx", command.Handler{Image: command.Single(expression),
		List: func(c *command.Call, images []*command.Picture) ([]*command.Picture, error) {
			m, err := expression(c, images[0])
			if err == nil && m == images[0].Image {
				return images, nil
			}
			if err != nil {
				return nil, err
			}
			if m, err = m.Protect(images[0].Image, images[0].Selection); err != nil {
				return nil, err
			}
			return []*command.Picture{images[0].With(m)}, nil
		}})
}

// expression calculates an image with the expression in the argument. If the expression is empty, the result is the image itself.
func expression(c *command.Call, p *command.Picture) (*raster.Image, error) {
	program, err := c.Expression(p, c.Arg())
	if err == fx.ErrEmpty {
		return p.Image, nil
	}
	if err != nil {
		return nil, err
	}
	return program.Apply()
}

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

// Changed: ported to Go from CLISimpleOperatorImage in MagickWand/operation.c in ImageMagick 7.1.2-39.

package operators

import (
	"errors"

	"github.com/avsuite-go/picturemagic/command"
	drawing "github.com/avsuite-go/picturemagic/draw"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/raster"
)

// init registers the options that write texts.
func init() { register("annotate", annotate) }

// annotate writes a text on an image. The first argument has the angles and the position, such as "30x30+10+20", and the second one is the
// text.
func annotate(c *command.Call, p *command.Picture) (*raster.Image, error) {
	v, flags := geometry.Parse(c.Arg())
	if flags == 0 {
		return nil, c.Invalid(c.Arg())
	}
	if !flags.Has(geometry.HasHeight) {
		v.Sigma = v.Rho
	}
	s := c.DrawSettings(p)
	x, y := drawing.Rotation(v.Rho), drawing.Rotation(v.Sigma)
	s.Affine = drawing.Affine{SX: x.SX, RX: x.RX, RY: y.RY, SY: y.SY}
	m, err := drawing.Annotate(p.Image, c.Args[1], drawing.Point{X: v.Xi, Y: v.Psi}, s)
	if err != nil && !errors.Is(err, drawing.ErrLetters) {
		return nil, err
	}
	return m, err
}

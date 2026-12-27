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
	"fmt"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/command"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/metadata"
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
	images, err := format.Decode([]byte(text), "SVG", nil)
	if err != nil {
		return nil, fmt.Errorf("the clipping path in '%s': %w", p.File, err)
	}
	m := images[0]
	if !c.Plus() {
		m = colors.Negate(m, false, 0)
	}
	return m.Mask(p.Width(), p.Height(), colors.Meter(m)), nil
}

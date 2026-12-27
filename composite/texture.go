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

// Changed: ported to Go from the function TextureImage of MagickCore/composite.c in ImageMagick 7.1.2-39.

package composite

import (
	"slices"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/raster"
)

// Texture puts copies of an image side by side on a canvas, and returns the result.
//
// Parameters:
//   - canvas: the image below. It does not change.
//   - texture: the image to repeat. It does not change. The function converts it to the color space of the canvas.
//   - method: the calculation of the colors. For [Copy], and for [Over] without transparent images, the position is only the start of the
//     pattern. For all other methods, there are no copies at the left and above the position.
//   - o: the settings. The first copy is at the position in the settings.
func Texture(canvas, texture *raster.Image, method Method, o Options) (*raster.Image, error) {
	canvas, err := canvas.Direct(false, false)
	if err != nil {
		return nil, err
	}
	if texture, err = texture.Direct(false, false); err != nil {
		return nil, err
	}
	if texture, err = colors.Convert(texture, canvas.Space, colors.Options{}); err != nil {
		return nil, err
	}
	columns, rows := texture.Width(), texture.Height()
	alpha := canvas.Has(raster.Alpha) || texture.Has(raster.Alpha)
	if method == Copy || method == Over && !alpha {
		m, err := canvas.NewLike(canvas.Width(), canvas.Height())
		if err != nil {
			return nil, err
		}
		copy(m.Pix, canvas.Pix)
		repeat(m, texture, remainder(o.X, columns), remainder(o.Y, rows))
		return m, nil
	}
	// One composition with all copies gives the same result as one composition for each copy.
	width, height := min(ceiling(canvas.Width(), columns), canvas.Width()-o.X), min(ceiling(canvas.Height(), rows), canvas.Height()-o.Y)
	if width <= 0 || height <= 0 {
		return canvas.Clone(), nil
	}
	all, err := texture.NewLike(width, height)
	if err != nil {
		return nil, err
	}
	repeat(all, texture, 0, 0)
	o.Area = SourceArea
	return Apply(canvas, all, method, o)
}

// ceiling returns the first multiple of step that is not less than n.
func ceiling(n, step int) int { return (n + step - 1) / step * step }

// remainder returns the position in a pattern, from 0 to size-1.
func remainder(v, size int) int { return (v%size + size) % size }

// repeat fills an image with copies of a texture. Channels that the texture does not have stay the same.
//
// Parameters:
//   - m: the image to fill.
//   - texture: the texture, with the same color space.
//   - left, top: the pixel of the texture for the first pixel of the image.
func repeat(m, texture *raster.Image, left, top int) {
	n, step := len(m.Channels()), len(texture.Channels())
	same := slices.Equal(m.Channels(), texture.Channels())
	for y := range m.Height() {
		row, source := m.Row(y), texture.Row((y+top)%texture.Height())
		if same {
			for i := copy(row, source[left*n:]); i < len(row); {
				i += copy(row[i:], source)
			}
			continue
		}
		for i, c := range texture.Channels() {
			offset := m.Offset(c)
			if offset < 0 {
				continue
			}
			for x := range m.Width() {
				row[x*n+offset] = source[(x+left)%texture.Width()*step+i]
			}
		}
	}
}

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

// Changed: ported to Go from ReshapePixelCache in MagickCore/cache.c in ImageMagick 7.1.2-39.

package transform

import "github.com/avsuite-go/picturemagic/raster"

// Reshape changes the size, but keeps the sequence of the pixels. For example, the first pixel of the second row can become a pixel of
// the first row.
//
// Parameters:
//   - m: the image. It does not change.
//   - width, height: the new size. If it has fewer pixels, the last pixels are lost. It must not have more pixels.
func Reshape(m *raster.Image, width, height int) (*raster.Image, error) {
	if width > 0 && height > m.Width()*m.Height()/width {
		return nil, raster.ErrSize
	}
	return m.Together(func(m *raster.Image) (*raster.Image, error) {
		result, err := m.NewLike(width, height)
		if err != nil {
			return nil, err
		}
		copy(result.Pix, m.Pix)
		return result, nil
	})
}

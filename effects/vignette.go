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

// Changed: ported to Go from VignetteImage in MagickCore/visual-effects.c in ImageMagick 7.1.2-39.

package effects

import (
	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/composite"
	"github.com/avsuite-go/picturemagic/draw"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/layers"
	"github.com/avsuite-go/picturemagic/morphology"
	"github.com/avsuite-go/picturemagic/raster"
)

// Vignette keeps an ellipse in the center of the image. The area around it slowly becomes the background color.
//
// Parameters:
//   - m: the image. It does not change.
//   - radius, sigma: the size of the blur at the edge of the ellipse. Refer to [morphology.Blur].
//   - x, y: the distances between the ellipse and the edges of the image. They must not be larger than half of the image.
//   - o: the settings.
func Vignette(m *raster.Image, radius, sigma float64, x, y int, o Options) (*raster.Image, error) {
	black := raster.Color{Alpha: raster.Max}
	if m.Space == raster.CMYK {
		black.Black = raster.Max
	}
	m, err := m.Direct(true, false)
	if err != nil {
		return nil, err
	}
	mask, err := m.NewFilled(m.Width(), m.Height(), black)
	if err != nil {
		return nil, err
	}
	s := draw.NewSettings()
	s.Fill, s.Stroke = raster.White, raster.White
	text := "ellipse "
	for _, v := range [...]float64{
		float64(m.Width()) / 2, float64(m.Height()) / 2, float64(m.Width())/2 - float64(x), float64(m.Height())/2 - float64(y),
	} {
		text += number.Format(v, 6) + ","
	}
	if mask, err = draw.Commands(mask, text+"0,360", s); err != nil {
		return nil, err
	}
	if mask, err = morphology.Blur(mask, radius, sigma, morphology.Options{Channels: o.Channels}); err != nil {
		return nil, err
	}
	if mask, err = colors.Relabel(mask, m.Space); err != nil {
		return nil, err
	}
	result, err := composite.Apply(m, mask, composite.Intensity, composite.Options{Area: composite.SourceArea, Channels: o.Channels})
	if err != nil {
		return nil, err
	}
	if result, err = layers.Merge([]layers.Layer{{Image: result, Method: composite.Over}}, layers.FirstPage, composite.Options{Channels: o.Channels}); err != nil {
		return nil, err
	}
	return colors.Convert(result, m.Space, colors.Options{})
}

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

// Changed: ported to Go from coders/gradient.c in ImageMagick 7.1.2-39.

// Package gradient makes images from colors that change from place to place. The names are GRADIENT and RADIAL-GRADIENT, and PLASMA and
// FRACTAL for random clouds.
//
// The text has two colors, such as "red-blue". The usual colors are white and black. The setting "size" in [format.DecodeOptions.Defines]
// gives the size, and the settings "gradient:..." change the shape. Refer to [gradient.New]. The setting "seed" selects the clouds.
package gradient

import (
	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/canvas"
	"github.com/avsuite-go/picturemagic/gradient"
	"github.com/avsuite-go/picturemagic/raster"
)

// init registers the names.
func init() {
	const clouds = "Plasma fractal image"
	format.Register(
		&format.Format{Name: "GRADIENT", PrefixOnly: true, Description: "Gradual linear passing from one shade to another", Single: true,
			Generate: generator(gradient.Linear)},
		&format.Format{Name: "RADIAL-GRADIENT", Module: "GRADIENT", PrefixOnly: true, Description: "Gradual radial passing from one shade to another",
			Single: true, Generate: generator(gradient.Radial)},
		&format.Format{Name: "PLASMA", PrefixOnly: true, Description: clouds, Single: true, Generate: plasma},
		&format.Format{Name: "FRACTAL", Module: "PLASMA", PrefixOnly: true, Description: clouds, Single: true, Generate: plasma},
	)
}

// generator returns the function that makes an image for a shape.
func generator(kind gradient.Kind) func(string, *format.DecodeOptions) ([]*raster.Image, error) {
	return func(text string, o *format.DecodeOptions) ([]*raster.Image, error) {
		m, err := paint(text, kind, o)
		if err != nil {
			return nil, err
		}
		return []*raster.Image{m}, nil
	}
}

// paint makes an image with a gradient.
//
// Parameters:
//   - text: the two colors, with the character "-" between them.
//   - kind: the shape.
//   - o: the options.
func paint(text string, kind gradient.Kind, o *format.DecodeOptions) (*raster.Image, error) {
	names := separate(text)
	var stops []gradient.Stop
	alpha := false
	for i, usual := range []string{"white", "black"} {
		if names[i] == "" {
			names[i] = usual
		}
		color, err := colors.Parse(names[i])
		if err != nil {
			return nil, err
		}
		stops = append(stops, gradient.Stop{Offset: float64(i), Color: color})
		alpha = alpha || color.HasAlpha
	}
	// The first color stays visible at the start, but a gradient with a transparent color needs an empty image.
	base := stops[0].Color
	if base.HasAlpha = alpha; alpha {
		base.Alpha = 0
	}
	m, err := canvas.New(base, o)
	if err != nil {
		return nil, err
	}
	g := gradient.New(kind, m.Width(), m.Height(), &o.Defines)
	g.Stops = stops
	return m, g.Paint(m)
}

// separate returns the names of the two colors. The character "-" in parentheses is a part of a color.
func separate(text string) [2]string {
	inside := false
	for i, c := range text {
		switch {
		case c == '(':
			inside = true
		case c == ')':
			inside = false
		case c == '-' && !inside:
			return [2]string{text[:i], text[i+1:]}
		}
	}
	return [2]string{text, ""}
}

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

// Changed: ported to Go from coders/xc.c and coders/null.c in ImageMagick 7.1.2-39.

// Package canvas makes images with one color. The names are XC, CANVAS and NULL.
//
// The setting "size" in [format.DecodeOptions.Defines] gives the size, such as "640x480". The usual size is one pixel. The setting
// "background" gives the color if the text has no color.
package canvas

import (
	"io"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/raster"
)

// init registers the names.
func init() {
	format.Register(
		&format.Format{Name: "XC", PrefixOnly: true, HostOrder: true, Description: "Constant image uniform color", Single: true, Generate: uniform},
		&format.Format{Name: "CANVAS", Module: "XC", PrefixOnly: true, HostOrder: true, Description: "Constant image uniform color", Single: true, Generate: uniform},
		&format.Format{Name: "NULL", PrefixOnly: true, Description: "Constant image of uniform color", Single: true, Generate: background, Encode: discard},
	)
}

// uniform makes an image with one color.
//
// Parameters:
//   - text: the color, or an empty text for the background color.
//   - o: the options.
func uniform(text string, o *format.DecodeOptions) ([]*raster.Image, error) {
	if text == "" {
		text, _ = o.Defines.Get("background")
	}
	color, err := colors.Parse(text)
	if err != nil {
		return nil, err
	}
	return one(New(color, o))
}

// one returns a list with one image, or an error.
func one(m *raster.Image, err error) ([]*raster.Image, error) {
	if err != nil {
		return nil, err
	}
	return []*raster.Image{m}, nil
}

// background makes an image with the background color. The text has no effect.
func background(_ string, o *format.DecodeOptions) ([]*raster.Image, error) {
	text, _ := o.Defines.Get("background")
	color, err := colors.Parse(text)
	if err != nil {
		return nil, err
	}
	color.Alpha, color.HasAlpha = raster.Max, true // The C program has an alpha channel, but it is opaque.
	return one(New(color, o))
}

// discard writes nothing.
func discard(io.Writer, []*raster.Image, *format.EncodeOptions) error { return nil }

// Size returns the size of a new image from the setting "size". The usual size is one pixel.
func Size(o *format.DecodeOptions) (width, height int) {
	size := geometry.Rect{}
	if text, found := o.Defines.Get("size"); found {
		geometry.Absolute(text, &size)
	}
	return max(size.Width, 1), max(size.Height, 1)
}

// New makes an image with a color in all pixels. The setting "size" gives its size.
//
// Parameters:
//   - color: the color. It also selects the color space and the alpha channel.
//   - o: the options.
func New(color colors.Spec, o *format.DecodeOptions) (*raster.Image, error) {
	width, height := Size(o)
	return Sized(color, width, height, o)
}

// Background returns the color of the setting "background" in the color space sRGB. The usual color is white.
func Background(o *format.DecodeOptions) colors.Spec {
	text, _ := o.Defines.Get("background")
	background, err := colors.Parse(text)
	if err != nil {
		background = colors.Spec{Color: raster.White}
	}
	if background.Space == raster.CMYK {
		background.Color = colors.ConvertColor(background.Color, raster.CMYK, raster.SRGB, colors.Options{})
	}
	background.Space = raster.SRGB
	return background
}

// Sized makes an image with a color in all pixels.
//
// Parameters:
//   - color: the color. It also selects the color space and the alpha channel.
//   - width, height: the size.
//   - o: the options.
func Sized(color colors.Spec, width, height int, o *format.DecodeOptions) (*raster.Image, error) {
	var more []raster.Channel
	if color.HasAlpha {
		more = []raster.Channel{raster.Alpha}
	}
	m, err := o.NewImage(width, height, color.Space, more...)
	if err != nil {
		return nil, err
	}
	values := map[raster.Channel]float32{raster.Red: color.Red, raster.Green: color.Green, raster.Blue: color.Blue,
		raster.Black: color.Black, raster.Alpha: color.Alpha}
	for i, channel := range m.Channels() {
		m.Pix[i] = values[channel]
	}
	// Each step copies all pixels that are ready, thus their number doubles.
	for done := len(m.Channels()); done < len(m.Pix); done *= 2 {
		copy(m.Pix[done:], m.Pix[:done])
	}
	return m, nil
}

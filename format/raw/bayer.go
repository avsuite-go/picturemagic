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

// Changed: ported to Go from coders/bayer.c in ImageMagick 7.1.2-39.

package raw

import (
	"fmt"
	"io"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// decodeBayer reads the samples of a camera sensor. Each pixel has only one color. In each square of four pixels, the first pixel is
// red, the last one is blue, and the two others are green. It is the function [format.Format.Decode].
func decodeBayer(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	images, err := grays.decode(s, o)
	if err != nil {
		return nil, err
	}
	m := images[0]
	if m.Width() < 2 || m.Height() < 2 {
		return nil, fmt.Errorf("%d×%d pixels: %w", m.Width(), m.Height(), format.ErrCorrupt)
	}
	half, _, err := geometry.Region("50%", m.Width(), m.Height())
	if err != nil {
		return nil, err
	}
	// These are the positions in a square: red, green, green, blue.
	var parts [4]*raster.Image
	for i := range parts {
		x, y := 0.25+0.5*float64(i%2), 0.25+0.5*float64(i/2)
		if parts[i], err = transform.Sample(m, half.Width, half.Height, x, y); err != nil {
			return nil, err
		}
	}
	small, err := o.NewImage(half.Width, half.Height, raster.SRGB)
	if err != nil {
		return nil, err
	}
	small.Depth = m.Depth
	for i := range half.Width * half.Height {
		small.Pix[3*i] = parts[0].Pix[i]
		small.Pix[3*i+1] = float32((float64(parts[1].Pix[i]) + float64(parts[2].Pix[i])) / 2)
		small.Pix[3*i+2] = parts[3].Pix[i]
	}
	full, _, err := geometry.Region("200%", half.Width, half.Height)
	if err != nil {
		return nil, err
	}
	name, _ := o.Defines.Get("filter")
	filter, _ := transform.ParseFilter(name)
	if m, err = transform.Resize(small, full.Width, full.Height, transform.FilterOptions{Filter: filter}); err != nil {
		return nil, err
	}
	return []*raster.Image{m}, nil
}

// encodeBayer keeps one color of each pixel, and writes the result as gray samples. As in ImageMagick, the file has only the first
// image. It is the function [format.Format.Encode].
func encodeBayer(w io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
	m, err := colors.Convert(images[0], raster.SRGB, colors.Options{})
	if err != nil {
		return err
	}
	mosaic, err := m.NewSpace(raster.GRAY)
	if err != nil {
		return err
	}
	n, step := len(m.Channels()), len(mosaic.Channels())
	for y := range m.Height() {
		from, to := m.Row(y), mosaic.Row(y)
		for x := range m.Width() {
			to[x*step] = from[x*n+x%2+y%2]
		}
	}
	return grays.write(w, mosaic, o)
}

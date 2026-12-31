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

// Changed: ported to Go from coders/hrz.c in ImageMagick 7.1.2-39.

// Package hrz reads and writes the pictures of slow-scan television, which amateur radio stations send. All pictures have 256×240 pixels,
// and each color component has 6 bits.
package hrz

import (
	"fmt"
	"io"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/rows"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// These are the size of all pictures, the number of bytes of a row, and the largest component. The two highest bits of a byte have
// no function.
const (
	width   = 256
	height  = 240
	stride  = 3 * width
	largest = 63
)

// init registers the name.
func init() {
	format.Register(&format.Format{Name: "HRZ", Description: "Slow Scan TeleVision", Single: true, Decode: decode, Encode: encode})
}

// decode reads the picture. It is the function [format.Format.Decode].
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	data := s.Next(stride * height)
	if data == nil {
		return nil, fmt.Errorf("pixels: %w", format.ErrCorrupt)
	}
	m, err := o.NewImage(width, height, raster.SRGB)
	if err != nil {
		return nil, err
	}
	m.Depth = 8
	row := make([]byte, stride)
	for y := range height {
		for x, v := range data[y*stride:][:stride] {
			v &= largest
			row[x] = v<<2 | v>>4
		}
		rows.RGB.Read(m, y, row)
	}
	return []*raster.Image{m}, nil
}

// encode changes the size of the first image and writes it. It is the function [format.Format.Encode].
func encode(w io.Writer, images []*raster.Image, _ *format.EncodeOptions) error {
	m, err := transform.Resize(images[0], width, height, transform.FilterOptions{})
	if err != nil {
		return err
	}
	if m, err = colors.Convert(m, raster.SRGB, colors.Options{}); err != nil {
		return err
	}
	data := make([]byte, stride*height)
	for y := range height {
		rows.RGB.Write(data[y*stride:][:stride], m, y)
	}
	for i := range data {
		data[i] /= 4
	}
	_, err = w.Write(data)
	return err
}

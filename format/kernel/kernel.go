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

// Changed: ported to Go from coders/kernel.c in ImageMagick 7.1.2-39.

// Package kernel writes an image as the argument of the options -morphology and -convolve. The intensity of a pixel is a number from 0
// to 1. A transparent pixel is not in the kernel.
package kernel

import (
	"fmt"
	"io"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/rows"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/raster"
)

// usualPrecision is the number of digits if there is no setting.
const usualPrecision = 6

// init registers the name.
func init() {
	format.Register(&format.Format{Name: "KERNEL", Description: "Morphology Kernel", Single: true, Encode: encode})
}

// encode writes the first image. It is the function [format.Format.Encode].
func encode(w io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
	m, err := rows.Color(images[0])
	if err != nil {
		return err
	}
	precision, found := format.Integer(&o.Defines, "precision")
	if !found || precision <= 0 {
		precision = usualPrecision
	}
	precision = min(precision, 17)
	out := fmt.Appendf(nil, "%dx%d:", m.Width(), m.Height())
	meter, alpha, first := colors.Meter(m), m.Offset(raster.Alpha), true
	m.EachPixel(func(p []float32) {
		if !first {
			out = append(out, ',')
		}
		first = false
		if alpha >= 0 && p[alpha] < raster.Max/2 {
			out = append(out, '-')
		} else {
			out = append(out, number.Format(float64(meter(p)*(1.0/raster.Max)), precision)...)
		}
	})
	_, err = w.Write(append(out, '\n'))
	return err
}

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

// Changed: ported to Go from coders/strimg.c in ImageMagick 7.1.2-39.

// Package strimg changes a text to a picture, and a picture to a text. Each byte of the text is one gray pixel.
package strimg

import (
	"errors"
	"io"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/internal/samples"
	"github.com/avsuite-go/picturemagic/raster"
)

// errEmpty is the error for a text without characters.
var errEmpty = errors.New("the text is empty")

// init registers the name.
func init() {
	format.Register(&format.Format{Name: "STRIMG", Description: "String to image and back", Single: true, Generate: generate, Encode: encode})
}

// generate makes a picture with one row from a text. It is the function [format.Format.Generate].
func generate(text string, o *format.DecodeOptions) (images []*raster.Image, err error) {
	if o.Expand != nil {
		if text, err = o.Expand(text); err != nil {
			return nil, err
		}
	}
	if text == "" {
		return nil, errEmpty
	}
	m, err := o.NewImage(len(text), 1, raster.GRAY)
	if err != nil {
		return nil, err
	}
	m.Depth = 8
	for i, b := range []byte(text) {
		m.Pix[i] = raster.From8(b)
	}
	return []*raster.Image{m}, nil
}

// encode writes one byte for each pixel of the first image. It is the function [format.Format.Encode].
func encode(w io.Writer, images []*raster.Image, _ *format.EncodeOptions) error {
	m, encoding := images[0], samples.Encoding{}
	gray, out := make([]float32, m.Width()), make([]byte, 0, m.Width()*m.Height())
	for y := range m.Height() {
		encoding.Gather(gray, m, y, samples.Gray, 1)
		for _, v := range gray {
			out = append(out, raster.To8(v))
		}
	}
	_, err := w.Write(out)
	return err
}

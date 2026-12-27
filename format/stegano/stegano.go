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

// Changed: ported to Go from coders/stegano.c in ImageMagick 7.1.2-39.

// Package stegano reads an image that is hidden in the lowest bits of a different image.
//
// The setting "size" in [format.DecodeOptions.Defines] gives the size of the hidden image and the number of the first pixel, such as
// "64x64+100". The function [format.DecodeOptions.Open] reads the large image.
package stegano

import (
	"errors"

	"github.com/avsuite-go/picturemagic/composite"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/raster"
)

// init registers the name.
func init() {
	format.Register(&format.Format{Name: "STEGANO", Description: "Steganographic image", Single: true, Generate: generate})
}

// errSize is the error if there is no size.
var errSize = errors.New("the setting \"size\" is necessary")

// generate reads a file and returns the image that is hidden in it.
//
// Parameters:
//   - name: the argument for the file.
//   - o: the options.
func generate(name string, o *format.DecodeOptions) ([]*raster.Image, error) {
	var area geometry.Rect
	text, _ := o.Defines.Get("size")
	if geometry.Absolute(text, &area); area.Width <= 0 || area.Height <= 0 {
		return nil, errSize
	}
	if o.Open == nil {
		return nil, format.ErrUnsupported
	}
	images, err := o.Open(name)
	if err != nil {
		return nil, err
	}
	m, err := composite.Reveal(images[0], area.Width, area.Height, area.X)
	if err != nil {
		return nil, err
	}
	return []*raster.Image{m}, nil
}

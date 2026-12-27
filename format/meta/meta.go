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

// Changed: ported to Go from coders/meta.c in ImageMagick 7.1.2-39.

// Package meta reads and writes files that have only one profile of an image, and no pixels. The names are ICC and ICM.
//
// The reader gives an image with one pixel, which has the profile. The setting "background" in [format.DecodeOptions.Defines] gives
// its color.
package meta

import (
	"errors"
	"io"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/raster"
)

// ErrMissing tells that the image does not have the profile.
var ErrMissing = errors.New("no color profile is available")

// init registers the names.
func init() {
	for _, name := range []string{"ICC", "ICM"} {
		c := coder{profile: "icc", missing: ErrMissing}
		format.Register(&format.Format{Name: name, Module: "META", Description: "ICC Color Profile", Single: true,
			Decode: c.decode, Encode: c.encode})
	}
}

// coder reads and writes the files of one profile without a change.
type coder struct {
	profile string // The name of the profile.
	missing error  // The error for an image without the profile.
}

// decode makes an image with the profile.
//
// Parameters:
//   - s: the file.
//   - o: the options.
func (c coder) decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	color := colors.Spec{Color: raster.White}
	if text, found := o.Defines.Get("background"); found {
		var err error
		if color, err = colors.Parse(text); err != nil {
			return nil, err
		}
	}
	m, err := o.NewImage(1, 1, raster.SRGB)
	if err != nil {
		return nil, err
	}
	if m, err = m.NewFilled(1, 1, color.Color); err != nil {
		return nil, err
	}
	m.Interlace = raster.InterlaceNone
	m.SetProfile(c.profile, s.Next(s.Left()))
	return []*raster.Image{m}, nil
}

// encode writes the profile of the first image.
//
// Parameters:
//   - w: the destination.
//   - images: the images.
func (c coder) encode(w io.Writer, images []*raster.Image, _ *format.EncodeOptions) error {
	data, found := images[0].Profiles.Get(c.profile)
	if !found {
		return c.missing
	}
	_, err := w.Write(data)
	return err
}

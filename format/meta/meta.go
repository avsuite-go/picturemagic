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

// Package meta reads and writes files that have only one profile of an image, and no pixels, such as ICC, IPTC, XMP and 8BIM.
//
// The reader gives an image with one pixel, which has the profile. The setting "background" in [format.DecodeOptions.Defines] gives
// its color.
package meta

import (
	"errors"
	"fmt"
	"io"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/raster"
)

// These errors tell why the functions cannot use a profile. The functions add details to them.
var (
	ErrMissing = errors.New("the profile is not available")
	ErrEmbed   = errors.New("the JPEG file cannot have the IPTC profile")
)

// coder has the functions for one format.
type coder struct {
	name, description string
	// read makes a profile from the bytes of a file. The first result is the name of the profile. It is empty if the image does not
	// get a profile.
	read func(data []byte, o *format.DecodeOptions) (name string, profile []byte, err error)
	// write makes the bytes of a file from the profiles of an image. It is nil if ImageMagick has no function.
	write func(m *raster.Image) ([]byte, error)
}

// coders has the formats. As in ImageMagick, the readers of EXIF, IPTCTEXT and IPTCWTEXT accept a file, but they do not use it.
var coders = []coder{
	{"8BIM", "Photoshop resource format", keep("8bim"), stored("8bim")},
	{"8BIMTEXT", "Photoshop resource text format", readText, writeResources},
	{"8BIMWTEXT", "Photoshop resource wide text format", readWideText, nil},
	{"APP1", "Raw application information", keep("app1"), stored("app1")},
	{"APP1JPEG", "Raw JPEG binary data", readJPEG, nil},
	{"EXIF", "Exif digital camera binary data", ignore, stored("exif")},
	{"ICC", "ICC Color Profile", keep("icc"), stored("icc")},
	{"ICM", "ICC Color Profile", keep("icc"), stored("icc")},
	{"IPTC", "IPTC Newsphoto", keep("iptc"), writeIPTC},
	{"IPTCTEXT", "IPTC Newsphoto text format", ignore, writeIPTCText},
	{"IPTCWTEXT", "IPTC Newsphoto text format", ignore, nil},
	{"XMP", "Adobe XML metadata", keep("xmp"), stored("xmp")},
}

// init registers the formats.
func init() {
	for _, c := range coders {
		f := &format.Format{Name: c.name, Module: "META", Description: c.description, Single: true, Hidden: true, Decode: c.decode}
		if c.write != nil {
			f.Encode = c.encode
		}
		format.Register(f)
	}
}

// keep returns the reader for a file that is the same as the profile.
//
// Parameters:
//   - name: the name of the profile.
func keep(name string) func([]byte, *format.DecodeOptions) (string, []byte, error) {
	return func(data []byte, _ *format.DecodeOptions) (string, []byte, error) {
		if len(data) == 0 { // ImageMagick starts with a memory of one byte.
			data = make([]byte, 1)
		}
		return name, data, nil
	}
}

// ignore is the reader for the formats that give no profile.
func ignore([]byte, *format.DecodeOptions) (string, []byte, error) { return "", nil, nil }

// stored returns the writer for a file that is the same as the profile.
//
// Parameters:
//   - name: the name of the profile.
func stored(name string) func(*raster.Image) ([]byte, error) {
	return func(m *raster.Image) ([]byte, error) {
		data, found := m.Profiles.Get(name)
		if !found {
			return nil, fmt.Errorf("%w: %s", ErrMissing, name)
		}
		return data, nil
	}
}

// decode makes an image with the profile.
//
// Parameters:
//   - s: the file.
//   - o: the options.
func (c coder) decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	name, data, err := c.read(s.Next(s.Left()), o)
	if err != nil {
		return nil, err
	}
	color := colors.Spec{Color: raster.White}
	if text, found := o.Defines.Get("background"); found {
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
	if name != "" {
		m.SetProfile(name, data)
	}
	return []*raster.Image{m}, nil
}

// encode writes the profile of the first image.
//
// Parameters:
//   - w: the destination.
//   - images: the images.
func (c coder) encode(w io.Writer, images []*raster.Image, _ *format.EncodeOptions) error {
	data, err := c.write(images[0])
	if err == nil {
		_, err = w.Write(data)
	}
	return err
}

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

// Changed: ported to Go from ProfileImage in MagickCore/profile.c and GetICCProperty in MagickCore/property.c in ImageMagick 7.1.2-39.

// Package profile adds profiles to images, removes them, and converts the samples from one color profile to another.
//
// A color profile (ICC) tells which colors the samples of an image give on a device, such as a camera, a screen or a printer. The
// calculations come from the module lcms, a port of Little CMS.
package profile

import (
	"bytes"
	"errors"
	"fmt"
	"strings"

	"github.com/avsuite-go/imagelibs/lcms"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/raster"
)

// These errors tell why an image cannot use a color profile. The functions add details to them.
var (
	ErrDamaged     = errors.New("the color profile is damaged")
	ErrUnsupported = errors.New("the color profile is for colors that an image cannot have")
	ErrTransform   = errors.New("unable to create color transform")
)

// Options has the settings for a conversion. The method for colors that the destination cannot show is [raster.Metadata.Intent].
type Options struct {
	// BlackPoint adjusts the brightness, so that the darkest color of the image becomes the darkest color of the destination.
	BlackPoint bool
}

// Apply adds a profile to an image. If the image already has a color profile, a new color profile also changes the samples to the
// colors of the new profile. A device link profile always changes the samples.
//
// If the error is [ErrDamaged], the result is the image without a change.
//
// Parameters:
//   - m: the image. It does not change.
//   - name: the name of the profile, such as "icc", "exif" or "xmp". The name "icm" is also for a color profile.
//   - data: the profile.
//   - o: the settings.
func Apply(m *raster.Image, name string, data []byte, o Options) (*raster.Image, error) {
	if !strings.EqualFold(name, "icc") && !strings.EqualFold(name, "icm") {
		return with(m, name, data), nil
	}
	old, present := m.Profiles.Get("icc")
	if present && bytes.Equal(old, data) {
		return m, nil
	}
	next, err := open(data)
	if err != nil {
		return m, err
	}
	var result *raster.Image
	switch {
	case present:
		first, err := open(old)
		if err != nil {
			return m, err
		}
		if result, err = convert(m, first, next, o); err != nil {
			return nil, err
		}
	case next.GetDeviceClass() == lcms.SigLinkClass:
		// The link has the two devices, and it is not a description of the result.
		return convert(m, next, nil, o)
	default:
		result = with(m, "", nil)
	}
	result.SetProfile(name, data)
	return result, nil
}

// Remove returns an image without some profiles.
//
// Parameters:
//   - m: the image. It does not change.
//   - names: the names, with commas between them. They can have wildcards, such as "*". The character "!" before a name keeps it.
func Remove(m *raster.Image, names string) *raster.Image {
	result := with(m, "", nil)
	for name := range m.Profiles.All {
		if format.IsMember(name, names) {
			result.RemoveProfile(name)
		}
	}
	return result
}

// with returns an image with one more profile. It uses the same samples.
//
// Parameters:
//   - m: the image. It does not change.
//   - name, data: the profile. Without data, the result has the same profiles.
func with(m *raster.Image, name string, data []byte) *raster.Image {
	result := *m
	result.Metadata = m.Metadata.Clone()
	result.SetProfile(name, data)
	return &result
}

// open reads a color profile.
func open(data []byte) (*lcms.Profile, error) {
	p, err := lcms.OpenProfileFromMem(data)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrDamaged, err)
	}
	return p, nil
}

// texts has the properties of a color profile.
var texts = []struct {
	name string
	info lcms.InfoType
}{
	{"icc:copyright", lcms.InfoCopyright}, {"icc:description", lcms.InfoDescription}, {"icc:manufacturer", lcms.InfoManufacturer},
	{"icc:model", lcms.InfoModel},
}

// Texts returns the texts in the color profile of an image, such as "icc:description". The result is empty if there is no profile, or
// if it is damaged.
//
// Parameters:
//   - m: the metadata of the image.
func Texts(m *raster.Metadata) raster.Properties {
	var result raster.Properties
	data, _ := m.Profiles.Get("icc")
	p, err := open(data)
	if err != nil {
		return result
	}
	for _, t := range texts {
		size := p.GetProfileInfoASCII(t.info, "en", "US", nil)
		if size == 0 {
			continue
		}
		text := make([]byte, size)
		p.GetProfileInfoASCII(t.info, "en", "US", text)
		text, _, _ = bytes.Cut(text, []byte{0})
		result.Set(t.name, string(text))
	}
	return result
}

// relabel changes the color space of an image that has only its own samples and metadata.
//
// Parameters:
//   - m: the image. It already has the channels of the color space.
//   - old: the color space of the samples before the conversion.
func relabel(m *raster.Image, old raster.Colorspace) {
	if m.Space != old {
		colors.SetLight(m)
	}
	alpha := raster.Type(0)
	if m.Has(raster.Alpha) {
		alpha = 1 // Each type with alpha is the subsequent constant.
	}
	switch m.Space {
	case raster.SRGB:
		m.Type = raster.TrueColor + alpha
	case raster.CMYK:
		m.Type = raster.ColorSeparation + alpha
	case raster.GRAY:
		m.Type = raster.Grayscale + alpha
	}
}

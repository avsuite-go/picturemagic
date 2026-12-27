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

// Changed: ported to Go from SyncImageProfiles in MagickCore/profile.c in ImageMagick 7.1.2-39.

package metadata

import (
	"bytes"
	"encoding/binary"
	"math"

	"github.com/avsuite-go/picturemagic/raster"
)

// Store returns an image whose profiles agree with its size, orientation, resolution, primary colors and gamma. It changes only the
// values that are already in the profiles. If there are no such profiles, the result is the same image.
//
// Parameters:
//   - m: the image. It does not change.
func Store(m *raster.Image) *raster.Image {
	result := *m
	result.Profiles = m.Profiles.Clone()
	for name, store := range map[string]func(profile []byte, m *raster.Image) []byte{
		"8bim": func(p []byte, m *raster.Image) []byte { p = bytes.Clone(p); storeResources(p, m); return p },
		"exif": func(p []byte, m *raster.Image) []byte { p = bytes.Clone(p); storeExif(p, m); return p },
		"xmp":  func(p []byte, m *raster.Image) []byte { return storeXMP(p, &m.Metadata) },
	} {
		if profile, found := m.Profiles.Get(name); found {
			result.Profiles.Set(name, store(profile, m))
		}
	}
	return &result
}

// storeExif writes the values of an image to an Exif profile.
//
// Parameters:
//   - profile: the profile. It changes.
//   - m: the image.
func storeExif(profile []byte, m *raster.Image) {
	e, found := findExif(profile)
	if !found {
		return
	}
	main, camera := int(e.order.Uint32(e.data[4:])), -1
	w := writer{e.order}
	primaries := m.Primaries()
	for t := range e.all {
		single := t.count == 1
		switch t.directory {
		case main:
			switch t.number {
			case tagWidth:
				w.dimension(t, m.Width())
			case tagHeight:
				w.dimension(t, m.Height())
			case tagOrientation:
				w.integer(t, int(m.Orientation))
			case tagUnit:
				w.integer(t, int(m.Resolution.Unit)+1)
			case tagResolutionX:
				w.resolution(t, m.Resolution.X)
			case tagResolutionY:
				w.resolution(t, m.Resolution.Y)
			case tagWhitePoint:
				if primaries.White.Y > 0 {
					w.points(t, primaries.White)
				}
			case tagPrimaries:
				if primaries.Red.Y > 0 && primaries.Green.Y > 0 && primaries.Blue.Y > 0 {
					w.points(t, primaries.Red, primaries.Green, primaries.Blue)
				}
			case tagExif:
				if t.format == formatLong && single {
					camera = int(int32(e.order.Uint32(t.value)))
				}
			}
		case camera:
			switch t.number {
			case tagPixelWidth:
				w.dimension(t, m.Width())
			case tagPixelHeight:
				w.dimension(t, m.Height())
			case tagGamma:
				if m.Gamma >= 1e-12 {
					w.rationals(t, 1/m.Gamma)
				}
			}
		}
	}
}

// writer changes the values of Exif tags. If the format of a tag is not the usual one, the tag does not change.
type writer struct{ order binary.ByteOrder }

// integer writes a small integer.
func (w writer) integer(t tag, v int) {
	switch {
	case t.count != 1:
	case t.format == formatShort:
		w.order.PutUint16(t.value, uint16(v))
	case t.format == formatLong:
		w.order.PutUint32(t.value, uint32(v))
	}
}

// dimension writes a width or a height. If the number is too large, the format of the tag changes to 32 bits.
func (w writer) dimension(t tag, v int) {
	if t.count == 1 && t.format == formatShort && v > math.MaxUint16 {
		w.order.PutUint16(t.entry[2:], formatLong)
		t.format = formatLong
	}
	w.integer(t, v)
}

// resolution writes the number of pixels in a unit of length as an integer.
func (w writer) resolution(t tag, v float64) {
	if t.format == formatRational && t.count == 1 {
		w.order.PutUint32(t.value, uint32(max(int64(v+0.5), 0)))
		w.order.PutUint32(t.value[4:], 1)
	}
}

// points writes positions on the chromaticity diagram.
func (w writer) points(t tag, points ...raster.Point) {
	var values []float64
	for _, p := range points {
		values = append(values, p.X, p.Y)
	}
	w.rationals(t, values...)
}

// rationals writes numbers as fractions with the same denominator.
func (w writer) rationals(t tag, values ...float64) {
	const denominator = 100000
	if t.format != formatRational || t.count != len(values) {
		return
	}
	for _, v := range values {
		if !(v >= 0 && float64(v*denominator)+0.5 < 1<<32) {
			return
		}
	}
	for i, v := range values {
		w.order.PutUint32(t.value[8*i:], uint32(float64(v*denominator)+0.5))
		w.order.PutUint32(t.value[8*i+4:], denominator)
	}
}

// storeResources writes the resolution of an image to a profile of Photoshop, and changes the Exif profile in it.
//
// Parameters:
//   - profile: the profile. It changes.
//   - m: the image.
func storeResources(profile []byte, m *raster.Image) {
	for id, contents := range raster.Resources(profile) {
		switch {
		case id == raster.ResolutionResource && len(contents) == 16:
			scale := 65536.0
			if m.Resolution.Unit == raster.PixelsPerCentimeter {
				scale *= 2.54
			}
			for i, v := range []float64{m.Resolution.X, m.Resolution.Y} {
				binary.BigEndian.PutUint32(contents[8*i:], uint32(int64(v*scale)))
				binary.BigEndian.PutUint16(contents[8*i+4:], uint16(m.Resolution.Unit))
			}
		case id == raster.ExifResource:
			storeExif(contents, m)
		}
	}
}

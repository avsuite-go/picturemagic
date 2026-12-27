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

// Changed: ported to Go from GetImageProperty in MagickCore/property.c in ImageMagick 7.1.2-39.

// Package metadata connects the profiles of an image with its properties, its orientation and its resolution.
//
// Many cameras write the correct orientation only in the Exif profile. [Load] copies such values to the image after a program
// reads a file. [Store] does the opposite before a program writes a file, so that the profile agrees with the image.
package metadata

import (
	"bytes"
	"strconv"
	"strings"

	"github.com/avsuite-go/picturemagic/raster"
)

// Property returns a property of an image. If the image does not have it, the function finds the value in the profiles.
//
// Parameters:
//   - m: the image.
//   - name: the name, such as "exif:Make". The name "iptc:2:120" selects the record 120 of the section 2 of an IPTC profile. The name
//     "8BIM:1999,2998:#1" selects the first path of Photoshop. Refer to DETAILS.md.
func Property(m *raster.Image, name string) (string, bool) {
	if value, found := m.Properties.Get(name); found {
		return value, true
	}
	prefix, key, _ := strings.Cut(name, ":")
	switch strings.ToLower(prefix) {
	case "exif":
		return exifProperty(&m.Metadata, key)
	case "8bim":
		return resourceProperty(m, key)
	case "iptc":
		return iptcProperty(&m.Metadata, key)
	}
	return "", false
}

// exifProperty returns the value of a tag of the Exif profile.
//
// Parameters:
//   - m: the metadata of the image.
//   - key: the name of the tag.
func exifProperty(m *raster.Metadata, key string) (string, bool) {
	profile, _ := m.Profiles.Get("exif")
	e, found := findExif(profile)
	if !found {
		return "", false
	}
	for t := range e.all {
		if !t.thumbnail && names[t.number] != "" && strings.EqualFold(names[t.number], key) {
			if value, found := t.text(e.order); found {
				return value, true
			}
		}
	}
	return "", false
}

// iptcProperty returns the values of a record of the IPTC profile, with semicolons between them.
//
// Parameters:
//   - m: the metadata of the image.
//   - key: the numbers of the section and of the record, such as "2:120".
func iptcProperty(m *raster.Metadata, key string) (string, bool) {
	section, record, _ := strings.Cut(key, ":")
	wanted := [2]int{-1, -1}
	for i, text := range []string{section, record} {
		var err error
		if wanted[i], err = strconv.Atoi(text); err != nil {
			return "", false
		}
	}
	profile, found := m.Profiles.Get("iptc")
	if !found {
		profile, _ = m.Profiles.Get("8bim")
	}
	const header, marker = 5, 0x1c
	var values []string
	for len(profile) >= header {
		if profile[0] != marker {
			profile = profile[1:]
			continue
		}
		size := int(profile[3])<<8 | int(profile[4])
		value := profile[header:min(header+size, len(profile))]
		if int(profile[1]) == wanted[0] && int(profile[2]) == wanted[1] {
			value, _, _ = bytes.Cut(value, []byte{0})
			values = append(values, string(value))
		}
		profile = profile[min(header+size, len(profile)):]
	}
	text := strings.Join(values, ";")
	return text, text != "" && text[0] != ';'
}

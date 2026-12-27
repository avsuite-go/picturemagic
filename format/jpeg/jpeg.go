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

// Changed: ported to Go from coders/jpeg.c in ImageMagick 7.1.2-39.

// Package jpeg reads and writes the formats JPEG, JPE, JPG, JPS and PJPEG. It also reads MPO, which has several pictures.
//
// The file DETAILS.md gives the technical information.
package jpeg

import (
	"fmt"
	"strings"

	codec "github.com/avsuite-go/imagelibs/jpeg"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/raster"
)

// These are the numbers of the markers with metadata.
const (
	markerAPP0    = 0xe0
	markerComment = 0xfe

	indexEXIF      = 1 // Also XMP.
	indexICC       = 2
	indexPhotoshop = 13
	indexAdobe     = 14 // Only the library uses this marker.
)

// These are the texts at the start of the markers.
const (
	iccName       = "ICC_PROFILE\x00"
	mpfName       = "MPF\x00"
	photoshopName = "Photoshop 3.0\x00"
	xmpName       = "http://ns.adobe.com/xap/1.0/\x00"
	exifName      = "Exif\x00\x00"
)

// These are the names of the properties and of the special settings.
const (
	propertyColors   = "jpeg:colorspace"
	propertySampling = "jpeg:sampling-factor"
	arithmeticCoding = "jpeg:arithmetic-coding"
)

// colorNumbers has the numbers that libjpeg uses for the color spaces. The property [propertyColors] contains them.
var colorNumbers = map[codec.ColorSpace]int{
	codec.ColorUnknown: 0, codec.ColorGray: 1, codec.ColorRGB: 2, codec.ColorYCbCr: 3, codec.ColorCMYK: 4, codec.ColorYCCK: 5,
}

func init() {
	const description = "Joint Photographic Experts Group JFIF format"
	detect := func(start []byte) bool { return strings.HasPrefix(string(start[:min(3, len(start))]), "\xff\xd8\xff") }
	for _, name := range []string{"JPE", "JPEG", "JPG", "PJPEG"} {
		f := &format.Format{Name: name, Module: "JPEG", Description: description, MIME: "image/jpeg", Single: true,
			Decode: decode, Encode: encode}
		if name == "JPEG" {
			f.Detect = detect
		}
		format.Register(f)
	}
	format.Register(
		// The writer of JPS makes one picture from all images, thus the format is not Single.
		&format.Format{Name: "JPS", Module: "JPEG", Description: description, MIME: "image/jpeg", Decode: decode, Encode: encodeStereo},
		&format.Format{Name: "MPO", Module: "JPEG", Description: description, MIME: "image/jpeg", Detect: detect, ByName: true,
			Decode: decodeAll},
	)
}

// corrupt returns the error for a file that the library refuses.
func corrupt(err error) error { return fmt.Errorf("%w: %v", format.ErrCorrupt, err) }

// transform returns the algorithm for the setting "jpeg:dct-method".
//
// Parameters:
//   - defines: the settings.
//   - usual: the algorithm if the setting is not there.
func transform(defines *raster.Properties, usual codec.DCTMethod) codec.DCTMethod {
	name, found := defines.Get("jpeg:dct-method")
	if !found {
		return usual
	}
	switch strings.ToLower(name) {
	case "fastest", "ifast":
		return codec.DCTFast
	case "float":
		return codec.DCTFloat
	default:
		return codec.DCTSlow
	}
}

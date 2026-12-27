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

// Changed: ported to Go from coders/jxl.c in ImageMagick 7.1.2-39.

// Package jxl reads and writes the format JXL, which is JPEG XL.
//
// The file DETAILS.md gives the technical information.
package jxl

import (
	"errors"
	"fmt"
	"strings"

	codec "github.com/avsuite-go/imagelibs/jxl"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/raster"
)

const (
	quantumFormat = "quantum:format" // The name of the property that tells the type of the samples.
	floatingPoint = "floating-point"
	exifName      = "Exif\x00\x00" // Some Exif profiles start with this text from a JPEG file.
	usualTicks    = 100            // The number of ticks in a second, if the image does not give it.
)

func init() {
	format.Register(&format.Format{Name: "JXL", Description: "JPEG XL (ISO/IEC 18181)", MIME: "image/jxl", Detect: detect,
		Decode: decode, Encode: encode})
}

// detect tells if a file is JPEG XL. The file can have a container, or only the data of the picture.
//
// Parameters:
//   - start: the start of the file.
func detect(start []byte) bool {
	text := string(start[:min(12, len(start))])
	return strings.HasPrefix(text, "\xff\x0a") || text == "\x00\x00\x00\x0cJXL \r\n\x87\n"
}

// sampleLayout returns the type of the samples between the library and this package, for the library and for [raster].
//
// Parameters:
//   - depth: the number of bits of a sample.
//   - properties: the properties of the image. A property can select floating-point samples.
func sampleLayout(depth int, properties *raster.Properties) (codec.SampleType, raster.Layout) {
	kind, _ := properties.Get(quantumFormat)
	switch {
	case depth <= 8:
		return codec.Uint8, raster.Layout{Depth: 8}
	case depth <= 16 && !strings.EqualFold(kind, floatingPoint):
		return codec.Uint16, raster.Layout{Depth: 16, LittleEndian: true}
	default:
		return codec.Float32, raster.Layout{Depth: 32, Float: true, LittleEndian: true}
	}
}

// failure changes an error of the library to an error of the package format.
func failure(err error) error {
	reason := format.ErrCorrupt
	if errors.Is(err, codec.ErrUnsupported) || errors.Is(err, codec.ErrOption) {
		reason = format.ErrUnsupported
	}
	return fmt.Errorf("%w: %v", reason, err)
}

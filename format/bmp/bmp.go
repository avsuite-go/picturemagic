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

// Changed: ported to Go from coders/bmp.c and coders/dib.c in ImageMagick 7.1.2-39.

// Package bmp reads and writes the bitmap formats of Windows and OS/2.
//
//	BMP     writes version 4 or 5 of the header
//	BMP2    writes the header of OS/2, with 12 bytes
//	BMP3    writes the header of Windows 3, with 40 bytes
//	DIB     a file without the first 14 bytes, thus it starts with the header
//	ICODIB  a DIB with a transparency mask after the pixels, as in an icon
//
// The first row in a file is at the bottom of the image. If the height is negative, the first row is at the top.
package bmp

import (
	"bytes"
	"fmt"
	"strings"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/raster"
)

// init registers the names.
func init() {
	for name, description := range map[string]string{
		"BMP":  "Microsoft Windows bitmap image",
		"BMP2": "Microsoft Windows bitmap image (V2)",
		"BMP3": "Microsoft Windows bitmap image (V3)",
	} {
		format.Register(&format.Format{Name: name, Module: "BMP", Description: description, MIME: "image/bmp", Single: true,
			Detect: isBMP, Decode: decode, Encode: encode})
	}
	const packed = "Microsoft Windows 3.X Packed Device-Independent Bitmap"
	format.Register(
		&format.Format{Name: "DIB", Description: packed, Single: true, Detect: isDIB, Decode: decodeDIB, Encode: encodeDIB},
		&format.Format{Name: "ICODIB", Module: "DIB", Description: packed, Single: true, Decode: decodeIconDIB},
	)
}

// isBMP tells if a file starts with one of the letter pairs of a bitmap.
func isBMP(start []byte) bool {
	if len(start) < 2 {
		return false
	}
	switch string(start[:2]) {
	case "BA", "BM", "CI", "CP", "IC", "PT":
		return true
	}
	return false
}

// isDIB tells if a file starts with the size of the usual header, which is 40 bytes.
func isDIB(start []byte) bool { return bytes.HasPrefix(start, []byte{40, 0}) }

// These are the values of the field compression in the header.
const (
	methodNone           = 0
	methodRLE8           = 1
	methodRLE4           = 2
	methodBitfields      = 3
	methodJPEG           = 4
	methodPNG            = 5
	methodAlphaBitfields = 6
)

// Sizes and marks in the header.
const (
	fileHeaderSize  = 14
	version2Size    = 12
	version3Size    = 40
	version4Size    = 108
	version5Size    = 124
	embeddedProfile = 0x4D424544 // The file contains a color profile.
	standardSpace   = 0x73524742 // The colors are SRGB.
)

// intents has the number of each method in the header of version 5.
var intents = map[raster.Intent]uint32{raster.Saturation: 1, raster.Relative: 2, raster.Perceptual: 4, raster.Absolute: 8}

// header has the fields that all versions with 40 or more bytes have, in the order of the file.
type header struct {
	size             uint32
	width, height    int
	planes, bits     int
	compression      uint32
	imageSize        uint32
	xPixels, yPixels uint32 // The number of pixels in a meter.
	colors           uint32
	important        uint32 // The number of colors that are necessary.
}

// upward tells that the first row in the file is at the bottom of the image.
func (h *header) upward() bool { return h.height >= 0 }

// invalid returns the error for a part of a file that is not correct.
func invalid(part string) error { return fmt.Errorf("%s: %w", part, format.ErrCorrupt) }

// enabled tells if a special setting has a value that means yes.
//
// Parameters:
//   - defines: the settings.
//   - name: the name of the setting.
func enabled(defines *raster.Properties, name string) bool {
	value, _ := defines.Get(name)
	switch strings.ToLower(value) {
	case "true", "on", "yes", "1":
		return true
	}
	return false
}

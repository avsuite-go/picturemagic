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

// Changed: ported to Go from coders/pnm.c in ImageMagick 7.1.2-39.

// Package pnm reads and writes the portable formats PBM, PGM, PPM, PAM, PFM and PHM.
//
// A file starts with the letter P and a character that selects the variant:
//
//	1, 4  black and white, as text or as bits
//	2, 5  gray, as text or as bytes
//	3, 6  color, as text or as bytes
//	7     all of these and an alpha channel, as bytes
//	f, F  floating-point numbers with 32 bits, gray or color
//	h, H  floating-point numbers with 16 bits, gray or color
package pnm

import (
	"strings"

	"github.com/avsuite-go/picturemagic/format"
)

// variants has the characters that can come after the letter P.
const variants = "1234567fFhH"

// commentProperty is the name of the property that contains the comments of a file.
const commentProperty = "comment"

// init registers the names. All names have the same reader and writer.
func init() {
	for _, f := range []format.Format{
		{Name: "PAM", Description: "Common 2-dimensional bitmap format", MIME: "image/x-portable-anymap"},
		{Name: "PBM", Description: "Portable bitmap format (black and white)", MIME: "image/x-portable-bitmap"},
		{Name: "PFM", Description: "Portable float format"},
		{Name: "PGM", Description: "Portable graymap format (gray scale)", MIME: "image/x-portable-greymap"},
		{Name: "PHM", Description: "Portable half float format"},
		{Name: "PNM", Description: "Portable anymap", MIME: "image/x-portable-pixmap", Detect: detect},
		{Name: "PPM", Description: "Portable pixmap format (color)", MIME: "image/x-portable-pixmap"},
	} {
		f.Decode, f.Encode = decode, encode
		format.Register(&f)
	}
}

// detect tells if a file starts with the letter P and the character of a variant.
func detect(start []byte) bool {
	return len(start) >= 2 && start[0] == 'P' && strings.IndexByte(variants, start[1]) >= 0
}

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

// commentProperty is the name of the property that contains the comments of a file.
const commentProperty = "comment"

// init registers the names. All names have the same reader and writer.
func init() {
	for _, v := range []struct {
		format.Format
		variants string // The characters that can come after the letter P in a file with this name.
	}{
		{format.Format{Name: "PAM", Description: "Common 2-dimensional bitmap format", MIME: "image/x-portable-anymap"}, "7"},
		{format.Format{Name: "PBM", Description: "Portable bitmap format (black and white)", MIME: "image/x-portable-bitmap"}, "14"},
		{format.Format{Name: "PFM", Description: "Portable float format"}, "fF"},
		{format.Format{Name: "PGM", Description: "Portable graymap format (gray scale)", MIME: "image/x-portable-greymap"}, "25"},
		{format.Format{Name: "PHM", Description: "Portable half float format"}, "hH"},
		{format.Format{Name: "PNM", Description: "Portable anymap", MIME: "image/x-portable-pixmap"}, ""},
		{format.Format{Name: "PPM", Description: "Portable pixmap format (color)", MIME: "image/x-portable-pixmap"}, "36"},
	} {
		v.Module, v.Decode, v.Encode = "PNM", decode, encode
		v.Detect = func(start []byte) bool {
			return len(start) >= 2 && start[0] == 'P' && strings.IndexByte(v.variants, start[1]) >= 0
		}
		format.Register(&v.Format)
	}
}

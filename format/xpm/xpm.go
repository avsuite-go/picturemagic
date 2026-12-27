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

// Changed: ported to Go from coders/xpm.c in ImageMagick 7.1.2-39.

// Package xpm reads and writes the images with a palette of the X Window System. A file is C source code with texts. Each pixel has
// one to three characters that select a color.
//
// The names XPM and PM are for the same files. The writer for PICON makes small icons with a fixed set of colors.
package xpm

import (
	"fmt"
	"strings"

	"github.com/avsuite-go/picturemagic/format"
)

// init registers the names.
func init() {
	xpm := format.Format{Name: "XPM", Description: "X Windows system pixmap (color)", Single: true, Decode: decode, Encode: encode}
	pm, picon := xpm, xpm
	pm.Name, pm.Module = "PM", "XPM"
	picon.Name, picon.Module, picon.Description, picon.Encode = "PICON", "XPM", "Personal Icon", encodeIcon
	xpm.Detect = isXPM
	format.Register(&xpm, &pm, &picon)
}

// isXPM tells if a file starts with the comment of this format.
func isXPM(start []byte) bool {
	return len(start) >= 9 && strings.EqualFold(string(start[1:8]), "* XPM *")
}

// symbolic is the start of the names of the properties that have the symbolic name of a color.
const symbolic = "xpm:symbolic."

// invalid returns the error for a damaged part of a file.
func invalid(part string) error { return fmt.Errorf("%s: %w", part, format.ErrCorrupt) }

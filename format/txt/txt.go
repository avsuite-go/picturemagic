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

// Changed: ported to Go from coders/txt.c in ImageMagick 7.1.2-39.

// Package txt reads and writes images as text. The names are TXT, SPARSE-COLOR, DEBUG and FTXT.
//
// TXT has a line for each pixel, with the position, the samples and two forms of the color. SPARSE-COLOR has the text for the option
// -sparse-color, with the opaque pixels only. The port can only write it. DEBUG has the exact samples, and it is also only for
// writing. FTXT has a text for each pixel that agrees with a pattern from the user.
package txt

import (
	"regexp"
	"strings"

	"github.com/avsuite-go/picturemagic/format"
)

// signature is the start of the first line of an image.
const signature = "# ImageMagick pixel enumeration:"

// start is the start of a file: two numbers for the size, one more number and a text.
var start = regexp.MustCompile(`^(?i:` + signature + `)\s*[-+]?\d+,\s*[-+]?\d+,\s*[-+]?\d+,\s*[^\s\x00]`)

// init registers the names.
func init() {
	format.Register(
		&format.Format{Name: "TXT", HostOrder: true, Description: "Text", Decode: decode, Encode: encode,
			Detect: func(data []byte) bool { return start.Match(data) }},
		&format.Format{Name: "SPARSE-COLOR", Module: "TXT", Description: "Sparse Color", Encode: encode},
		&format.Format{Name: "DEBUG", Description: "Image pixel values for debugging", Hidden: true, Encode: encodeDebug},
		&format.Format{Name: "FTXT", Description: "Formatted text image", Single: true, Decode: decodePattern, Encode: encodePattern,
			Detect: func(data []byte) bool { return len(data) >= 7 && strings.EqualFold(string(data[:7]), "id=ftxt") }})
}

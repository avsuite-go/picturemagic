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

// Changed: ported to Go from coders/gif.c in ImageMagick 7.1.2-39.

// Package gif reads and writes GIF files, with animations.
//
// The name GIF87 writes the older version, which has no transparency, no animation and no comments.
package gif

import (
	"bytes"
	"fmt"
	"iter"

	"github.com/avsuite-go/picturemagic/format"
)

// These are the first bytes of the blocks in a file.
const (
	blockImage     = ','
	blockExtension = '!'
	blockEnd       = ';'
)

// These are the types of the extension blocks.
const (
	extensionControl     = 0xf9 // The transparent color and the time of the next image.
	extensionComment     = 0xfe
	extensionApplication = 0xff
)

// These are the names of the application blocks that have a special meaning.
const (
	applicationLoop  = "NETSCAPE2.0"
	applicationGamma = "ImageMagick"
	nameSize         = 11
)

// profiles has the names of the application blocks that contain a profile with a different name in the image. All others get the
// prefix "gif:".
var profiles = map[string]string{"icc": "ICCRGBG1012", "8bim": "MGK8BIM0000", "iptc": "MGKIPTC0000"}

const otherProfile = "gif:"

// init registers the names.
func init() {
	const description, mime = "CompuServe graphics interchange format", "image/gif"
	format.Register(
		&format.Format{Name: "GIF", Description: description, MIME: mime, Detect: isGIF, Decode: decode, Encode: encode},
		&format.Format{Name: "GIF87", Module: "GIF", Description: description, MIME: mime, Single: true, Detect: isGIF, Decode: decode, Encode: encode87},
	)
}

// isGIF tells if a file starts with the letters of a GIF file.
func isGIF(start []byte) bool { return bytes.HasPrefix(start, []byte("GIF8")) }

// invalid returns the error for a part of a file that is not correct.
func invalid(part string) error { return fmt.Errorf("%s: %w", part, format.ErrCorrupt) }

// interlaced returns the rows of an image in the order of an interlaced file.
//
// Parameters:
//   - height: the number of rows.
func interlaced(height int) iter.Seq[int] {
	return func(yield func(int) bool) {
		for _, pass := range [...]struct{ start, step int }{{0, 8}, {4, 8}, {2, 4}, {1, 2}} {
			for y := pass.start; y < height; y += pass.step {
				if !yield(y) {
					return
				}
			}
		}
	}
}

// progressive returns the rows of an image from the top to the bottom.
//
// Parameters:
//   - height: the number of rows.
func progressive(height int) iter.Seq[int] {
	return func(yield func(int) bool) {
		for y := range height {
			if !yield(y) {
				return
			}
		}
	}
}

// order returns the rows of an image in the order of the file.
//
// Parameters:
//   - height: the number of rows.
//   - interlace: selects the order of an interlaced file.
func order(height int, interlace bool) iter.Seq[int] {
	if interlace {
		return interlaced(height)
	}
	return progressive(height)
}

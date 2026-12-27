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

// Changed: ported to Go from coders/icon.c in ImageMagick 7.1.2-39.

// Package ico reads and writes the icons and cursors of Windows.
//
// A file has a list of images. Each image is a bitmap with a transparency mask, or a PNG file. The names are ICO, CUR, ICON and ICN.
package ico

import (
	"fmt"

	"github.com/avsuite-go/picturemagic/format"
)

// Sizes of the parts of a file.
const (
	directorySize = 6  // The start of the file.
	entrySize     = 16 // The entry of an image in the list.
	headerSize    = 40 // The header of a bitmap.
	maxImages     = 1024
)

// init registers the names. All names have the same reader and writer.
func init() {
	for _, name := range []string{"CUR", "ICN", "ICO", "ICON"} {
		format.Register(&format.Format{Name: name, Module: "ICON", Description: "Microsoft icon", Single: name != "ICO",
			Decode: decode, Encode: encode})
	}
}

// invalid returns the error for a part of a file that is not correct.
func invalid(part string) error { return fmt.Errorf("%s: %w", part, format.ErrCorrupt) }

// png returns a format for the images in an icon that are PNG files.
//
// Parameters:
//   - name: the name of the format.
func png(name string) (*format.Format, error) {
	if f := format.Find(name); f != nil {
		return f, nil
	}
	return nil, fmt.Errorf("an icon that contains %s: %w", name, format.ErrUnsupported)
}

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

// Changed: ported to Go from coders/pict.c in ImageMagick 7.1.2-39.

// Package pict reads and writes pictures of the Apple Macintosh, which have the format QuickDraw.
//
// A file is a list of drawing commands. The package draws the images with colors, and JPEG images. As in ImageMagick, it ignores the
// commands for lines, shapes and texts, and the images with only black and white pixels that have no palette.
package pict

import (
	"fmt"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/raster"
)

// init registers the formats.
func init() {
	for _, name := range []string{"PCT", "PICT"} {
		format.Register(&format.Format{
			Name: name, Module: "PICT", Description: "Apple Macintosh QuickDraw/PICT", Single: true, Detect: detect, Decode: decode, Encode: encode,
		})
	}
}

const (
	headerSize   = 512    // The bytes before the picture, which programs can use for their data.
	shortName    = "PICT" // The start of a picture in a document. It is there instead of the header.
	usualDensity = 72
	hasPalette   = 0x8000 // The flag in the size of a row for an image with a description of its pixels.
	narrow       = 8      // An image with fewer bytes in a row has no compression.
	wide         = 250    // The size of a compressed row has two bytes if the row is longer.
)

// These are the numbers of the commands that change the result.
const (
	opClip          = 0x01
	opBackPattern   = 0x12
	opFillPattern   = 0x14
	opBackColor     = 0x1b
	opFramePolygon  = 0x70
	opLastPolygon   = 0x77
	opBits          = 0x90
	opBitsRegion    = 0x91
	opPacked        = 0x98
	opPackedRegion  = 0x99
	opDirect        = 0x9a
	opDirectRegion  = 0x9b
	opComment       = 0xa1
	opEnd           = 0xff
	opHeader        = 0xc00
	opJPEG          = 0x8200
	commentICC      = 0xe0
	commentIPTC     = 0x1f2
	jpegDescription = 154 // The number of bytes before a JPEG image.
)

// corrupt returns the error for a file with incorrect data.
func corrupt(text string) error { return fmt.Errorf("%s: %w", text, format.ErrCorrupt) }

// detect tells if a file has this format. It is the function [format.Format.Detect].
func detect(start []byte) bool {
	const at = headerSize + 10 // The position of the command for the version.
	if len(start) >= 12 && string(start[:len(shortName)]) == shortName {
		return true
	}
	return len(start) >= headerSize+16 && string(start[at:at+6]) == "\x00\x11\x02\xff\x0c\x00"
}

// rectangle is a part of the picture, in pixels.
type rectangle struct{ top, left, bottom, right int }

// width returns the number of columns.
func (r rectangle) width() int { return r.right - r.left }

// height returns the number of rows.
func (r rectangle) height() int { return r.bottom - r.top }

// pixmap tells how a file stores the pixels of an image.
type pixmap struct {
	resolution raster.Resolution
	bits       int // The number of bits of a pixel, from 1 to 32.
	components int // The number of components of a pixel, from 1 to 4. The fourth component is alpha.
	depth      int // The number of bits of a component.
}

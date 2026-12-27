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

// Changed: ported to Go from coders/xwd.c in ImageMagick 7.1.2-39.

// Package xwd reads and writes the dumps of windows of the X Window System.
package xwd

import (
	"bytes"
	"fmt"

	"github.com/avsuite-go/picturemagic/format"
)

// init registers the name.
func init() {
	format.Register(&format.Format{Name: "XWD", Description: "X Windows system window dump (color)", Single: true, Detect: isXWD,
		Decode: decode, Encode: encode})
}

// header has the numbers at the start of a file.
type header struct {
	Size          uint32 // The number of bytes before the palette. They include the name of the window.
	Version       uint32
	Format        uint32
	Depth         uint32
	Width, Height uint32
	Offset        uint32 // The number of pixels before the first pixel of a row.
	ByteOrder     uint32
	Unit          uint32 // The number of bits of a group. The order of the bytes and bits is for a group.
	BitOrder      uint32
	Pad           uint32 // The number of bits of a row is a multiple of this number.
	Bits          uint32 // The number of bits of a pixel in the file.
	Stride        uint32 // The number of bytes of a row. The value 0 selects the smallest possible number.
	Class         uint32
	Masks         [3]uint32 // The bits of red, green and blue.
	ComponentBits uint32
	PaletteSize   uint32
	Colors        uint32 // The number of colors in the file.
	WindowWidth   uint32
	WindowHeight  uint32
	WindowX       uint32
	WindowY       uint32
	Border        uint32
}

const (
	headerSize = 100
	version    = 7
)

// These are the layouts of the pixels.
const (
	formatBitmap = 0 // One bit for each pixel.
	formatPlanes = 1 // The file has first the highest bit of all pixels, then the next bit.
	formatPixels = 2 // All bits of a pixel are adjacent.
)

// msbFirst is the order that starts with the high bits.
const msbFirst = 1

// These are the classes of screens.
const (
	classGray      = 1 // This class and the one before it have only grays.
	classPalette   = 3 // This class and the one before it have a palette.
	classDirect    = 5 // This class and the one before it have components.
	colorSize      = 12
	colorAll       = 7 // The color has the components red, green and blue.
	maxPixelsOfRow = 65535
)

// color is a color of the palette.
type color struct {
	Pixel            uint32
	Red, Green, Blue uint16
	Flags, _         uint8
}

// isXWD tells if a file has this format. The numbers can have the two orders of bytes, but the reader accepts only one of them.
func isXWD(start []byte) bool {
	return len(start) >= 8 && start[1] == 0 && start[2] == 0 &&
		(bytes.Equal(start[4:7], []byte{version, 0, 0}) || bytes.Equal(start[5:8], []byte{0, 0, version}))
}

// invalid returns the error for a damaged part of a file.
func invalid(part string) error { return fmt.Errorf("%s: %w", part, format.ErrCorrupt) }

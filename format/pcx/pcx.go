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

// Changed: ported to Go from coders/pcx.c in ImageMagick 7.1.2-39.

// Package pcx reads and writes the files of the program PC Paintbrush. The format DCX is a list of PCX images.
package pcx

import (
	"bytes"
	"encoding/binary"
	"fmt"

	"github.com/avsuite-go/picturemagic/format"
)

// init registers the names.
func init() {
	format.Register(
		&format.Format{Name: "PCX", Description: "ZSoft IBM PC Paintbrush", Single: true, Detect: isPCX, Decode: decode, Encode: encode},
		&format.Format{Name: "DCX", Module: "PCX", Description: "ZSoft IBM PC multi-page Paintbrush", Detect: isDCX, Decode: decodeList,
			Encode: encodeList},
	)
}

// mark is the first byte of an image.
const mark = 0x0a

// listMark is the first number of a list of images.
const listMark = 987654321

// maxImages is the number of positions at the start of a list. The last position that has a meaning is 0.
const maxImages = 1024

// headerSize is the number of bytes before the pixels.
const headerSize = 128

// newest is the usual version of the format. Only the files with this version have a palette after the pixels.
const newest = 5

// oldPalette is the number of colors of the palette in the header.
const oldPalette = 16

// runMark has the two bits that tell that a byte is the length of a run.
const runMark = 0xc0

// maxRun is the largest length of a run.
const maxRun = 63

// header has the numbers at the start of an image.
type header struct {
	Mark, Version, Compressed, Bits uint8
	Left, Top, Right, Bottom        uint16
	ResolutionX, ResolutionY        uint16
	Palette                         [3 * oldPalette]byte
	_                               uint8
	Planes                          uint8
	Stride                          uint16 // The number of bytes of a row, for each plane.
	PaletteType                     uint16
	_                               [58]byte
}

// width returns the number of pixels of a row.
func (h *header) width() int { return int(h.Right) - int(h.Left) + 1 }

// height returns the number of rows.
func (h *header) height() int { return int(h.Bottom) - int(h.Top) + 1 }

// isPCX tells if a file has the format PCX with one of the two usual versions.
func isPCX(start []byte) bool {
	return bytes.HasPrefix(start, []byte{mark, 2}) || bytes.HasPrefix(start, []byte{mark, newest})
}

// isDCX tells if a file has the format DCX.
func isDCX(start []byte) bool {
	return len(start) >= 4 && binary.LittleEndian.Uint32(start) == listMark
}

// invalid returns the error for a damaged part of a file.
func invalid(part string) error { return fmt.Errorf("%s: %w", part, format.ErrCorrupt) }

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

// Changed: ported to Go from coders/ase.c in ImageMagick 7.1.2-39.

// Package ase reads and writes the sprites of the program Aseprite. The names are ASE and ASEPRITE.
//
// A sprite has frames, and each frame has chunks. The reader puts the pictures of all visible layers of a frame together. It uses the
// usual blend mode for all layers, and it ignores tiles.
package ase

import (
	"encoding/binary"
	"fmt"

	"github.com/avsuite-go/picturemagic/format"
)

// These are the marks and the sizes of the headers.
const (
	fileMark   = 0xa5e0
	wrongMark  = 0xe0a5 // ImageMagick reads and writes only this mark, with the bytes in the incorrect order.
	frameMark  = 0xf1fa
	headerSize = 128
	frameSize  = 16
	chunkSize  = 6
)

// These are the types of chunks that this package knows.
const (
	layerChunk   = 0x2004
	celChunk     = 0x2005
	paletteChunk = 0x2019
)

// These are the types of the pictures of a layer.
const (
	rawCel        = 0
	linkedCel     = 1
	compressedCel = 2
)

// These are the bits for a layer.
const (
	visibleLayer    = 1
	backgroundLayer = 8
)

// These are the numbers of bits of a pixel.
const (
	indexedDepth = 8
	grayDepth    = 16
	colorDepth   = 32
)

// milliseconds is the number of ticks in a second.
const milliseconds = 1000

// little is the order of the bytes in a file.
var little = binary.LittleEndian

// init registers the names.
func init() {
	for _, name := range []string{"ASE", "ASEPRITE"} {
		format.Register(&format.Format{Name: name, Module: "ASE", Description: "Aseprite Sprite Format", MIME: "image/x-aseprite", Detect: hasMarks,
			Decode: decode, Encode: encode})
	}
}

// hasMarks tells if the start of a file has the marks of the file and of the first frame.
func hasMarks(start []byte) bool {
	return len(start) >= headerSize+frameSize && hasMark(start) && little.Uint16(start[headerSize+4:]) == frameMark
}

// hasMark tells if the header of a file has the mark of a sprite, or the mark from ImageMagick.
func hasMark(header []byte) bool {
	mark := little.Uint16(header[4:])
	return mark == fileMark || mark == wrongMark
}

// invalid returns the error for a damaged part of a file.
func invalid(part string) error { return fmt.Errorf("%s: %w", part, format.ErrCorrupt) }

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

// Changed: ported to Go from coders/dds.c in ImageMagick 7.1.2-39.

// Package dds reads and writes the files of DirectDraw Surface, which have textures for games.
//
// A file can have smaller copies of an image, the six sides of a cube, or the layers of a volume. The reader gives each of them as an image.
// These settings change the operation:
//
//	dds:skip-mipmaps     "false" lets the reader also give the smaller copies
//	dds:compression      "dxt1", "dxt5" or "none"
//	dds:mipmaps          the number of smaller copies in the new file, or "fromlist" to use the subsequent images
//	dds:fast-mipmaps     "true" makes each copy from the previous one, and not from the image
//	dds:cluster-fit      "true" selects a slow method with better colors
//	dds:weight-by-alpha  "true" lets this method prefer the opaque pixels
//	dds:raw              "true" writes no header
package dds

import (
	"bytes"
	"encoding/binary"

	"github.com/avsuite-go/picturemagic/format"
)

// init registers the names. All names have the same reader and writer, but DXT1 selects a method for the writer.
func init() {
	for _, name := range []string{"DDS", "DXT1", "DXT5"} {
		format.Register(&format.Format{
			Name: name, Description: "Microsoft DirectDraw Surface", MIME: "image/vnd-ms.dds", Module: "DDS", Decode: decode, Encode: encode,
			Detect: func(start []byte) bool {
				return name == "DDS" && len(start) >= 4 && bytes.EqualFold(start[:4], []byte("DDS "))
			},
		})
	}
}

// These are the values of header.Flags. They tell which numbers are correct.
const (
	hasCaps        = 0x1
	hasHeight      = 0x2
	hasWidth       = 0x4
	hasPitch       = 0x8
	hasPixelFormat = 0x1000
	hasMipmaps     = 0x20000
	hasLinearSize  = 0x80000

	necessary = hasCaps | hasHeight | hasWidth | hasPixelFormat
)

// These are the values of header.PixelFlags.
const (
	pixelHasAlpha  = 0x1 // The pixels also have alpha.
	pixelAlpha     = 0x2 // The pixels have only alpha.
	pixelCode      = 0x4 // The value FourCC selects the method.
	pixelRGB       = 0x40
	pixelLuminance = 0x20000
)

// These are the values of header.Caps and header.Caps2.
const (
	capsComplex = 0x8
	capsTexture = 0x1000
	capsMipmap  = 0x400000

	capsCube   = 0x200
	capsSides  = 0xfc00 // One bit for each side of the cube.
	capsVolume = 0x200000
)

// These are the values of header.FourCC. Each has four letters.
const (
	codeATI2 = 'A' | 'T'<<8 | 'I'<<16 | '2'<<24
	codeBC5U = 'B' | 'C'<<8 | '5'<<16 | 'U'<<24
	codeDXT1 = 'D' | 'X'<<8 | 'T'<<16 | '1'<<24
	codeDXT3 = 'D' | 'X'<<8 | 'T'<<16 | '3'<<24
	codeDXT5 = 'D' | 'X'<<8 | 'T'<<16 | '5'<<24
	codeDX10 = 'D' | 'X'<<8 | '1'<<16 | '0'<<24 // The extension follows the header.
)

// These numbers have fixed values.
const (
	headerSize      = 124
	pixelFormatSize = 32
	flatTexture     = 3 // The value of extension.Dimension for an image with two dimensions.
	extensionCube   = 4 // The value of extension.Flags for a cube.
)

// masks tells which bits of a pixel are for each component.
type masks struct{ Red, Green, Blue, Alpha uint32 }

// header is the start of a file after its first four bytes.
type header struct {
	Size, Flags, Height, Width, Pitch, Depth, Mipmaps uint32
	Software                                          [44]byte
	PixelSize, PixelFlags, FourCC, Bits               uint32
	Masks                                             masks
	Caps, Caps2                                       uint32
	_                                                 [3]uint32
}

// extension is the header for the newer methods.
type extension struct{ Method, Dimension, Flags, Count, Flags2 uint32 }

// order is the order of the bytes in a number.
var order = binary.LittleEndian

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

// Changed: ported to Go from coders/png.c in ImageMagick 7.1.2-39.

// Package png reads and writes the format PNG, its variants, and the animations of
// APNG and MNG, and the format JNG.
//
// A file has a signature and then chunks. Each chunk has a size, a name with four letters, the data and a checksum. The chunk IHDR
// is first, the chunks IDAT have the compressed pixels, and the chunk IEND is last. The names of the variants select what the
// writer makes:
//
//	PNG            the smallest type that has all colors of the image
//	PNG00          the type and the depth of the file that the program read
//	PNG8           a palette
//	PNG24, PNG48   red, green and blue with 8 or 16 bits
//	PNG32, PNG64   red, green, blue and alpha with 8 or 16 bits
//	APNG           an animation in a PNG file. Other programs show its first image.
//	MNG            an animation of PNG images or JNG images
//	JNG            a JPEG image, possibly with an alpha channel, in chunks
package png

import (
	"bytes"

	"github.com/avsuite-go/picturemagic/format"
)

// signature is at the start of each file.
const signature = "\x89PNG\r\n\x1a\n"

// animationSignature is at the start of each MNG file.
const animationSignature = "\x8aMNG\r\n\x1a\n"

// jngSignature is at the start of each JNG file.
const jngSignature = "\x8bJNG\r\n\x1a\n"

// smallest is the size of the smallest file that ImageMagick accepts.
const smallest = 61

// These are the values for the type of the colors in the chunk IHDR. The type is a sum of the three bits.
const (
	bitPalette = 1
	bitColor   = 2
	bitAlpha   = 4

	typeGray       = 0
	typeRGB        = bitColor
	typePalette    = bitColor | bitPalette
	typeGrayAlpha  = bitAlpha
	typeRGBA       = bitColor | bitAlpha
	typeNotDefined = 7
)

// The prefixes and names of the properties that the reader makes. The writer uses some of them, and does not write them as text.
const (
	propertyPrefix    = "png:"
	propertyOldType   = "png:IHDR.color-type-orig"
	propertyOldDepth  = "png:IHDR.bit-depth-orig"
	propertyTime      = "png:tIME"
	rawProfilePrefix  = "Raw profile type "
	keywordXMP        = "XML:com.adobe.xmp"
	largestText       = 8000000   // The highest number of bytes in one text, from libpng.
	largestTextsTotal = 256 << 20 // The highest number of bytes in all texts of a file.
)

// profileKey identifies a color profile.
type profileKey struct {
	size     int
	checksum uint32
}

// knownProfiles has the size and the CRC-32 checksum of usual profiles for the color space SRGB. A file with one of them does not
// need the profile. The chunk sRGB with the intent has the same information.
var knownProfiles = map[profileKey]uint8{
	{3048, 0x3b8772b9}:  0, // sRGB_IEC61966-2-1_black_scaled.icc
	{3052, 0x427ebb21}:  1, // sRGB_IEC61966-2-1_no_black_scaling.icc
	{60988, 0x306fd8ae}: 0, // sRGB_v4_ICC_preference_displayclass.icc
	{60960, 0xbbef7812}: 0, // sRGB_v4_ICC_preference.icc
	{3024, 0x5d5129ce}:  1, // sRGB_IEC61966-2-1_noBPC.icc
	{3144, 0x182ea552}:  0, // HP and Microsoft, perceptual.
	{3144, 0xf29e526d}:  1, // HP and Microsoft, relative.
	{524, 0xd4938c39}:   0, // TINYsRGB.icc
	{3212, 0x034af5a1}:  0, // Argyll_sRGB.icm
}

// init registers the names. All names have the same reader and writer.
func init() {
	for _, f := range []format.Format{
		{Name: "PNG", Description: "Portable Network Graphics", Detect: detect},
		{Name: "PNG00", Description: "PNG inheriting bit-depth, color-type from original, if possible"},
		{Name: "PNG24", Description: "opaque or binary transparent 24-bit RGB"},
		{Name: "PNG32", Description: "opaque or transparent 32-bit RGBA"},
		{Name: "PNG48", Description: "opaque or binary transparent 48-bit RGB"},
		{Name: "PNG64", Description: "opaque or transparent 64-bit RGBA"},
		{Name: "PNG8", Description: "8-bit indexed with optional binary transparency"},
	} {
		f.Module, f.MIME, f.Single, f.Decode, f.Encode = "PNG", "image/png", true, decode, encode
		format.Register(&f)
	}
	format.Register(&format.Format{
		Name: "APNG", Module: "VIDEO", Description: "Animated Portable Network Graphics", MIME: "image/apng", Decode: decodeFrames, Encode: encodeFrames,
	})
	format.Register(&format.Format{
		Name: "JNG", Module: "PNG", Description: "JPEG Network Graphics", MIME: "image/x-jng", Single: true,
		Decode: decodeJNG, Encode: encodeJNG,
		Detect: func(start []byte) bool { return bytes.HasPrefix(start, []byte(jngSignature)) },
	})
	format.Register(&format.Format{
		Name: "MNG", Module: "PNG", Description: "Multiple-image Network Graphics", MIME: "video/x-mng",
		Decode: decodeAnimation, Encode: encodeAnimation,
		Detect: func(start []byte) bool { return bytes.HasPrefix(start, []byte(animationSignature)) },
	})
}

// detect tells if a file starts with the signature.
func detect(start []byte) bool { return bytes.HasPrefix(start, []byte(signature)) }

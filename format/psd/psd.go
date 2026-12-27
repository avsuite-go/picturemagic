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

// Changed: ported to Go from coders/psd.c in ImageMagick 7.1.2-39.

// Package psd reads and writes the files of Photoshop: PSD, and PSB for large pictures.
//
// The first image of a file is the full picture. The other images are its layers, from the bottom to the top. A TIFF file can have
// the same layers in a tag. [ReadLayers] and [WriteLayers] are for this tag.
package psd

import (
	"fmt"
	"slices"
	"strings"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/raster"
)

const (
	signature    = "8BPS" // The start of a file.
	blockMark    = "8BIM" // The start of a block in a file.
	maxChannels  = 56     // The highest number of channels in a file.
	maxSmallSide = 30000  // The highest width and height in a PSD file.
	maxLargeSide = 300000 // The highest width and height in a PSB file.
)

// These are the names of the settings.
const (
	additionalInfo = "psd:additional-info" // This is also the name of a profile.
	layerOpacity   = "psd:layer.opacity"
)

// init registers the formats.
func init() {
	detect := func(start []byte) bool {
		return len(start) >= len(signature) && string(start[:len(signature)]) == signature
	}
	format.Register(
		&format.Format{Name: "PSB", Description: "Adobe Large Document Format", Module: "PSD", Detect: detect, ByName: true,
			Decode: decode, Encode: encode},
		&format.Format{Name: "PSD", Description: "Adobe Photoshop bitmap", Detect: detect, Decode: decode, Encode: encode},
	)
}

// corrupt returns an error for a damaged file.
//
// Parameters:
//   - problem: the part of the file that has the problem.
func corrupt(problem string) error { return fmt.Errorf("%s: %w", problem, format.ErrCorrupt) }

// mode tells which components the colors have. The numbers are the same as in the file.
type mode uint16

// These are the values of [mode].
const (
	modeBitmap       mode = 0
	modeGray         mode = 1
	modeIndexed      mode = 2
	modeRGB          mode = 3
	modeCMYK         mode = 4
	modeMultichannel mode = 7
	modeDuotone      mode = 8 // The file has gray samples. Only Photoshop can use the information about the inks.
	modeLab          mode = 9
)

// document has the properties that are the same for all images of a file.
type document struct {
	mode   mode
	depth  int // The number of bits of a sample in the file: 1, 8, 16 or 32.
	colors int // The smallest permitted number of channels, thus the number of color components.
}

// The compressions of a channel.
const (
	compressNone = iota
	compressRLE
	compressZip
	compressZipDelta // Zip with the differences between adjacent samples.
)

// compressions has the names of ImageMagick for the compressions of a channel.
var compressions = [...]raster.Compression{
	compressNone: raster.CompressionNone, compressRLE: raster.CompressionRLE,
	compressZip: raster.CompressionZip, compressZipDelta: raster.CompressionZip,
}

// blendModes has the keys for the methods that put a layer on the layers below it.
var blendModes = []struct{ key, compose string }{
	{"norm", "Over"}, {"mul ", "Multiply"}, {"diss", "Dissolve"}, {"diff", "Difference"}, {"dark", "Darken"}, {"lite", "Lighten"},
	{"hue ", "Hue"}, {"sat ", "Saturate"}, {"colr", "Colorize"}, {"lum ", "Luminize"}, {"scrn", "Screen"}, {"over", "Overlay"},
	{"hLit", "HardLight"}, {"sLit", "SoftLight"}, {"smud", "Exclusion"}, {"div ", "ColorDodge"}, {"idiv", "ColorBurn"},
	{"lbrn", "LinearBurn"}, {"lddg", "LinearDodge"}, {"lLit", "LinearLight"}, {"vLit", "VividLight"}, {"pLit", "PinLight"},
	{"hMix", "HardMix"},
}

// methodOf returns the name of the compose method for a key. ImageMagick uses the usual method for all other keys.
func methodOf(key string) string {
	for _, m := range blendModes {
		if strings.EqualFold(m.key, key) {
			return m.compose
		}
	}
	return blendModes[0].compose
}

// keyOf returns the key for the name of a compose method. A method without a key gets the key of the usual method.
func keyOf(compose string) string {
	i := slices.IndexFunc(blendModes, func(m struct{ key, compose string }) bool { return m.compose == compose })
	return blendModes[max(i, 0)].key
}

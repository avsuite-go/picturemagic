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

package png

import (
	"slices"
	"strconv"
	"strings"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/raster"
)

// variants has the type and the depth that each name of the format selects.
var variants = map[string]struct {
	colorType uint8
	depth     int
}{
	"png24": {typeRGB, 8}, "png32": {typeRGBA, 8}, "png48": {typeRGB, 16}, "png64": {typeRGBA, 16},
	"png8": {typePalette, 8},
}

// chunkNames has the names that the user can exclude, in small letters. The name "date" is for texts with the date, and "text" for
// texts without compression.
var chunkNames = []string{"bkgd", "canv", "chrm", "date", "exif", "gama", "iccp", "offs", "phys", "srgb", "text", "time", "trns", "zccp", "ztxt"}

// settings has the wishes of the user for a file.
type settings struct {
	colorType  uint8 // The type, or typeNotDefined.
	depth      int   // The number of bits of a sample, or 0.
	variant    bool  // The name of the format selects the type and the depth.
	indexed    bool  // Decrease the number of colors, if it is too large for a palette.
	interlaced bool

	level  int // The effort of the compression from 0 to 9, or huffmanOnly.
	filter filterMode

	excluded        map[string]bool // The names from chunkNames that the file must not have.
	uncompressed    bool            // Write short and long texts without compression.
	compressed      bool            // Compress also short texts.
	preserveProfile bool            // Keep a color profile for SRGB.
}

// huffmanOnly is the compression level of the package flate for data without repetitions.
const huffmanOnly = -2

// filterMode tells how the writer selects the filters of the rows.
type filterMode uint8

const (
	filterUsual  filterMode = iota // The best filter for each row, but no filter for a palette and for samples with less than 8 bits.
	filterAlways                   // The best filter for each row.
	filterNever                    // No filter.
)

// parseSettings returns the settings for an image.
//
// Parameters:
//   - m: the image. For PNG00 it has the type and the depth of the initial file.
//   - o: the options.
func parseSettings(m *raster.Image, o *format.EncodeOptions) settings {
	s := settings{colorType: typeNotDefined, excluded: map[string]bool{}}
	s.interlaced = o.Interlace != raster.InterlaceUnknown && o.Interlace != raster.InterlaceNone
	s.uncompressed = o.Compression == raster.CompressionNone
	s.compressed = !s.uncompressed && o.Compression != raster.CompressionUnknown
	_, s.preserveProfile = o.Defines.Get("png:preserve-iCCP")
	name := strings.ToLower(o.Name)
	if value, found := o.Defines.Get("png:format"); found && name != "png00" {
		name = strings.ToLower(value)
	}
	if v, found := variants[name]; found {
		s.colorType, s.depth, s.variant = v.colorType, v.depth, true
		s.indexed = v.colorType == typePalette
	} else if name == "png00" {
		s.setDepth(m.Properties.Get(propertyOldDepth))
		s.setType(m.Properties.Get(propertyOldType))
	}
	s.setDepth(o.Defines.Get("png:bit-depth"))
	s.setType(o.Defines.Get("png:color-type"))
	s.setCompression(o)
	for _, define := range []string{"exclude-chunks", "exclude-chunk", "include-chunks", "include-chunk"} {
		value, _ := o.Defines.Get(propertyPrefix + define)
		exclude := strings.HasPrefix(define, "exclude")
		for _, name := range chunkNames {
			if format.IsMember("all", value) {
				s.excluded[name] = exclude
			}
			if format.IsMember("none", value) {
				s.excluded[name] = !exclude
			}
			if format.IsMember(name, value) {
				s.excluded[name] = exclude
			}
		}
	}
	return s
}

// setDepth sets the depth from the text of an option. The function ignores a depth that is not possible.
func (s *settings) setDepth(value string, _ bool) {
	if slices.Contains([]string{"1", "2", "4", "8", "16"}, value) {
		s.depth, _ = strconv.Atoi(value)
	}
}

// setType sets the type from the text of an option. The function ignores a type that is not possible.
func (s *settings) setType(value string, _ bool) {
	if slices.Contains([]string{"0", "2", "3", "4", "6"}, value) {
		s.colorType = value[0] - '0'
	}
}

// effort returns the level of the package flate for a level of zlib. With the next higher level, the files have nearly the same size.
func effort(level int) int {
	if level > 0 && level < 9 {
		return level + 1
	}
	return level
}

// setCompression sets the compression level and the filter. The quality of ImageMagick has both of them: the first digit is the
// level, and the second digit selects the filter. The defines have priority.
//
// ImageMagick and libpng do not agree about the numbers for one filter, and thus the values from 1 to 4 have no filter.
func (s *settings) setCompression(o *format.EncodeOptions) {
	quality := o.Quality
	if quality == 0 {
		quality = 75
	}
	digit := func(name string, limit int) (int, bool) {
		value, _ := o.Defines.Get(propertyPrefix + name)
		v, err := strconv.Atoi(value)
		return v, err == nil && v >= 0 && v <= limit
	}
	level, levelSet := digit("compression-level", 9)
	strategy, _ := digit("compression-strategy", 4)
	switch {
	case strategy == 2 || quality < 10 && strategy == 0:
		s.level = huffmanOnly
	case levelSet:
		s.level = effort(level)
	case quality < 10:
		s.level = 6 // The level is not important, because the strategy is for noise.
	default:
		s.level = effort(min(quality/10, 9))
	}
	filter, found := digit("compression-filter", 5)
	if !found {
		filter = quality % 10
	}
	switch filter {
	case 1, 2, 3, 4:
		s.filter = filterNever
	case 6, 9:
		s.filter = filterAlways
	}
}

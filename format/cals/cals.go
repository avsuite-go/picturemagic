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

// Changed: ported to Go from coders/cals.c in ImageMagick 7.1.2-39.

// Package cals reads and writes raster files of the type 1 of the standard CALS, which is for technical drawings.
//
// A file has a header with 16 texts, and then black and white pixels with the compression CCITT Group 4.
package cals

import (
	"fmt"
	"io"
	"math"
	"strings"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/tiff" // GROUP4.
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/raster"
)

// init registers the formats.
func init() {
	for _, name := range []string{"CAL", "CALS"} {
		format.Register(&format.Format{
			Name: name, Module: "CALS", Description: "Continuous Acquisition and Life-cycle Support Type 1", Single: true,
			Detect: detect, Decode: decode, Encode: encode,
		})
	}
}

const (
	recordSize   = 128 // The number of bytes of a text in the header.
	records      = 16  // The number of texts.
	usualDensity = 200
	longestSide  = 999999 // The largest width and height that the header can have.
)

// angles has the directions of the pixels and of the rows for each orientation, in degrees. The first value is for images whose
// orientation is not known.
var angles = [...][2]uint64{
	raster.OrientationUnknown: {0, 270}, raster.TopLeft: {0, 270}, raster.TopRight: {180, 90}, raster.BottomRight: {180, 270},
	raster.BottomLeft: {0, 90}, raster.LeftTop: {270, 90}, raster.RightTop: {270, 270}, raster.RightBottom: {90, 90}, raster.LeftBottom: {90, 270},
}

// corrupt returns the error for a file with incorrect data.
func corrupt(text string) error { return fmt.Errorf("%s: %w", text, format.ErrCorrupt) }

// cutPrefix removes the start of a text. The function ignores the case of the letters. The second result tells if the text has this start.
func cutPrefix(text, prefix string) (string, bool) {
	if len(text) < len(prefix) || !strings.EqualFold(text[:len(prefix)], prefix) {
		return "", false
	}
	return text[len(prefix):], true
}

// detect tells if a file has this format. It is the function [format.Format.Detect].
func detect(start []byte) bool {
	if len(start) < recordSize {
		return false
	}
	for _, prefix := range []string{"version: MIL-STD-1840", "srcdocid:", "rorient:"} {
		if _, found := cutPrefix(string(start[:recordSize]), prefix); found {
			return true
		}
	}
	return false
}

// scan reads numbers with commas between them, and returns how many there are.
//
// Parameters:
//   - text: the text.
//   - values: receive the numbers. The other values do not change.
func scan(text string, values ...*uint64) int {
	for i, value := range values {
		if i > 0 {
			var found bool
			if text, found = strings.CutPrefix(text, ","); !found {
				return i
			}
		}
		text = strings.TrimLeft(text, " \t\n\v\f\r")
		n := 0
		for n < len(text) && text[n] >= '0' && text[n] <= '9' {
			n++
		}
		if n == 0 {
			return i
		}
		*value = 0
		for _, c := range text[:n] {
			*value = min(*value*10+uint64(c-'0'), math.MaxInt32) // No image can have a larger size.
		}
		text = text[n:]
	}
	return len(values)
}

// orientation returns the orientation for the direction of the pixels and of the rows.
//
// Parameters:
//   - path, direction: the angles in degrees.
func orientation(path, direction uint64) raster.Orientation {
	choose := func(first bool, yes, no raster.Orientation) raster.Orientation {
		if first {
			return yes
		}
		return no
	}
	// Old programs wrote the directions 0 and 180 for images whose first pixels are a column.
	switch path {
	case 0:
		return choose(direction == 90, raster.BottomLeft, raster.TopLeft)
	case 90:
		return choose(direction == 90 || direction == 180, raster.RightBottom, raster.LeftBottom)
	case 180:
		return choose(direction == 90, raster.TopRight, raster.BottomRight)
	case 270:
		return choose(direction == 90 || direction == 0, raster.LeftTop, raster.RightTop)
	}
	return raster.TopLeft
}

// decode reads the image. It is the function [format.Format.Decode].
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	var width, height, density, path, direction uint64
	kind, turn := uint64(1), raster.TopLeft
	for range records {
		record := s.Next(recordSize)
		if record == nil {
			return nil, corrupt("the header")
		}
		text := string(record)
		if rest, found := cutPrefix(text, "rdensty:"); found {
			scan(rest, &density)
		} else if rest, found := cutPrefix(text, "rpelcnt:"); found {
			scan(rest, &width, &height)
		} else if rest, found := cutPrefix(text, "rorient:"); found {
			if scan(rest, &path, &direction) == 2 {
				turn = orientation(path, direction)
			}
		} else if rest, found := cutPrefix(text, "rtype:"); found {
			scan(rest, &kind)
		}
	}
	if width == 0 || height == 0 || kind != 1 || density == 0 {
		return nil, corrupt("the header")
	}
	options := *o
	options.Defines = o.Defines.Clone()
	options.Defines.Set("size", fmt.Sprintf("%dx%d", width, height))
	images, err := format.Find("GROUP4").Decode(s, &options)
	if err != nil {
		return nil, err
	}
	images[0].Resolution = raster.Resolution{X: float64(density), Y: float64(density), Unit: raster.PixelsPerInch}
	images[0].Orientation = turn
	return images[:1], nil
}

// densityOf returns the number of pixels in an inch for the header.
//
// Parameters:
//   - m: the image.
//   - o: the options. The setting "density" has priority.
func densityOf(m *raster.Image, o *format.EncodeOptions) int {
	density := 0.0
	if text, found := o.Defines.Get("density"); found {
		if v, flags := geometry.Parse(text); flags.Has(geometry.HasWidth) {
			density = v.Rho
		}
	} else if m.Resolution.Unit == raster.PixelsPerInch {
		density = m.Resolution.X
	} else if m.Resolution.Unit == raster.PixelsPerCentimeter {
		density = 2.54 * m.Resolution.X
	}
	if density >= 0.5 && density < 9999.5 {
		return int(math.Floor(density + 0.5))
	}
	return usualDensity
}

// encode writes one image. It is the function [format.Format.Encode].
func encode(w io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
	m := images[0]
	if m.Width() > longestSide || m.Height() > longestSide {
		return fmt.Errorf("the size of the image: %w", format.ErrLimit)
	}
	var header strings.Builder
	angle := angles[m.Orientation]
	for _, text := range [records]string{
		"srcdocid: NONE", "dstdocid: NONE", "txtfilid: NONE", "figid: NONE", "srcgph: NONE", "doccls: NONE", "rtype: 1",
		fmt.Sprintf("rorient: %03d,%03d", angle[0], angle[1]), fmt.Sprintf("rpelcnt: %06d,%06d", m.Width(), m.Height()),
		fmt.Sprintf("rdensty: %04d", densityOf(m, o)), "notes: NONE",
	} {
		fmt.Fprintf(&header, "%-*s", recordSize, text)
	}
	if _, err := io.WriteString(w, header.String()); err != nil {
		return err
	}
	return format.Find("GROUP4").Encode(w, images, o)
}

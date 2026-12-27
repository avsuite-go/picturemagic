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

// Changed: ported to Go from coders/fl32.c in ImageMagick 7.1.2-39.

// Package fl32 reads and writes the files of FilmLight. They have the size of the image, and then floating-point samples with 32 bits.
package fl32

import (
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"strings"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/rows"
	"github.com/avsuite-go/picturemagic/internal/samples"
	"github.com/avsuite-go/picturemagic/raster"
)

// init registers the name.
func init() {
	format.Register(&format.Format{Name: "FL32", Description: "FilmLight", Single: true, Detect: isFL32, Decode: decode, Encode: encode})
}

// mark is the start of a file.
const mark = "FL32"

const (
	headerSize = 16
	// maxChannels is more than the number of channels that ImageMagick accepts.
	maxChannels = 64
)

// orders has the components of a pixel for each number of channels.
var orders = [...][]samples.Component{
	1: {samples.Gray},
	2: {samples.Gray, samples.Alpha},
	3: {samples.Red, samples.Green, samples.Blue},
	4: {samples.Red, samples.Green, samples.Blue, samples.Alpha},
}

// isFL32 tells if a file has this format.
func isFL32(start []byte) bool {
	return len(start) >= len(mark) && strings.EqualFold(string(start[:len(mark)]), mark)
}

// invalid returns the error for a damaged part of a file.
func invalid(part string) error { return fmt.Errorf("%s: %w", part, format.ErrCorrupt) }

// encoding returns the encoding of the samples.
//
// Parameters:
//   - defines: the settings of the user.
func encoding(defines *raster.Properties) samples.Encoding {
	e := samples.NewEncoding(defines, 32, true)
	e.Depth, e.Float, e.LittleEndian = 32, true, true
	return e
}

// decode reads the image. It is the function [format.Format.Decode].
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	header := s.Next(headerSize)
	if header == nil || string(header[:len(mark)]) != mark {
		return nil, invalid("header")
	}
	height, width := int64(binary.LittleEndian.Uint32(header[4:])), int64(binary.LittleEndian.Uint32(header[8:]))
	channels := int64(binary.LittleEndian.Uint32(header[12:]))
	switch {
	case height == 0 || width == 0 || channels == 0 || channels >= maxChannels:
		return nil, invalid("size")
	case height > int64(s.Left())/(4*channels)/width:
		return nil, invalid("samples")
	case channels >= int64(len(orders)):
		return nil, fmt.Errorf("%d channels: %w", channels, format.ErrUnsupported)
	}
	space, kind := raster.SRGB, raster.TrueColor
	if channels < 3 {
		space, kind = raster.GRAY, raster.Grayscale
	}
	var more []raster.Channel
	if channels%2 == 0 {
		more = []raster.Channel{raster.Alpha}
	}
	m, err := o.NewImage(int(width), int(height), space, more...)
	if err != nil {
		return nil, err
	}
	primaries := raster.SRGBPrimaries
	m.Type, m.Depth, m.LittleEndian = kind, 32, true
	m.Intent, m.Chromaticities = raster.Perceptual, &primaries // ImageMagick keeps these values also for gray images.
	e := encoding(&o.Defines)
	e.ReadRows(m, s.Next(int(4*channels*width*height)), orders[channels]...)
	return []*raster.Image{m}, nil
}

// encode writes the first image. It is the function [format.Format.Encode].
func encode(w io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
	m, err := rows.Color(images[0])
	if err != nil {
		return err
	}
	if m.Width() > math.MaxUint32 || m.Height() > math.MaxUint32 {
		return format.ErrLimit
	}
	channels := len(m.Space.Channels())
	if m.Has(raster.Alpha) {
		channels++
	}
	header := []byte(mark)
	for _, v := range []int{m.Height(), m.Width(), channels} {
		header = binary.LittleEndian.AppendUint32(header, uint32(v))
	}
	if _, err := w.Write(header); err != nil {
		return err
	}
	e := encoding(&o.Defines)
	_, err = w.Write(e.WriteRows(m, orders[channels]...))
	return err
}

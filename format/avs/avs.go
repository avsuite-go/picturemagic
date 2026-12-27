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

// Changed: ported to Go from coders/avs.c and coders/aai.c in ImageMagick 7.1.2-39.

// Package avs reads and writes the two formats that have only the size of an image and its bytes.
//
//	AVS  the format of the program AVS X, with the bytes alpha, red, green and blue
//	AAI  the format of the media players of Dune, with the bytes blue, green, red and alpha
//
// A file can have several images, one after the other.
package avs

import (
	"encoding/binary"
	"fmt"
	"io"
	"math"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/rows"
	"github.com/avsuite-go/picturemagic/raster"
)

// coder has the differences between the two formats.
type coder struct {
	numbers binary.ByteOrder // The order of the bytes in the width and the height.
	pixels  rows.Order
	// lowAlpha tells that the largest alpha value in a file is 254. The reader ignores the alpha values of such a file, as in
	// ImageMagick.
	lowAlpha bool
}

// init registers the names.
func init() {
	avs := coder{numbers: binary.BigEndian, pixels: rows.ARGB}
	aai := coder{numbers: binary.LittleEndian, pixels: rows.BGRA, lowAlpha: true}
	format.Register(
		&format.Format{Name: "AVS", Description: "AVS X image", Decode: avs.decode, Encode: avs.encode},
		&format.Format{Name: "AAI", Description: "AAI Dune image", Decode: aai.decode, Encode: aai.encode},
	)
}

const (
	headerSize = 8
	pixelSize  = 4
)

// invalid returns the error for a damaged part of a file.
func invalid(part string) error { return fmt.Errorf("%s: %w", part, format.ErrCorrupt) }

// decode reads all images. It is the function [format.Format.Decode].
func (c coder) decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	var images []*raster.Image
	for {
		// After the last image, there can be other bytes. An empty size is also the end.
		header := s.Next(headerSize)
		if header == nil {
			break
		}
		width, height := int64(c.numbers.Uint32(header)), int64(c.numbers.Uint32(header[4:]))
		if width == 0 || height == 0 {
			break
		}
		if height > int64(s.Left())/pixelSize/width {
			return nil, invalid("size")
		}
		m, err := c.image(s, o, int(width), int(height))
		if err != nil {
			return nil, err
		}
		images = append(images, m)
	}
	if len(images) == 0 {
		return nil, invalid("header")
	}
	return images, nil
}

// image reads the pixels of one image. The file must have sufficient bytes.
//
// Parameters:
//   - s: the file, at the first pixel.
//   - o: the options.
//   - width, height: the size of the image.
func (c coder) image(s *format.Source, o *format.DecodeOptions, width, height int) (*raster.Image, error) {
	data := s.Next(pixelSize * width * height)
	more := []raster.Channel{raster.Alpha}
	if c.lowAlpha {
		more = nil
	}
	m, err := o.NewImage(width, height, raster.SRGB, more...)
	if err != nil {
		return nil, err
	}
	m.Depth = 8
	stride := pixelSize * width
	for y := range height {
		c.pixels.Read(m, y, data[y*stride:])
	}
	return m, nil
}

// encode writes all images to one file. It is the function [format.Format.Encode].
func (c coder) encode(w io.Writer, images []*raster.Image, _ *format.EncodeOptions) error {
	for _, m := range images {
		if m.Width() > math.MaxUint32 || m.Height() > math.MaxUint32 {
			return format.ErrLimit
		}
		m, err := rows.Color(m)
		if err != nil {
			return err
		}
		header := make([]byte, headerSize)
		c.numbers.PutUint32(header, uint32(m.Width()))
		c.numbers.PutUint32(header[4:], uint32(m.Height()))
		if _, err := w.Write(header); err != nil {
			return err
		}
		row := make([]byte, pixelSize*m.Width())
		for y := range m.Height() {
			c.pixels.Write(row, m, y)
			if c.lowAlpha {
				for i := pixelSize - 1; i < len(row); i += pixelSize {
					row[i] = min(row[i], 254)
				}
			}
			if _, err := w.Write(row); err != nil {
				return err
			}
		}
	}
	return nil
}

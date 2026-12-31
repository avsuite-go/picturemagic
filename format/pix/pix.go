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

// Changed: ported to Go from coders/pix.c in ImageMagick 7.1.2-39.

// Package pix reads the images of the 3D programs of Alias and Wavefront. Each color has a number that tells how many adjacent pixels
// have it. A file can have several images.
package pix

import (
	"fmt"
	"math"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/indexed"
	"github.com/avsuite-go/picturemagic/format/internal/rows"
	"github.com/avsuite-go/picturemagic/raster"
)

// init registers the name.
func init() {
	format.Register(&format.Format{Name: "PIX", Description: "Alias/Wavefront RLE image format", Decode: decode})
}

// These are the numbers of bytes of a pixel, for an image with gray values and for an image with colors.
const (
	grayPixel  = 1
	colorPixel = 3
)

// invalid returns the error for a damaged part of a file.
func invalid(part string) error { return fmt.Errorf("%s: %w", part, format.ErrCorrupt) }

// header has the size of an image.
type header struct{ width, height, pixel int }

// readHeader reads a header. The second result is false if the bytes are not a header.
func readHeader(s *format.Source) (header, bool) {
	h := header{width: int(s.Big16()), height: int(s.Big16())}
	s.Next(4) // The position of the image.
	bits := int(s.Big16())
	h.pixel = bits / 8
	return h, !s.Short() && h.width > 0 && h.height > 0 && (bits == 8*grayPixel || bits == 8*colorPixel)
}

// decode reads all images. It is the function [format.Format.Decode].
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	h, found := readHeader(s)
	if !found {
		return nil, invalid("header")
	}
	var images []*raster.Image
	for ; found; h, found = readHeader(s) { // After the last image, there can be other bytes.
		m, err := h.decode(s, o)
		if err != nil {
			return nil, err
		}
		images = append(images, m)
	}
	return images, nil
}

// decode reads the pixels of one image.
//
// Parameters:
//   - s: the file, at the first pixel.
//   - o: the options.
func (h header) decode(s *format.Source, o *format.DecodeOptions) (*raster.Image, error) {
	if h.width*h.height/math.MaxUint8 > s.Size() {
		return nil, invalid("size")
	}
	data := make([]byte, 0, h.width*h.height*h.pixel)
	for len(data) < cap(data) {
		count, _ := s.Byte()
		pixel := s.Next(h.pixel)
		if count == 0 || pixel == nil {
			return nil, invalid("pixels")
		}
		for range min(int(count), (cap(data)-len(data))/h.pixel) {
			data = append(data, pixel...)
		}
	}
	stride := h.width * h.pixel
	if h.pixel == colorPixel {
		m, err := o.NewImage(h.width, h.height, raster.SRGB)
		if err != nil {
			return nil, err
		}
		for y := range h.height {
			rows.BGR.Read(m, y, data[y*stride:])
		}
		return m, nil
	}
	m, painter, err := indexed.NewImage(o, h.width, h.height, indexed.Ramp(1<<8))
	if err != nil {
		return nil, err
	}
	for y := range h.height {
		indexed.Paint(painter, m.Row(y), data[y*stride:][:stride])
	}
	return m, nil
}

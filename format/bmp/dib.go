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

// Changed: ported to Go from coders/dib.c in ImageMagick 7.1.2-39.

package bmp

import (
	"encoding/binary"
	"fmt"
	"math"
	"math/bits"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/dib"
	"github.com/avsuite-go/picturemagic/format/internal/indexed"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/raster"
)

// decodeDIB reads a DIB file. It is the function [format.Format.Decode].
func decodeDIB(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	return readDIB(s, o, false)
}

// decodeIconDIB reads a DIB file with a transparency mask. It is the function [format.Format.Decode].
func decodeIconDIB(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	return readDIB(s, o, true)
}

// readDIB reads a DIB file.
//
// Parameters:
//   - s: the file.
//   - o: the options. The setting "size" can make the image smaller.
//   - mask: tells that a transparency mask comes after the pixels.
func readDIB(s *format.Source, o *format.DecodeOptions, mask bool) ([]*raster.Image, error) {
	h := header{size: s.Little32()}
	if h.size != version3Size {
		return nil, invalid("size of the header")
	}
	h.read(s)
	masks := [3]uint32{0x7c00, 0x3e0, 0x1f}
	if h.compression == methodBitfields && (h.bits == 16 || h.bits == 32) {
		if r, g, b := s.Little32(), s.Little32(), s.Little32(); r != 0 && g != 0 && b != 0 {
			masks = [3]uint32{r, g, b}
		}
	}
	if s.Short() {
		return nil, invalid("header")
	}
	if err := h.checkDIB(s.Size()); err != nil {
		return nil, err
	}
	width, height := h.width, h.rows()
	if text, found := o.Defines.Get("size"); found {
		var size geometry.Rect
		geometry.Absolute(text, &size)
		if size.Width > 0 {
			width = min(width, size.Width)
		}
		if size.Height > 0 {
			height = min(height, size.Height)
		}
	}
	if width > 8*s.Size() || height > 8*s.Size() {
		return nil, invalid("size of the image")
	}
	var palette []raster.Color
	if h.bits < 16 {
		count := int(h.colors)
		if count == 0 {
			count = 1 << h.bits
		}
		data := s.Next(4 * count)
		if data == nil {
			return nil, invalid("palette")
		}
		palette = dib.Palette(data, 4)
	}
	raw, err := h.raw(s, width, height, true)
	if err != nil {
		return nil, err
	}
	var more []raster.Channel
	if mask || h.bits == 32 {
		more = append(more, raster.Alpha)
	}
	if palette != nil {
		more = append(more, raster.Index)
	}
	m, err := o.NewImage(width, height, raster.SRGB, more...)
	if err != nil {
		return nil, err
	}
	m.Depth = 8
	h.setResolution(m)
	switch {
	case palette != nil:
		err = h.paint(m, raw, palette, h.bits == 1)
	case h.bits == 16:
		err = h.each(m, raw, readWords(m, masks))
	default:
		err = h.each(m, raw, func(y int, src []byte) error { dib.ReadColors(m, y, src, h.bits/8); return nil })
	}
	if err == nil && mask {
		err = h.readMask(m, s)
	}
	if err != nil {
		return nil, err
	}
	return []*raster.Image{m}, nil
}

// checkDIB examines the fields of a DIB file.
//
// Parameters:
//   - size: the size of the file.
func (h *header) checkDIB(size int) error {
	known := false
	switch h.bits {
	case 1, 4, 8, 16, 24, 32:
		known = true
	}
	switch {
	case h.width <= 0 || h.height == 0 || h.height == math.MinInt32:
		return invalid("size of the image")
	case h.planes != 1:
		return invalid("number of planes")
	case !known, h.compression == methodRLE8 && h.bits != 8, h.compression == methodRLE4 && h.bits != 4,
		h.compression == methodBitfields && h.bits < 16:
		return invalid("number of bits")
	case h.bits < 16 && h.colors > 1<<h.bits, h.bits >= 16 && h.colors != 0, h.important > 256:
		return invalid("number of colors")
	case h.compression == methodJPEG || h.compression == methodPNG:
		// ImageMagick does not support them.
		return fmt.Errorf("pixels in the format JPEG or PNG: %w", format.ErrUnsupported)
	case h.compression > methodPNG:
		return invalid("compression")
	case int(h.imageSize) > size:
		return invalid("size of the pixels")
	}
	return nil
}

// paint writes the colors of a palette to an image, and gives the palette to the image.
//
// Parameters:
//   - m: the image.
//   - raw: the bytes of the pixels.
//   - palette: the colors.
//   - tolerant: tells that a number that is too high selects the color 0. If not, such a number gives an error.
func (h *header) paint(m *raster.Image, raw []byte, palette []raster.Color, tolerant bool) error {
	bits := h.bits
	if h.compression == methodRLE4 {
		bits = 8 // The function raw gives a full byte for each pixel.
	}
	m.Palette = palette
	painter, numbers := indexed.NewPainter(m, palette), make([]byte, m.Width())
	return h.each(m, raw, func(y int, src []byte) error {
		indexed.Unpack(numbers, src, bits)
		if !indexed.Paint(painter, m.Row(y), numbers) && !tolerant {
			return invalid("number of a color")
		}
		return nil
	})
}

// readWords returns the function for [header.each] that reads the pixels with 16 bits of a DIB file.
//
// Parameters:
//   - m: the image that receives the samples.
//   - masks: the bits of red, green and blue.
func readWords(m *raster.Image, masks [3]uint32) func(y int, src []byte) error {
	n, alpha := len(m.Channels()), m.Offset(raster.Alpha)
	return func(y int, src []byte) error {
		for row := m.Row(y); len(row) >= n; row, src = row[n:], src[2:] {
			word := uint32(binary.LittleEndian.Uint16(src))
			for i, mask := range masks {
				row[i] = raster.From8(component(word, mask))
			}
			if alpha >= 0 {
				row[alpha] = raster.Max
			}
		}
		return nil
	}
}

// component returns a component of a pixel with 8 bits. The rounding is different from the one in BMP files.
//
// Parameters:
//   - word: the pixel.
//   - mask: the bits of the component. It is not 0.
func component(word, mask uint32) uint8 {
	low := bits.TrailingZeros32(mask)
	size := bits.Len32(mask) - low
	value := word & mask >> low
	if size >= 8 {
		return uint8(value >> (size - 8))
	}
	limit := uint32(1)<<size - 1
	return uint8((value*255 + limit/2) / limit)
}

// readMask reads the transparency mask after the pixels. An image with 32 bits has its own alpha channel and ignores the mask.
//
// Parameters:
//   - m: the image that receives the alpha values.
//   - s: the source at the start of the mask.
func (h *header) readMask(m *raster.Image, s *format.Source) error {
	stride := dib.Stride(m.Width(), 1)
	if m.Height() > s.Left()/stride {
		return invalid("some rows of the mask are missing")
	}
	return h.each(m, s.Next(stride*m.Height()), func(y int, src []byte) error {
		if h.bits != 32 {
			dib.ReadMask(m, y, src)
		}
		return nil
	})
}

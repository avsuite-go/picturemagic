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

// Changed: ported to Go from coders/miff.c in ImageMagick 7.1.2-39.

package miff

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/indexed"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/internal/samples"
	"github.com/avsuite-go/picturemagic/raster"
)

// errNumber is the error for a pixel whose color is not in the palette.
var errNumber = fmt.Errorf("a color number is not in the palette: %w", format.ErrCorrupt)

// maxColors is the largest number of colors in a palette.
const maxColors = raster.Max + 1

// decode reads all images of a file. It is the function [format.Format.Decode].
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	return readAll(s, identifier, func(h *header) (*raster.Image, error) { return h.readImage(s, o) })
}

// readAll reads the headers of a file one after the other.
//
// Parameters:
//   - s: the file.
//   - id: the text that each header must have.
//   - read: the function that reads the parts of an image after the header.
func readAll(s *format.Source, id string, read func(h *header) (*raster.Image, error)) ([]*raster.Image, error) {
	usual, err := raster.New(1, 1, raster.SRGB) // Its metadata are the usual values for a header.
	if err != nil {
		return nil, err
	}
	var images []*raster.Image
	version := 0.0
	for c, found := s.Byte(); ; c, found = s.Byte() {
		if len(images) > 0 { // The next image starts with the word "id".
			for found && !isGraph(c) {
				c, found = s.Byte()
			}
			if !found || c|0x20 != 'i' {
				return images, nil
			}
		}
		h := header{Metadata: usual.Metadata.Clone(), version: version, depth: 8, wanted: id}
		h.Compression = raster.CompressionNone
		if err := readHeader(s, c, &h); err != nil {
			return nil, err
		}
		version = h.version
		m, err := read(&h)
		if err != nil {
			return nil, fmt.Errorf("image %d: %w", len(images), err)
		}
		images = append(images, m)
	}
}

// nameEnd is the byte after each name in the list of a montage.
const nameEnd = "\xff"

// readProfiles reads the parts of an image between the header and the palette.
//
// Parameters:
//   - s: the file.
func (h *header) readProfiles(s *format.Source) {
	if h.Montage != nil { // The list of the names ends with a zero.
		var list []byte
		for c, found := s.Byte(); found && c != 0; c, found = s.Byte() {
			list = append(list, c)
		}
		if len(list) > 0 {
			h.Montage.Names = strings.Split(strings.TrimSuffix(string(list), nameEnd), nameEnd)
		}
	}
	for _, name := range h.profiles {
		if data := s.Next(int(s.Big32())); len(data) > 0 {
			h.Profiles.Set(name, slices.Clone(data))
		}
	}
}

// newImage makes the image for the header, without its samples.
//
// Parameters:
//   - palette: the palette, or nil.
//   - o: the options with the limits.
func (h *header) newImage(palette []raster.Color, o *format.DecodeOptions) (*raster.Image, error) {
	var more []raster.Channel
	if h.alpha {
		more = append(more, raster.Alpha)
	}
	if h.palette {
		more = append(more, raster.Index)
	}
	m, err := o.NewImage(h.width, h.height, h.space, more...)
	if err != nil {
		return nil, err
	}
	m.Metadata, m.Depth, m.Palette = h.Metadata, h.depth, palette
	m.LittleEndian = strings.EqualFold(h.endian, "LSB")
	m.Interlace, m.Type = raster.InterlaceNone, h.imageType()
	if h.space != raster.SRGB { // The value nil has a different meaning for these color spaces.
		m.Chromaticities = h.primaries()
	}
	return m, nil
}

// readImage reads the parts of an image after the header.
//
// Parameters:
//   - s: the file.
//   - o: the options with the settings.
func (h *header) readImage(s *format.Source, o *format.DecodeOptions) (*raster.Image, error) {
	h.readProfiles(s)
	h.depth = wholeDepth(h.depth)
	palette, err := h.readPalette(s)
	if err != nil {
		return nil, err
	}
	e := h.encoding(o)
	if h.quantum != "" {
		h.depth = e.Depth
	}
	if h.palette && (e.Float || e.Depth > 32) {
		return nil, fmt.Errorf("color numbers that are not integers with 8 to 32 bits: %w", format.ErrUnsupported)
	}
	runs := h.Compression == raster.CompressionRLE
	if runs && (e.Float || e.Depth > 32) || e.Depth > h.depth {
		return nil, fmt.Errorf("the compression and the samples do not agree: %w", format.ErrCorrupt)
	}
	unpack, err := h.unpacker(s)
	if err != nil {
		return nil, err
	}
	if runs && h.width/256 > s.Left()/h.height || h.Compression == raster.CompressionNone && h.width > s.Left()/h.height {
		return nil, errPixels // A pixel, or a run of 256 pixels, has one byte or more.
	}
	m, err := h.newImage(palette, o)
	if err != nil {
		return nil, err
	}
	p := newPacket(e, m, h.palette, runs)
	if h.width > math.MaxInt/64/h.height { // The number of bytes must fit into the address range.
		return nil, raster.ErrSize
	}
	data, err := unpack(p.size(), h.width, h.height)
	if err != nil {
		return nil, err
	}
	return m, p.fill(m, data)
}

// wholeDepth returns the smallest depth with full bytes that is sufficient.
func wholeDepth(depth int) int {
	for _, possible := range []int{8, 16, 32} {
		if depth <= possible {
			return possible
		}
	}
	return 64
}

// encoding returns the encoding of the samples. The header has priority over the settings.
//
// Parameters:
//   - o: the options with the settings.
func (h *header) encoding(o *format.DecodeOptions) samples.Encoding {
	defines := o.Defines.Clone()
	if h.endian != "" {
		defines.Set("endian", h.endian)
	}
	if h.quantum != "" {
		defines.Set(samples.FormatSetting, h.quantum)
	}
	return samples.NewEncoding(&defines, h.depth, false)
}

// imageType returns the type of the image.
func (h *header) imageType() raster.Type {
	switch {
	case h.palette:
		return raster.Paletted
	case h.space.IsGray():
		return raster.Grayscale
	case h.space == raster.CMYK:
		return raster.ColorSeparation
	}
	return raster.TrueColor
}

// readPalette reads the palette. If the header gives no number of colors, the palette has 256 gray values. The result is nil for an
// image without a palette.
//
// Parameters:
//   - s: the file.
func (h *header) readPalette(s *format.Source) ([]raster.Color, error) {
	if !h.palette {
		return nil, nil
	}
	if h.colors == 0 {
		palette := make([]raster.Color, 256)
		for i := range palette {
			v := raster.From8(uint8(i))
			palette[i] = raster.Color{Red: v, Green: v, Blue: v, Alpha: raster.Max}
		}
		return palette, nil
	}
	layout := samples.Layout{Depth: min(h.depth, 32)}
	data := s.Next(layout.RowSize(3 * h.colors))
	switch {
	case data == nil:
		return nil, fmt.Errorf("a palette of %d colors: %w", h.colors, format.ErrCorrupt)
	case h.colors > maxColors:
		return nil, fmt.Errorf("a palette of %d colors: %w", h.colors, format.ErrUnsupported)
	}
	parts := make([]float32, 3*h.colors)
	layout.Unpacker()(parts, data)
	palette := make([]raster.Color, 0, h.colors)
	for c := range slices.Chunk(parts, 3) {
		palette = append(palette, raster.Color{Red: c[0], Green: c[1], Blue: c[2], Alpha: raster.Max})
	}
	return palette, nil
}

// fill copies the samples to the image. If the file has a palette, the pixels get their colors from it.
//
// Parameters:
//   - m: the image.
//   - data: all rows, without a compression.
func (p *packet) fill(m *raster.Image, data []byte) error {
	unpack, size := p.encoding.Unpacker(), p.size()*m.Width()
	if len(m.Palette) == 0 { // The file and the image have the same order of the samples.
		parallel.Rows(m.Height(), func(y, end int) {
			for ; y < end; y++ {
				unpack(m.Row(y), data[y*size:])
				p.invert(m.Row(y))
			}
		})
		return nil
	}
	painter, alpha, inverse := indexed.NewPainter(m, m.Palette), m.Offset(raster.Alpha), 1/p.indexStep()
	n, parts := len(m.Channels()), len(p.channels)
	var wrong atomic.Bool
	parallel.Rows(m.Height(), func(y, end int) {
		run, numbers := make([]float32, m.Width()*parts), make([]uint16, m.Width())
		for ; y < end; y++ {
			unpack(run, data[y*size:])
			for x := range numbers {
				v := math.Round(float64(run[x*parts]) * inverse)
				if v >= maxColors {
					wrong.Store(true)
				}
				numbers[x] = uint16(min(v, raster.Max))
			}
			row := m.Row(y)
			if !indexed.Paint(painter, row, numbers) {
				wrong.Store(true)
			}
			if alpha >= 0 {
				for x := range numbers {
					row[x*n+alpha] = run[x*parts+1]
				}
			}
		}
	})
	if wrong.Load() {
		return errNumber
	}
	return nil
}

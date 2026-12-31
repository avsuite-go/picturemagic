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

// Changed: ported to Go from coders/vips.c in ImageMagick 7.1.2-39.

// Package vips reads and writes the files of the library libvips. A file has a header, the samples, and a text with more information.
package vips

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"slices"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/rows"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/internal/samples"
	"github.com/avsuite-go/picturemagic/raster"
)

// magic is the start of a file with the high bits first.
var magic = []byte{0x08, 0xf2, 0xa6, 0xb6}

// property is the name of the property with the text after the samples.
const property = "vips:metadata"

// millimeters is the number of millimeters in a centimeter, and millimetersPerInch that in an inch.
const (
	millimeters        = 10
	millimetersPerInch = 25.4
)

// maxBands is the largest number of samples of a pixel.
const maxBands = 5

// kind is the type of the samples in a file.
type kind uint32

const (
	uint8Kind   kind = 0
	int8Kind    kind = 1
	uint16Kind  kind = 2
	int16Kind   kind = 3
	uint32Kind  kind = 4
	int32Kind   kind = 5
	float32Kind kind = 6
	float64Kind kind = 8
)

// size returns the number of bytes of a sample, or 0 for a type that is not supported.
func (k kind) size() int {
	return map[kind]int{uint8Kind: 1, int8Kind: 1, uint16Kind: 2, int16Kind: 2, uint32Kind: 4, int32Kind: 4, float32Kind: 4, float64Kind: 8}[k]
}

// These are the numbers of the color spaces in a file.
const (
	gray   = 1
	xyz    = 12
	lab    = 13
	cmyk   = 15
	rgb    = 17
	lch    = 19
	srgb   = 22
	rgb16  = 25
	gray16 = 26
)

// spaces has the color spaces that the reader supports.
var spaces = map[uint32]raster.Colorspace{gray: raster.GRAY, gray16: raster.GRAY, cmyk: raster.CMYK, rgb: raster.RGB,
	rgb16: raster.RGB, srgb: raster.SRGB}

// header is the start of a file.
type header struct {
	Width, Height, Bands uint32
	_                    uint32 // The number of bits, in old files.
	Kind                 kind
	Coding               uint32 // The value 0 is for samples without a compression.
	Space                uint32
	X, Y                 float32 // The number of pixels in a millimeter.
	_                    [24]byte
}

// init registers the name.
func init() {
	format.Register(&format.Format{Name: "VIPS", Description: "VIPS image", Single: true, Decode: decode, Encode: encode,
		Detect: func(start []byte) bool { return byteOrder(start) != nil }})
}

// byteOrder returns the order of the bytes in a file, or nil if it is not a VIPS file.
//
// Parameters:
//   - start: the first bytes of the file.
func byteOrder(start []byte) binary.ByteOrder {
	switch {
	case bytes.HasPrefix(start, magic):
		return binary.BigEndian
	case len(start) >= len(magic) && binary.LittleEndian.Uint32(start) == binary.BigEndian.Uint32(magic):
		return binary.LittleEndian
	}
	return nil
}

// invalid returns the error for a damaged part of a file.
func invalid(part string) error { return fmt.Errorf("%s: %w", part, format.ErrCorrupt) }

// decode reads the image. It is the function [format.Format.Decode].
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	order := byteOrder(s.Next(len(magic)))
	if order == nil {
		return nil, invalid("start")
	}
	var h header
	if data := s.Next(binary.Size(h)); data == nil {
		return nil, invalid("header")
	} else if _, err := binary.Decode(data, order, &h); err != nil {
		return nil, err
	}
	space, found := spaces[h.Space]
	size := h.Kind.size()
	if !found || size == 0 || size == 1 && (h.Space == gray16 || h.Space == rgb16) || h.Coding != 0 {
		return nil, fmt.Errorf("color space %d with samples of type %d and coding %d: %w", h.Space, h.Kind, h.Coding, format.ErrUnsupported)
	}
	width, height, bands := int(h.Width), int(h.Height), int(h.Bands)
	if width == 0 || height == 0 || bands == 0 || bands > maxBands || height > s.Left()/(size*bands)/width {
		return nil, invalid("size")
	}
	var more []raster.Channel
	if bands == len(space.Channels())+1 {
		more = append(more, raster.Alpha)
	}
	m, err := o.NewImage(width, height, space, more...)
	if err != nil {
		return nil, err
	}
	colors.SetLight(m)
	m.Depth, m.LittleEndian = 8*size, order == binary.LittleEndian
	m.Resolution = raster.Resolution{X: resolution(h.X), Y: resolution(h.Y), Unit: raster.PixelsPerCentimeter}
	data, stride := s.Next(width*height*bands*size), width*bands*size
	read := h.Kind.reader(order, h.Space)
	from := bandsOf(m, bands)
	parallel.Rows(height, func(y, end int) {
		for ; y < end; y++ {
			row, line := m.Row(y), data[y*stride:]
			for i := range row {
				x, c := i/len(from), i%len(from)
				if from[c] >= 0 {
					row[i] = read(line[(x*bands+from[c])*size:])
				}
			}
		}
	})
	text, _, _ := bytes.Cut(s.Next(s.Left()), []byte{0})
	if len(text) > 0 {
		m.Properties.Set(property, string(text))
	}
	return []*raster.Image{m}, nil
}

// resolution changes a number from a header to the pixels in a centimeter. Numbers that are not reasonable give 0.
func resolution(v float32) float64 {
	if !(v >= 0 && v <= 1e9) {
		return 0
	}
	return float64(v) * millimeters
}

// bandsOf returns the band in the file for each channel of an image, or -1 for a channel that the file does not have.
//
// Parameters:
//   - m: the image.
//   - bands: the number of samples of a pixel in the file.
func bandsOf(m *raster.Image, bands int) []int {
	result := make([]int, len(m.Channels()))
	for i := range result {
		switch {
		case bands < 3 && m.Channels()[i] == raster.Alpha: // The file is gray, whatever its color space is.
			result[i] = 1
		case bands < 3 && i < 3:
			result[i] = 0
		case i >= bands:
			result[i] = -1
		case len(result) == 1: // ImageMagick uses the last color.
			result[i] = 2
		default:
			result[i] = i
		}
	}
	return result
}

// reader returns the function that changes the bytes of one sample.
//
// Parameters:
//   - order: the order of the bytes.
//   - space: the number of the color space in the file.
func (k kind) reader(order binary.ByteOrder, space uint32) func(data []byte) float32 {
	var float func(data []byte) float64
	switch k {
	case uint8Kind, int8Kind:
		return func(data []byte) float32 { return raster.From8(data[0]) }
	case uint16Kind, int16Kind:
		return func(data []byte) float32 { return float32(order.Uint16(data)) }
	case uint32Kind, int32Kind:
		return func(data []byte) float32 { return float32(float64(order.Uint32(data)) / (math.MaxUint32 / raster.Max)) }
	case float32Kind:
		float = func(data []byte) float64 { return float64(math.Float32frombits(order.Uint32(data))) }
	default:
		float = func(data []byte) float64 { return math.Float64frombits(order.Uint64(data)) }
	}
	// These numbers go from 0 to the largest integer of the type of the color space.
	integer := func(largest float64) func(data []byte) float32 {
		return func(data []byte) float32 {
			v := float(data)
			if !(v > 0) {
				return 0
			}
			return float32(math.Floor(min(v, largest)) * (raster.Max / largest))
		}
	}
	switch space {
	case gray, rgb:
		return integer(math.MaxUint8)
	case gray16, rgb16:
		return integer(math.MaxUint16)
	}
	return func(data []byte) float32 { return float32(raster.Max * float(data)) }
}

// encode writes the first image. It is the function [format.Format.Encode].
func encode(w io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
	m, err := images[0], error(nil)
	depth := 8
	if m.Depth > 8 {
		depth = 16
	}
	h := header{Width: uint32(m.Width()), Height: uint32(m.Height()), Kind: uint8Kind}
	numbers := map[raster.Colorspace]uint32{raster.GRAY: gray, raster.RGB: rgb, raster.SRGB: srgb, raster.CMYK: cmyk,
		raster.Lab: lab, raster.LCH: lch, raster.XYZ: xyz}
	if h.Space = numbers[m.Space]; h.Space == 0 {
		if m, err = rows.Color(m); err != nil {
			return err
		}
		h.Space = srgb
	}
	var components []samples.Component
	for _, c := range m.Space.Channels() {
		components = append(components, samples.Component(c))
	}
	if rows.IsGray(m) {
		h.Space, components = gray, components[:1]
	}
	if m.Has(raster.Alpha) {
		components = append(components, samples.Alpha)
	}
	if depth > 8 {
		h.Kind = uint16Kind
		switch h.Space {
		case gray:
			h.Space = gray16
		case rgb:
			h.Space = rgb16
		}
	}
	h.Bands = uint32(len(components))
	switch m.Resolution.Unit {
	case raster.PixelsPerCentimeter:
		h.X, h.Y = float32(m.Resolution.X/millimeters), float32(m.Resolution.Y/millimeters)
	case raster.PixelsPerInch:
		h.X, h.Y = float32(m.Resolution.X/millimetersPerInch), float32(m.Resolution.Y/millimetersPerInch)
	}
	e := samples.NewEncoding(&o.Defines, depth, m.LittleEndian)
	e.Layout = samples.Layout{Depth: depth, LittleEndian: e.LittleEndian}
	start, order := slices.Clone(magic), binary.ByteOrder(binary.BigEndian)
	if e.LittleEndian {
		slices.Reverse(start)
		order = binary.LittleEndian
	}
	if start, err = binary.Append(start, order, h); err != nil {
		return err
	}
	text, _ := m.Properties.Get(property)
	for _, part := range [][]byte{start, e.WriteRows(m, components...), []byte(text)} {
		if _, err := w.Write(part); err != nil {
			return err
		}
	}
	return nil
}

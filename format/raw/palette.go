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

// Changed: ported to Go from coders/mono.c and map.c in ImageMagick 7.1.2-39.

package raw

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/raster"
)

// setIndex sets the color of a pixel from the palette.
//
// Parameters:
//   - pixel: the samples of the pixel, with the channels red, green, blue and index.
//   - palette: the palette.
//   - index: the position in the palette.
func setIndex(pixel []float32, palette []raster.Color, index int) {
	c := &palette[index]
	pixel[0], pixel[1], pixel[2], pixel[3] = c.Red, c.Green, c.Blue, float32(index)
}

// isLittle tells if the setting "endian" selects the low bits first. This is the usual order.
func isLittle(defines *raster.Properties) bool {
	text, _ := defines.Get("endian")
	return !strings.EqualFold(text, "MSB")
}

// decodeMono reads a file with one bit for each pixel. The first pixel of a byte has the low bit. It is the function
// [format.Format.Decode].
func decodeMono(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	r, err := newReader(s, o)
	if err != nil {
		return nil, err
	}
	if err := r.skip(); err != nil {
		return nil, err
	}
	size := (r.width + 7) / 8
	data, err := r.rows(r.height, size)
	if err != nil {
		return nil, err
	}
	m, err := r.image(raster.SRGB, 1, raster.Index)
	if err != nil {
		return nil, err
	}
	m.Palette = []raster.Color{{Alpha: raster.Max}, raster.White}
	inverted := 0
	if isLittle(&o.Defines) {
		inverted = 1
	}
	for y := range r.height {
		row, from := m.Row(y), data[y*size:]
		for x := range r.width {
			setIndex(row[4*x:], m.Palette, int(from[x/8]>>(x%8)&1)^inverted)
		}
	}
	return []*raster.Image{m}, nil
}

// encodeMono writes one image. It is the function [format.Format.Encode].
func encodeMono(w io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
	m, err := reduce(images[0], raster.Bilevel, o)
	if err != nil {
		return err
	}
	size, n, little := (m.Width()+7)/8, len(m.Channels()), isLittle(&o.Defines)
	r, g, b := m.ColorOffsets()
	data := make([]byte, size*m.Height())
	for y := range m.Height() {
		row, to := m.Row(y), data[y*size:]
		for x := range m.Width() {
			p := row[x*n:]
			if dark := raster.Luma(p[r], p[g], p[b]) < raster.Max/2.0; dark == little {
				to[x/8] |= 1 << (x % 8)
			}
		}
	}
	_, err = w.Write(data)
	return err
}

// reduce changes the image to SRGB, and then to a type with few colors.
//
// Parameters:
//   - m: the image.
//   - kind: the type.
//   - o: the options with the setting "dither".
func reduce(m *raster.Image, kind raster.Type, o *format.EncodeOptions) (*raster.Image, error) {
	if !m.Space.IsSRGBCompatible() {
		var err error
		if m, err = colors.Convert(m, raster.SRGB, colors.Options{}); err != nil {
			return nil, err
		}
	}
	return colors.SetType(m, kind, dither(&o.Defines))
}

// decodeMap reads a file with a palette and one index for each pixel. The number after the size of the image is the number of the
// colors. It is the function [format.Format.Decode].
func decodeMap(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	r, err := newReader(s, o)
	if err != nil {
		return nil, err
	}
	if r.depth == 0 {
		return nil, errors.New("must specify image depth")
	}
	count := r.offset
	if count == 0 {
		count = 256
	}
	if count < 0 || r.depth <= 8 && count > 256 {
		return nil, fmt.Errorf("%d colors: %w", count, format.ErrCorrupt)
	}
	entry, layout := 3, wholeBytes(r.depth)
	colorData, err := r.rows(count, layout.RowSize(entry))
	if err != nil {
		return nil, err
	}
	size := 1 // The number of bytes of an index.
	if count > 256 {
		size = 2
	}
	data, err := r.rows(r.height, r.width*size)
	if err != nil {
		return nil, err
	}
	m, err := r.image(raster.SRGB, r.depth, raster.Index)
	if err != nil {
		return nil, err
	}
	components := make([]float32, entry*count)
	layout.Unpacker()(components, colorData)
	m.Palette = make([]raster.Color, count)
	for i := range m.Palette {
		c := components[entry*i:]
		m.Palette[i] = raster.Color{Red: c[0], Green: c[1], Blue: c[2], Alpha: raster.Max}
	}
	for i := range r.width * r.height {
		index := int(data[i*size])
		if size == 2 {
			index = index<<8 | int(data[2*i+1])
		}
		if index >= count {
			return nil, fmt.Errorf("the color %d of %d: %w", index, count, format.ErrCorrupt)
		}
		setIndex(m.Pix[4*i:], m.Palette, index)
	}
	return []*raster.Image{m}, nil
}

// encodeMap writes one image with 256 colors or fewer. It is the function [format.Format.Encode].
func encodeMap(w io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
	m, err := reduce(images[0], raster.Paletted, o)
	if err != nil {
		return err
	}
	data := make([]byte, 0, 3*len(m.Palette)+m.Width()*m.Height())
	for _, c := range m.Palette {
		data = append(data, raster.To8(c.Red), raster.To8(c.Green), raster.To8(c.Blue))
	}
	n := len(m.Channels())
	for i := m.Offset(raster.Index); i < len(m.Pix); i += n {
		data = append(data, byte(m.Pix[i]))
	}
	_, err = w.Write(data)
	return err
}

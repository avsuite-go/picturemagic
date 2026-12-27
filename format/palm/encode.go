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

// Changed: ported to Go from coders/palm.c in ImageMagick 7.1.2-39.

package palm

import (
	"encoding/binary"
	"io"
	"math"
	"slices"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/indexed"
	"github.com/avsuite-go/picturemagic/format/internal/rows"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/statistics"
)

// encode writes all images to one file. It is the function [format.Format.Encode].
func encode(w io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
	e := encoder{method: methodNone}
	switch o.Compression {
	case raster.CompressionRLE:
		e.method = methodRuns
	case raster.CompressionFax:
		e.method = methodRows
	}
	for i, m := range images {
		data, err := e.image(m)
		if err != nil {
			return err
		}
		if i < len(images)-1 {
			for len(data)%4 != 0 {
				data = append(data, 0)
			}
			if len(data)/4 > math.MaxUint16 {
				return format.ErrLimit
			}
			binary.BigEndian.PutUint16(data[10:], uint16(len(data)/4))
		}
		if _, err := w.Write(data); err != nil {
			return err
		}
	}
	return nil
}

// encoder writes images.
type encoder struct {
	method uint8
	dither colors.Dither // The method for an image without a palette. An image with a palette changes it for the images after it.
}

// bitsOf returns the smallest number of bits that is sufficient for a number of colors.
func bitsOf(count int) int {
	bits := 1
	for bits < 16 && 1<<bits < count {
		bits *= 2
	}
	return bits
}

// image returns the bytes of an image.
func (e *encoder) image(m *raster.Image) ([]byte, error) {
	m, err := rows.Color(m)
	if err != nil {
		return nil, err
	}
	bits := bitsOf(statistics.Colors(m))
	h := header{Bits: uint8(bits), Method: e.method}
	stride := (m.Width()*bits + 15) / 16 * 2
	if m.Width() > math.MaxUint16 || m.Height() > math.MaxUint16 || stride > math.MaxUint16 {
		return nil, format.ErrLimit
	}
	h.Width, h.Height, h.Stride = uint16(m.Width()), uint16(m.Height()), uint16(stride)
	if bits > 1 {
		h.Version = 1
	}
	if e.method != methodNone {
		h.Version = 2
		h.Flags |= flagCompressed
	}
	// extra has the bytes between the header and the pixels. The function pack writes the bytes of a row.
	var extra []byte
	var pack func(dst []byte, y int)
	switch {
	case bits == 16:
		h.Flags |= flagColor
		extra = []byte{5, 6, 5, 0, 0, 0, 0, 0}
		pack = func(dst []byte, y int) { h.packColors(dst, m, y, extra[5:]) }
	case bits < 8:
		if m, err = grays(m); err != nil {
			return nil, err
		}
		numbers, scale := make([]byte, m.Width()), scaleOf(len(m.Palette), bits)
		pack = func(dst []byte, y int) {
			clear(dst)
			indexed.Numbers(numbers, m, y)
			for x, number := range numbers {
				dst[x*bits/8] |= scale[number] << (8 - bits - x*bits%8)
			}
		}
	case indexed.Has(m, 256):
		h.Flags |= flagPalette
		e.dither = colors.NoDither
		if m, err = colors.Reduce(m, colors.ReduceOptions{Colors: len(m.Palette), Dither: e.dither}); err != nil {
			return nil, err
		}
		extra = binary.BigEndian.AppendUint16(nil, uint16(len(m.Palette)))
		for i, c := range m.Palette {
			extra = append(extra, byte(i), raster.To8(c.Red), raster.To8(c.Green), raster.To8(c.Blue))
		}
		pack = func(dst []byte, y int) { indexed.Numbers(dst[:m.Width()], m, y) }
	default:
		var numbers []byte
		if m, numbers, err = e.system(m); err != nil {
			return nil, err
		}
		pack = func(dst []byte, y int) {
			indexed.Numbers(dst[:m.Width()], m, y)
			for x := range dst[:m.Width()] {
				dst[x] = numbers[dst[x]]
			}
		}
	}
	pixels := e.pixels(m.Height(), stride, pack)
	out, err := binary.Append(nil, binary.BigEndian, h)
	if err != nil {
		return nil, err
	}
	if out = append(out, extra...); e.method != methodNone {
		out = binary.BigEndian.AppendUint16(out, uint16(len(pixels)+2))
	}
	return append(out, pixels...), nil
}

// packColors writes a row with 16 bits for each pixel. If a pixel is transparent, its color becomes the transparent color of the
// image.
//
// Parameters:
//   - dst: the bytes of the row.
//   - m: the image.
//   - y: the number of the row.
//   - transparent: receives the red, green and blue components of the transparent color.
func (h *header) packColors(dst []byte, m *raster.Image, y int, transparent []byte) {
	row, n := m.Row(y), len(m.Channels())
	r, g, b := m.ColorOffsets()
	alpha := m.Offset(raster.Alpha)
	for ; len(row) >= n; row, dst = row[n:], dst[2:] {
		red, green := raster.ToRange(row[r], limitRed), raster.ToRange(row[g], limitGreen)
		blue := raster.ToRange(row[b], limitBlue)
		if alpha >= 0 && row[alpha] == 0 {
			h.Flags |= flagTransparent
			transparent[0], transparent[1], transparent[2] = byte(red), byte(green), byte(blue)
		}
		binary.BigEndian.PutUint16(dst, uint16(red<<11|green<<5|blue))
	}
}

// grays returns the image with a palette of grays. The first color is the brightest one.
func grays(m *raster.Image) (*raster.Image, error) {
	m, err := colors.Convert(m, raster.GRAY, colors.Options{})
	if err != nil {
		return nil, err
	}
	if m, err = colors.SetType(m, raster.Paletted, colors.Riemersma); err != nil {
		return nil, err
	}
	order := make([]int, len(m.Palette))
	for i := range order {
		order[i] = i
	}
	light := func(i int) int { return int(m.Palette[i].Red) }
	slices.SortStableFunc(order, func(a, b int) int { return light(b) - light(a) })
	result := m.Clone()
	numbers := make([]float32, len(order)) // The new number for each number.
	result.Palette = make([]raster.Color, len(order))
	for i, old := range order {
		result.Palette[i], numbers[old] = m.Palette[old], float32(i)
	}
	for i := result.Offset(raster.Index); i < len(result.Pix); i += len(result.Channels()) {
		result.Pix[i] = numbers[int(result.Pix[i])]
	}
	return result, nil
}

// scaleOf returns the number in the file for each color number of a palette of grays.
//
// Parameters:
//   - count: the number of colors.
//   - bits: the number of bits in the file.
func scaleOf(count, bits int) []byte {
	scale := make([]byte, count)
	for i := range scale {
		scale[i] = byte(float32(float32(i)*float32(int(1)<<bits-1)) / float32(max(count-1, 1)))
	}
	return scale
}

// system returns the image with the colors of the operating system. The second result has the number in the file for each color of
// the palette of the image.
func (e *encoder) system(m *raster.Image) (*raster.Image, []byte, error) {
	palette, err := raster.New(len(system), 1, raster.SRGB)
	if err != nil {
		return nil, nil, err
	}
	for i, c := range system {
		copy(palette.Pix[3*i:], []float32{c.Red, c.Green, c.Blue})
	}
	results, err := colors.Remap([]*raster.Image{m}, palette, colors.ReduceOptions{Dither: e.dither})
	if err != nil {
		return nil, nil, err
	}
	numbers := make([]byte, 256)
	for i, c := range results[0].Palette {
		same := func(s raster.Color) bool {
			return raster.To8(s.Red) == raster.To8(c.Red) && raster.To8(s.Green) == raster.To8(c.Green) && raster.To8(s.Blue) == raster.To8(c.Blue)
		}
		numbers[i] = byte(max(slices.IndexFunc(system[:], same), 0))
	}
	return results[0], numbers, nil
}

// pixels returns the bytes of all rows, with or without compression.
//
// Parameters:
//   - height: the number of rows.
//   - stride: the number of bytes of a row.
//   - pack: writes the bytes of a row.
func (e *encoder) pixels(height, stride int, pack func(dst []byte, y int)) []byte {
	var out []byte
	row, last := make([]byte, stride), make([]byte, stride)
	for y := range height {
		pack(row, y)
		switch e.method {
		case methodNone:
			out = append(out, row...)
		case methodRuns:
			for rest := row; len(rest) > 0; {
				count := 1
				for count < min(len(rest), 255) && rest[count] == rest[0] {
					count++
				}
				out = append(out, byte(count), rest[0])
				rest = rest[count:]
			}
		case methodRows:
			mask := 0 // The position of the byte with the bits for the next 8 bytes.
			for i, v := range row {
				if i%8 == 0 {
					mask, out = len(out), append(out, 0)
				}
				if y == 0 || v != last[i] {
					out[mask] |= 0x80 >> (i % 8)
					out = append(out, v)
				}
			}
			row, last = last, row
		}
	}
	return out
}

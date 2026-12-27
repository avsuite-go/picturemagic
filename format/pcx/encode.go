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

// Changed: ported to Go from coders/pcx.c in ImageMagick 7.1.2-39.

package pcx

import (
	"bytes"
	"encoding/binary"
	"io"
	"math"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/indexed"
	"github.com/avsuite-go/picturemagic/format/internal/rows"
	"github.com/avsuite-go/picturemagic/raster"
)

// encode writes an image to a PCX file. More than one image gives a DCX file. It is the function [format.Format.Encode].
func encode(w io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
	if len(images) > 1 {
		return encodeList(w, images, o)
	}
	return encodeImage(w, images[0], o)
}

// encodeList writes all images to a DCX file. It is the function [format.Format.Encode].
func encodeList(w io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
	if len(images) > maxImages {
		return format.ErrLimit
	}
	start := binary.LittleEndian.AppendUint32(nil, listMark)
	start = append(start, make([]byte, 4*maxImages)...)
	var data bytes.Buffer
	for i, m := range images {
		position := len(start) + data.Len()
		if position > math.MaxUint32 {
			return format.ErrLimit
		}
		binary.LittleEndian.PutUint32(start[4*(i+1):], uint32(position))
		if err := encodeImage(&data, m, o); err != nil {
			return err
		}
	}
	if _, err := w.Write(start); err != nil {
		return err
	}
	_, err := data.WriteTo(w)
	return err
}

// encodeImage writes one image. The function selects the smallest type that has all colors.
func encodeImage(w io.Writer, m *raster.Image, o *format.EncodeOptions) error {
	if m.Width() > math.MaxUint16 || m.Height() > math.MaxUint16 {
		return format.ErrLimit
	}
	h := header{Mark: mark, Version: newest, Compressed: 1, Bits: 8, Planes: 1, PaletteType: 1}
	if o.Compression == raster.CompressionNone {
		h.Compressed = 0
	}
	h.place(m)
	// pack writes the bytes of all planes of a row.
	var pack func(row []byte, y int)
	var palette []byte
	if indexed.Has(m, 256) {
		palette = make([]byte, 3*256)
		for i, c := range m.Palette {
			palette[3*i], palette[3*i+1], palette[3*i+2] = raster.To8(c.Red), raster.To8(c.Green), raster.To8(c.Blue)
		}
		copy(h.Palette[:], palette)
		pack = h.packNumbers(m)
	} else {
		var err error
		if m, err = rows.Color(m); err != nil {
			return err
		}
		pack = h.packComponents(m)
	}
	h.Stride = uint16((m.Width()*int(h.Bits) + 7) / 8)
	start, err := binary.Append(nil, binary.LittleEndian, h)
	if err != nil {
		return err
	}
	if _, err := w.Write(start); err != nil {
		return err
	}
	row, out := make([]byte, int(h.Stride)*int(h.Planes)), []byte(nil)
	for y := range m.Height() {
		pack(row, y)
		out = append(out[:0], row...)
		if h.Compressed != 0 {
			out = out[:0]
			for plane := range int(h.Planes) {
				out = appendRuns(out, row[plane*int(h.Stride):][:h.Stride])
			}
		}
		if _, err := w.Write(out); err != nil {
			return err
		}
	}
	if palette != nil {
		_, err = w.Write(append([]byte{0x0c}, palette...))
	}
	return err
}

// place sets the size, the position and the resolution.
func (h *header) place(m *raster.Image) {
	// start returns a position. If the numbers cannot have it, the result is 0.
	start := func(position, size int) uint16 {
		if position > 0 && position+size <= math.MaxUint16+1 {
			return uint16(position)
		}
		return 0
	}
	h.Left, h.Top = start(m.Page.X, m.Width()), start(m.Page.Y, m.Height())
	h.Right, h.Bottom = h.Left+uint16(m.Width()-1), h.Top+uint16(m.Height()-1)
	scale := 1.0
	if m.Resolution.Unit == raster.PixelsPerCentimeter {
		scale = 2.54
	}
	// resolution changes a resolution to an integer.
	resolution := func(v float64) uint16 {
		if v = scale * v; !(v > 0) { // This includes NaN.
			return 0
		}
		return uint16(min(v+0.5, math.MaxUint16))
	}
	h.ResolutionX, h.ResolutionY = resolution(m.Resolution.X), resolution(m.Resolution.Y)
}

// packNumbers selects the number of bits and planes for an image with a palette, and returns the function that packs its rows.
func (h *header) packNumbers(m *raster.Image) func(row []byte, y int) {
	if rows.IsBlackWhite(m) {
		h.Bits = 1
		return func(row []byte, y int) { rows.Bits(row, m, y, true) }
	}
	if len(m.Palette) > oldPalette {
		return func(row []byte, y int) { indexed.Numbers(row, m, y) }
	}
	h.Bits, h.Planes = 1, 4
	numbers := make([]byte, m.Width())
	return func(row []byte, y int) {
		clear(row)
		indexed.Numbers(numbers, m, y)
		for plane := range int(h.Planes) {
			for x, number := range numbers {
				row[x/8] |= number >> plane & 1 << (7 - x%8)
			}
			row = row[h.Stride:]
		}
	}
}

// packComponents selects the number of planes for an image without a palette, and returns the function that packs its rows.
func (h *header) packComponents(m *raster.Image) func(row []byte, y int) {
	r, g, b := m.ColorOffsets()
	offsets := []int{r, g, b}
	if m.Has(raster.Alpha) {
		offsets = append(offsets, m.Offset(raster.Alpha))
	}
	h.Planes = uint8(len(offsets))
	return func(row []byte, y int) {
		for i, offset := range offsets {
			rows.WritePlane(row[i*m.Width():], m, y, offset)
		}
	}
}

// appendRuns compresses the bytes of one plane of a row, and adds them to the data.
func appendRuns(dst, src []byte) []byte {
	for len(src) > 0 {
		count := 1
		for count < min(len(src), maxRun) && src[count] == src[0] {
			count++
		}
		if count > 1 || src[0]&runMark == runMark {
			dst = append(dst, runMark|byte(count))
		}
		dst = append(dst, src[0])
		src = src[count:]
	}
	return dst
}

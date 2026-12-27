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

// Changed: ported to Go from coders/tga.c in ImageMagick 7.1.2-39.

package tga

import (
	"cmp"
	"encoding/binary"
	"io"
	"math"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/indexed"
	"github.com/avsuite-go/picturemagic/format/internal/rows"
	"github.com/avsuite-go/picturemagic/raster"
)

// encode writes the images one after the other. It is the function [format.Format.Encode].
func encode(w io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
	for _, m := range images {
		if err := encodeImage(w, m, o); err != nil {
			return err
		}
	}
	return nil
}

// writer makes the bytes of the pixels.
type writer struct {
	m    *raster.Image
	size int // The number of bytes of a pixel.
	// pack writes the bytes of all pixels of a row.
	pack func(dst []byte, y int)
	// same tells if two pixels are equal. The parameters are the samples of the pixels.
	same func(p, q []float32) bool
}

// encodeImage writes one image.
func encodeImage(w io.Writer, m *raster.Image, o *format.EncodeOptions) error {
	if m.Width() > math.MaxUint16 || m.Height() > math.MaxUint16 {
		return format.ErrLimit
	}
	m, err := rows.Color(m)
	if err != nil {
		return err
	}
	comment, _ := m.Properties.Get("comment")
	comment = comment[:min(len(comment), math.MaxUint8)]
	h := header{Comment: uint8(len(comment)), Width: uint16(m.Width()), Height: uint16(m.Height()), Bits: 8}
	h.X, h.Y = position(m.Page.X), position(m.Page.Y)
	depth, _ := o.Defines.Get("depth")
	p, palette := h.choose(m, o.Type(), depth == "5")
	runs := cmp.Or(o.Compression, m.Compression) == raster.CompressionRLE
	if runs {
		h.Type |= typeRuns
	}
	switch m.Orientation {
	case raster.BottomRight:
		h.Attributes |= bitRight
	case raster.OrientationUnknown, raster.TopLeft:
		h.Attributes |= bitTop
	case raster.TopRight:
		h.Attributes |= bitRight | bitTop
	}
	start, err := binary.Append(nil, binary.LittleEndian, h)
	if err != nil {
		return err
	}
	if _, err := w.Write(append(append(start, comment...), palette...)); err != nil {
		return err
	}
	row, out := make([]byte, p.size*m.Width()), []byte(nil)
	for y := range m.Height() {
		p.pack(row, y)
		out = row
		if runs {
			out = p.appendRuns(make([]byte, 0, len(row)+m.Width()), row, y)
		}
		if _, err := w.Write(out); err != nil {
			return err
		}
	}
	if format.Enabled(&o.Defines, "tga:write-footer") {
		_, err = w.Write([]byte("\x00\x00\x00\x00\x00\x00\x00\x00" + footer + "\x00"))
	}
	return err
}

// position returns the number for a position, or 0 if the format cannot have it.
func position(v int) uint16 {
	if v < 0 || v > math.MaxUint16 {
		return 0
	}
	return uint16(v)
}

// choose selects the type of the file. The results are the writer for the pixels and the bytes of the palette.
//
// Parameters:
//   - m: the image.
//   - wanted: the type that the caller wants, or [raster.TypeUnknown].
//   - small: use 5 bits for each component.
func (h *header) choose(m *raster.Image, wanted raster.Type, small bool) (writer, []byte) {
	alpha := m.Has(raster.Alpha)
	p := writer{m: m, size: 1}
	canBeGray := wanted != raster.TrueColor && wanted != raster.TrueColorAlpha && wanted != raster.Paletted
	r, g, b := m.ColorOffsets()
	switch {
	case canBeGray && !alpha && rows.IsGray(m):
		h.Type = typeGray
		luma := func(p []float32) float64 { return raster.Luma(p[r], p[g], p[b]) }
		p.pack = func(dst []byte, y int) {
			row, n := m.Row(y), len(m.Channels())
			for x := range dst {
				dst[x] = raster.To8(float32(luma(row[x*n:])))
			}
		}
		p.same = func(p, q []float32) bool { return luma(p) == luma(q) }
	case indexed.Has(m, 256):
		h.Type, h.HasPalette, h.PaletteCount, h.PaletteBits = typeNumbers, 1, uint16(len(m.Palette)), 24
		p.pack = func(dst []byte, y int) { indexed.Numbers(dst, m, y) }
		index := m.Offset(raster.Index)
		p.same = func(p, q []float32) bool { return p[index] == q[index] }
		if small {
			h.PaletteBits = 16
		} else if alpha {
			h.PaletteBits = 32
		}
		return p, packPalette(m.Palette, small, alpha)
	default:
		h.Type = typeColor
		offsets := []int{b, g, r}
		if alpha {
			offsets = append(offsets, m.Offset(raster.Alpha))
		}
		p.same = func(p, q []float32) bool {
			for _, i := range offsets {
				if p[i] != q[i] {
					return false
				}
			}
			return true
		}
		if small {
			p.size, p.pack = 2, func(dst []byte, y int) { pack5(dst, m, y) }
			if alpha {
				h.Attributes = 1
			}
		} else {
			p.size, p.pack = len(offsets), func(dst []byte, y int) { rows.Order("BGRA"[:len(offsets)]).Write(dst, m, y) }
			if alpha {
				h.Attributes = 8
			}
		}
		h.Bits = uint8(8 * p.size)
	}
	return p, nil
}

// packPalette returns the bytes of a palette.
//
// Parameters:
//   - palette: the colors.
//   - small: use 5 bits for each component.
//   - alpha: the colors can be transparent.
func packPalette(palette []raster.Color, small, alpha bool) []byte {
	var out []byte
	for _, c := range palette {
		if small {
			out = binary.LittleEndian.AppendUint16(out, number5(c.Red, c.Green, c.Blue, alpha && c.Alpha > raster.Max/2.0))
			continue
		}
		out = append(out, raster.To8(c.Blue), raster.To8(c.Green), raster.To8(c.Red))
		if alpha {
			out = append(out, raster.To8(c.Alpha))
		}
	}
	return out
}

// pack5 changes the pixels of a row to 16 bits.
func pack5(dst []byte, m *raster.Image, y int) {
	row, n := m.Row(y), len(m.Channels())
	r, g, b := m.ColorOffsets()
	alpha := m.Offset(raster.Alpha)
	for ; len(row) >= n; row, dst = row[n:], dst[2:] {
		opaque := alpha >= 0 && row[alpha] > raster.Max/2.0
		binary.LittleEndian.PutUint16(dst, number5(row[r], row[g], row[b], opaque))
	}
}

// maxRun is the largest number of pixels in one part of the compressed data.
const maxRun = 128

// appendRuns compresses the pixels of a row. The function compares the samples, and not the bytes. Thus a run can stop between two
// pixels with the same bytes, as in ImageMagick.
//
// Parameters:
//   - dst: receives the data.
//   - row: the bytes of the pixels.
//   - y: the number of the row in the image.
func (p *writer) appendRuns(dst, row []byte, y int) []byte {
	samples, n, width := p.m.Row(y), len(p.m.Channels()), p.m.Width()
	pixel := func(x int) []float32 { return samples[x*n:][:n] }
	different := 0 // The number of pixels before x that are not in the data.
	for x := 0; x < width; {
		equal := 1
		for different+equal < maxRun && x+equal < width && p.same(pixel(x+equal), pixel(x+equal-1)) {
			equal++
		}
		start := x
		x += equal
		if equal < 3 { // A short run stays with the different pixels.
			different += equal
			start = x
		}
		if different > 0 && (equal >= 3 || different == maxRun || x == width) {
			dst = append(dst, byte(different-1))
			dst = append(dst, row[(start-different)*p.size:start*p.size]...)
			different = 0
		}
		if equal >= 3 {
			dst = append(dst, byte(equal-1)|0x80)
			dst = append(dst, row[start*p.size:][:p.size]...)
		}
	}
	return dst
}

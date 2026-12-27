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

// Changed: ported to Go from coders/xwd.c in ImageMagick 7.1.2-39.

package xwd

import (
	"encoding/binary"
	"io"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/indexed"
	"github.com/avsuite-go/picturemagic/format/internal/rows"
	"github.com/avsuite-go/picturemagic/raster"
)

// encode writes the images one after the other. It is the function [format.Format.Encode].
func encode(w io.Writer, images []*raster.Image, _ *format.EncodeOptions) error {
	for _, m := range images {
		if m.Width() > maxPixelsOfRow || m.Height() > maxPixelsOfRow {
			return format.ErrLimit
		}
		m, err := rows.Color(m)
		if err != nil {
			return err
		}
		if err := encodeImage(w, m); err != nil {
			return err
		}
	}
	return nil
}

// encodeImage writes one image, with a palette if this is possible. The format has no alpha.
func encodeImage(w io.Writer, m *raster.Image) error {
	comment, _ := m.Properties.Get("comment")
	width, height := uint32(m.Width()), uint32(m.Height())
	h := header{Size: headerSize + uint32(len(comment)) + 1, Version: version, Format: formatPixels, Width: width, Height: height,
		ByteOrder: msbFirst, BitOrder: msbFirst, WindowWidth: width, WindowHeight: height}
	var pack func(row []byte, y int)
	if indexed.Has(m, 256) {
		h.Depth, h.Unit, h.Pad, h.Bits, h.ComponentBits, h.Class = 8, 8, 8, 8, 8, classPalette
		h.PaletteSize = uint32(len(m.Palette))
		h.Colors, h.Stride = h.PaletteSize, width
		pack = func(row []byte, y int) { indexed.Numbers(row, m, y) }
	} else {
		h.Depth, h.Unit, h.Pad, h.Bits, h.ComponentBits, h.Class = 24, 32, 32, 24, 24, classDirect
		h.Masks = [3]uint32{0xff0000, 0xff00, 0xff}
		h.PaletteSize, h.Stride = 256, (3*width+3)/4*4
		pack = func(row []byte, y int) { rows.RGB.Write(row, m, y) }
	}
	out, err := binary.Append(nil, binary.BigEndian, h)
	if err != nil {
		return err
	}
	out = append(append(out, comment...), 0)
	for i := range int(h.Colors) {
		c := m.Palette[i]
		entry := color{Pixel: uint32(i), Red: raster.To16(c.Red), Green: raster.To16(c.Green), Blue: raster.To16(c.Blue), Flags: colorAll}
		if out, err = binary.Append(out, binary.BigEndian, entry); err != nil {
			return err
		}
	}
	if _, err := w.Write(out); err != nil {
		return err
	}
	row := make([]byte, h.Stride)
	for y := range m.Height() {
		pack(row, y)
		if _, err := w.Write(row); err != nil {
			return err
		}
	}
	return nil
}

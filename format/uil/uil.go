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

// Changed: ported to Go from coders/uil.c in ImageMagick 7.1.2-39.

// Package uil writes pictures as a table in the User Interface Language of X-Motif.
package uil

import (
	"bytes"
	"fmt"
	"io"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/identifier"
	"github.com/avsuite-go/picturemagic/format/internal/indexed"
	"github.com/avsuite-go/picturemagic/format/internal/pixeltext"
	"github.com/avsuite-go/picturemagic/format/internal/rows"
	"github.com/avsuite-go/picturemagic/raster"
)

// init registers the name.
func init() {
	format.Register(&format.Format{Name: "UIL", Description: "X-Motif UIL table", Single: true, Encode: encode})
}

// encode writes the first image. The transparent pixels get the color of the background. It is the function [format.Format.Encode].
func encode(w io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
	m, err := rows.Color(images[0])
	if err != nil {
		return err
	}
	var transparent func(x, y int) bool // It is nil if the picture has no transparent pixel.
	if !indexed.Has(m, 256) {
		transparent = findTransparent(m)
		if m, err = colors.SetType(m, raster.Paletted, colors.Riemersma); err != nil {
			return err
		}
	}
	count := len(m.Palette)
	if transparent != nil {
		count++
	}
	symbols, name := pixeltext.New(count), identifier.FromPath(o.Path)
	out := fmt.Appendf(nil, "/* UIL */\nvalue\n  %s_ct : color_table(\n", name)
	for i := range count {
		symbol := bytes.ReplaceAll(symbols.Of(i), []byte("'"), []byte("''"))
		if i == len(m.Palette) {
			out = fmt.Appendf(out, "    background color = '%s'", symbol)
		} else {
			c, side := m.Palette[i], "foreground"
			c.Alpha = raster.Max
			if raster.Luma(c.Red, c.Green, c.Blue) < raster.Max/2.0 {
				side = "background"
			}
			out = fmt.Appendf(out, "    color('%s',%s) = '%s'", colors.Spec{Color: c, Space: raster.SRGB, HasAlpha: true, Depth: 8}.Hex(), side, symbol)
		}
		if i < count-1 {
			out = append(out, ",\n"...)
		}
	}
	out = fmt.Appendf(out, ");\n  %s_icon : icon(color_table = %[1]s_ct,\n", name)
	numbers := make([]byte, m.Width())
	for y := range m.Height() {
		out = append(out, "    \""...)
		indexed.Numbers(numbers, m, y)
		for x, number := range numbers {
			i := int(number)
			if transparent != nil && transparent(x, y) {
				i = len(m.Palette)
			}
			out = append(out, symbols.Of(i)...)
		}
		if y < m.Height()-1 {
			out = append(out, "\",\n"...)
		} else {
			out = append(out, "\");\n"...)
		}
	}
	_, err = w.Write(out)
	return err
}

// findTransparent returns a function that tells if a pixel is fully transparent. The result is nil if there is no such pixel.
func findTransparent(m *raster.Image) func(x, y int) bool {
	step, alpha := len(m.Channels()), m.Offset(raster.Alpha)
	if alpha < 0 {
		return nil
	}
	for i := alpha; i < len(m.Pix); i += step {
		if m.Pix[i] == 0 {
			return func(x, y int) bool { return m.Row(y)[x*step+alpha] == 0 }
		}
	}
	return nil
}

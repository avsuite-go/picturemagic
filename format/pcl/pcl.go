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

// Changed: ported to Go from coders/pcl.c in ImageMagick 7.1.2-39.

// Package pcl writes the format PCL, the language of many laser printers. The reader is in the module media.
package pcl

import (
	"bytes"
	"fmt"
	"io"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/filter"
	"github.com/avsuite-go/picturemagic/format/internal/indexed"
	"github.com/avsuite-go/picturemagic/format/internal/rows"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/raster"
)

func init() {
	format.Register(&format.Format{Name: "PCL", Description: "Printer Control Language", Encode: encode})
}

const usualDensity = 75 // The usual number of dots in an inch.

// reset is the command that sets all properties of the printer to their usual values.
const reset = "\x1bE"

// These are the compression methods of the language.
const (
	plain    = 0
	packBits = 2
	delta    = 3 // The row has only the differences from the row before it.
)

// These are the first two numbers of the command that selects the colors.
const (
	byIndex = "\x00\x01"
	byColor = "\x00\x03"
)

// encode writes images, with one page for each image. It is the function [format.Format.Encode].
func encode(w io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
	for _, m := range images {
		if err := writePage(w, m, o); err != nil {
			return err
		}
	}
	_, err := io.WriteString(w, reset)
	return err
}

// writePage writes an image.
//
// Parameters:
//   - w: the destination.
//   - m: the image.
//   - o: the options.
func writePage(w io.Writer, m *raster.Image, o *format.EncodeOptions) error {
	m, err := rows.Color(m)
	if err != nil {
		return err
	}
	density := usualDensity
	if text, found := o.Defines.Get("density"); found {
		v, _ := geometry.Parse(text)
		density = int(v.Rho)
	}
	var b bytes.Buffer
	fmt.Fprintf(&b, "%s\x1b*r3F\x1b*r%ds%dT\x1b*t%dR\x1b&l0E", reset, m.Width(), m.Height(), density)
	row, pack := layout(&b, m)
	method := delta
	switch o.Compression {
	case raster.CompressionNone:
		method = plain
	case raster.CompressionRLE:
		method = packBits
	}
	start := 1
	if format.Enabled(&o.Defines, "pcl:fit-to-page") {
		start = 3
	}
	fmt.Fprintf(&b, "\x1b*r%dA\x1b*b0Y\x1b*b%dM", start, method)

	before := make([]byte, len(row))
	for y := range m.Height() {
		pack(row, y)
		if y == 0 {
			for i, v := range row {
				before[i] = ^v // Then the first row has no byte in common with the row before it.
			}
		}
		data := row
		switch method {
		case packBits:
			data = filter.RunLength(row)
		case delta:
			data = appendDelta(nil, before, row)
			copy(before, row)
		}
		fmt.Fprintf(&b, "\x1b*b%dW", len(data))
		b.Write(data)
		if _, err := b.WriteTo(w); err != nil {
			return err
		}
	}
	_, err = io.WriteString(w, "\x1b*rB")
	return err
}

// layout writes the commands that select the type of the pixels. The function selects the smallest type that has all colors.
//
// It returns a buffer for a row, and the function that changes a row of the image to bytes.
//
// Parameters:
//   - b: receives the commands.
//   - m: the image.
func layout(b *bytes.Buffer, m *raster.Image) (row []byte, pack func(row []byte, y int)) {
	const bits = "\x08\x08\x08" // For each color.
	switch {
	case rows.IsBlackWhite(m):
		return make([]byte, (m.Width()+7)/8), func(row []byte, y int) { rows.Bits(row, m, y, true) }
	case indexed.Has(m, 256):
		b.WriteString("\x1b*v6W" + byIndex + "\x08" + bits)
		for i, c := range m.Palette {
			fmt.Fprintf(b, "\x1b*v%da%db%dc%dI", raster.To8(c.Red), raster.To8(c.Green), raster.To8(c.Blue), i)
		}
		for i := len(m.Palette); i < 256; i++ {
			fmt.Fprintf(b, "\x1b*v%dI", i)
		}
		return make([]byte, m.Width()), func(row []byte, y int) { indexed.Numbers(row, m, y) }
	default:
		b.WriteString("\x1b*v6W" + byColor + "\x00" + bits)
		return make([]byte, 3*m.Width()), func(row []byte, y int) { rows.RGB.Write(row, m, y) }
	}
}

// appendDelta adds the differences between two rows. Each part has a distance from the last part, and not more than eight new bytes.
//
// Parameters:
//   - dst: the function adds the bytes to this slice.
//   - before, row: the two rows.
func appendDelta(dst, before, row []byte) []byte {
	const (
		longest = 8  // The largest number of new bytes in a part.
		more    = 31 // The distance continues in the next byte.
	)
	for x := 0; ; {
		start := x
		for x < len(row) && row[x] == before[x] {
			x++
		}
		if x == len(row) {
			return dst
		}
		distance := x - start
		for start = x; x < len(row) && row[x] != before[x]; {
			x++
		}
		for part := row[start:x]; len(part) > 0; distance = 0 {
			n := min(len(part), longest)
			dst = append(dst, byte((n-1)<<5|min(distance, more)))
			if distance >= more {
				for distance -= more; distance >= 255; distance -= 255 {
					dst = append(dst, 255)
				}
				dst = append(dst, byte(distance))
			}
			dst = append(dst, part[:n]...)
			part = part[n:]
		}
	}
}

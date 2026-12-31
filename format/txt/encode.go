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

// Changed: ported to Go from coders/txt.c in ImageMagick 7.1.2-39.

package txt

import (
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
)

const (
	usualPrecision = 6       // The number of digits in the numbers of a color.
	blockPixels    = 1 << 16 // The writer makes the text for this number of pixels at the same time.
)

// writer has the settings for one image.
type writer struct {
	m         *raster.Image
	limit     uint64 // The integer for full intensity.
	depth     int
	channels  int // The number of samples in a line.
	precision int
}

// newWriter returns a writer with the depth for an image.
//
// Parameters:
//   - m: the image.
func newWriter(m *raster.Image) *writer {
	depth := 8
	if m.Depth > depth {
		depth = 16
	}
	return &writer{m: m, depth: depth, limit: raster.DepthMax(depth)}
}

// precisionOf returns the number of digits that the user selected.
func precisionOf(o *format.EncodeOptions) int {
	if text, found := o.Defines.Get("precision"); found {
		if n, err := strconv.Atoi(text); err == nil && n > 0 {
			return n
		}
	}
	return usualPrecision
}

// encode writes the images one after the other. It is the function [format.Format.Encode].
func encode(w io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
	precision := precisionOf(o)
	for _, m := range images {
		e := newWriter(m)
		e.precision = precision
		for _, c := range m.Channels() {
			if c != raster.Index && o.Selection.Has(c) {
				e.channels++
			}
		}
		e.channels = max(e.channels, 1)
		row := e.pixels
		if o.Name == "SPARSE-COLOR" {
			row = e.points
		} else if err := e.header(w); err != nil {
			return err
		}
		if err := e.rows(w, row); err != nil {
			return err
		}
	}
	return nil
}

// space returns the name of the color space, with the letter "a" if the image has an alpha channel.
func (e *writer) space() string {
	space := strings.ToLower(e.m.Space.String())
	if e.m.Has(raster.Alpha) {
		space += "a"
	}
	return space
}

// header writes the first line.
func (e *writer) header(w io.Writer) error {
	_, err := fmt.Fprintf(w, "%s %d,%d,0,%d,%s\n", signature, e.m.Width(), e.m.Height(), e.limit, e.space())
	return err
}

// rows makes the text of the rows in parallel and writes it.
//
// Parameters:
//   - w: the destination.
//   - row: adds the text of a row to a buffer.
func (e *writer) rows(w io.Writer, row func(b []byte, y int) []byte) error {
	texts := make([][]byte, max(blockPixels/e.m.Width(), 1))
	for start := 0; start < e.m.Height(); start += len(texts) {
		texts = texts[:min(len(texts), e.m.Height()-start)]
		parallel.Rows(len(texts), func(i, end int) {
			for ; i < end; i++ {
				texts[i] = row(texts[i][:0], start+i)
			}
		})
		for _, text := range texts {
			if _, err := w.Write(text); err != nil {
				return err
			}
		}
	}
	return nil
}

// color returns a pixel with the depth of the file.
func (e *writer) color(x, y int) colors.Spec {
	c := colors.At(e.m, x, y)
	c.Depth = e.depth
	return c
}

// position adds the position of a pixel to a buffer.
func position(b []byte, x, y int) []byte {
	b = append(strconv.AppendInt(b, int64(x), 10), ',')
	return strconv.AppendInt(b, int64(y), 10)
}

// points adds the opaque pixels of a row, such as "0,1,srgb(255,0,0) ", to a buffer.
func (e *writer) points(b []byte, y int) []byte {
	for x := range e.m.Width() {
		if c := e.color(x, y); c.Alpha == raster.Max {
			b = append(append(position(b, x, y), ','), c.Function(e.precision)...)
			b = append(b, ' ')
		}
	}
	return b
}

// pixels adds the lines of a row, such as "0,1: (255,0,0)  #FF0000  red", to a buffer. As in ImageMagick, a selection of channels
// changes only the number of the samples.
func (e *writer) pixels(b []byte, y int) []byte {
	row, n := e.m.Row(y), len(e.m.Channels())
	for x := range e.m.Width() {
		b = append(position(b, x, y), ": ("...)
		for i, v := range row[x*n : x*n+e.channels] {
			if i > 0 {
				b = append(b, ',')
			}
			b = strconv.AppendUint(b, raster.ToRange(v, e.limit), 10)
		}
		c := e.color(x, y)
		b = append(append(b, ")  "...), c.Hex()...)
		b = append(append(b, "  "...), c.Name(e.precision)...)
		b = append(b, '\n')
	}
	return b
}

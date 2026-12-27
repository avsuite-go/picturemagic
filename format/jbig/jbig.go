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

// Changed: ported to Go from coders/jbig.c in ImageMagick 7.1.2-39.

// Package jbig reads and writes black and white images of the method JBIG. The files usually have several resolutions.
//
// These settings change the writer:
//
//	density  the largest size of the image with the lowest resolution, for example "640x480"
//	scene    the number of smaller copies in the file
package jbig

import (
	"io"
	"slices"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/indexed"
	"github.com/avsuite-go/picturemagic/format/internal/jbig"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/raster"
)

// init registers the formats. The start of a file has no special bytes, thus only the name selects these formats.
func init() {
	for _, name := range []string{"JBIG", "JBG", "BIE"} {
		format.Register(&format.Format{Name: name, Description: "Joint Bi-level Image experts Group interchange format", Module: "JBIG",
			Decode: decode, Encode: encode, Single: name == "BIE"})
	}
}

// palette has the colors for the numbers in the result.
var palette = []raster.Color{{Alpha: raster.Max}, raster.White}

// decode reads all images of a file. It is the function [format.Format.Decode].
func decode(s *format.Source, o *format.DecodeOptions) (images []*raster.Image, err error) {
	for data := s.Next(s.Left()); len(images) == 0 || len(data) > 0; {
		h, rest, err := jbig.ParseHeader(data)
		if err != nil {
			return nil, err
		}
		// The smaller copies need one third of the memory for the image.
		if err := o.Reserve(1, int(h.Width), int(h.Height), int(h.Planes)); err != nil {
			return nil, err
		}
		planes, rest, err := h.Decode(rest)
		if err != nil {
			return nil, err
		}
		data = rest
		m, err := o.NewImage(int(h.Width), int(h.Height), raster.SRGB, raster.Index)
		if err != nil {
			return nil, err
		}
		m.Depth, m.Compression = 8, raster.CompressionJBIG2
		m.Resolution.X, m.Resolution.Y = 300, 300
		m.Palette = slices.Clone(palette)
		painter := indexed.NewPainter(m, palette)
		for y := range m.Height() {
			row := planes[0].Row(y)
			for x := range row {
				row[x] ^= 1 // Black is 1 in the file.
			}
			indexed.Paint(painter, m.Row(y), row)
		}
		images = append(images, m)
	}
	return images, nil
}

// encode writes all images. It is the function [format.Format.Encode].
func encode(w io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
	for _, m := range images {
		m, err := colors.SetType(m, raster.Bilevel, colors.Riemersma)
		if err != nil {
			return err
		}
		plane := jbig.NewPlane(m.Width(), m.Height())
		step := len(m.Channels())
		for y := range m.Height() {
			from, to := m.Row(y), plane.Row(y)
			for x := range to {
				if from[x*step] < raster.Max/2 {
					to[x] = 1
				}
			}
		}
		data, err := jbig.NewHeader(m.Width(), m.Height(), layers(m, o)).Encode(plane)
		if err != nil {
			return err
		}
		if _, err := w.Write(data); err != nil {
			return err
		}
	}
	return nil
}

// layers returns the number of smaller copies in the file. Without a setting, the smallest copy has not more than 640×480 pixels.
//
// Parameters:
//   - m: the image.
//   - o: the options of the user.
func layers(m *raster.Image, o *format.EncodeOptions) int {
	const most, limit = 6, 1 << 30
	if text, found := o.Defines.Get("scene"); found {
		if v, _ := number.Parse(text); v >= 1 {
			return int(min(v, 31))
		}
	}
	columns, rows := 640.0, 480.0
	if text, found := o.Defines.Get("density"); found {
		v, flags := geometry.Parse(text)
		if columns, rows = v.Rho, v.Sigma; !flags.Has(geometry.HasHeight) {
			rows = columns
		}
	}
	if m.Resolution.Unit == raster.PixelsPerCentimeter {
		columns, rows = 2.54*columns, 2.54*rows
	}
	width, height, n := m.Width(), m.Height(), 0
	for ; n < most && (width > int(min(columns, limit)) || height > int(min(rows, limit))); n++ {
		width, height = (width+1)/2, (height+1)/2
	}
	return n
}

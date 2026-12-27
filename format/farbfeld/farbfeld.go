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

// Changed: ported to Go from coders/farbfeld.c in ImageMagick 7.1.2-39.

// Package farbfeld reads and writes the format farbfeld. Each pixel has red, green, blue and alpha with 16 bits.
package farbfeld

import (
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"strings"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/rows"
	"github.com/avsuite-go/picturemagic/raster"
)

// init registers the names.
func init() {
	for _, name := range []string{"FARBFELD", "FF"} {
		format.Register(&format.Format{Name: name, Module: "FARBFELD", Description: "Farbfeld", Single: true, Detect: isFarbfeld,
			Decode: decode, Encode: encode})
	}
}

// mark is the start of a file.
const mark = "farbfeld"

// pixelSize is the number of bytes of a pixel.
const pixelSize = 8

// layout is the layout of a sample.
var layout = raster.Layout{Depth: 16}

// isFarbfeld tells if a file starts with the name of the format. As in ImageMagick, it ignores the case of the letters.
func isFarbfeld(start []byte) bool {
	return len(start) >= len(mark) && strings.EqualFold(string(start[:len(mark)]), mark)
}

// invalid returns the error for a damaged part of a file.
func invalid(part string) error { return fmt.Errorf("%s: %w", part, format.ErrCorrupt) }

// decode reads the image. It is the function [format.Format.Decode].
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	start := string(s.Next(len(mark)))
	width, height := int64(s.Big32()), int64(s.Big32())
	if s.Short() || start != mark || width == 0 || height == 0 {
		return nil, invalid("header")
	}
	if height > int64(s.Left())/pixelSize/width {
		return nil, invalid("size")
	}
	m, err := o.NewImage(int(width), int(height), raster.SRGB, raster.Alpha)
	if err != nil {
		return nil, err
	}
	m.Type, m.Depth = raster.TrueColor, 16
	layout.Unpacker()(m.Pix, s.Next(2*len(m.Pix)))
	return []*raster.Image{m}, nil
}

// encode writes the images one after the other. It is the function [format.Format.Encode].
func encode(w io.Writer, images []*raster.Image, _ *format.EncodeOptions) error {
	pack := layout.Packer()
	for _, m := range images {
		if m.Width() > math.MaxUint32 || m.Height() > math.MaxUint32 {
			return format.ErrLimit
		}
		m, err := rows.Color(m)
		if err != nil {
			return err
		}
		if m, err = m.Direct(true, true); err != nil {
			return err
		}
		header := binary.BigEndian.AppendUint32([]byte(mark), uint32(m.Width()))
		if _, err := w.Write(binary.BigEndian.AppendUint32(header, uint32(m.Height()))); err != nil {
			return err
		}
		row := make([]byte, pixelSize*m.Width())
		for y := range m.Height() {
			pack(row, m.Row(y))
			if _, err := w.Write(row); err != nil {
				return err
			}
		}
	}
	return nil
}

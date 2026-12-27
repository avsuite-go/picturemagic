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

// Changed: ported to Go from coders/sct.c in ImageMagick 7.1.2-39.

// Package sct reads the images of Scitex computers, which are for printers.
package sct

import (
	"fmt"
	"strings"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/raster"
)

func init() {
	format.Register(&format.Format{
		Name: "SCT", Description: "Scitex HandShake", Single: true, Decode: decode,
		Detect: func(start []byte) bool { return len(start) >= 2 && strings.EqualFold(string(start[:2]), continuous) },
	})
}

const (
	continuous = "CT"          // The type of the images that the reader knows.
	otherTypes = "LW BM PG TX" // The other types of a file.
	inks       = 0x0f          // The mask of the separations for a printer with four inks.
	epsilon    = 1e-12         // The smallest size.
)

// corrupt returns the error for a file with incorrect data.
func corrupt(text string) error { return fmt.Errorf("%s: %w", text, format.ErrCorrupt) }

// decode reads the image. It is the function [format.Format.Decode].
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	s.Next(80) // The name of the file.
	kind := strings.ToUpper(string(s.Next(2)))
	if kind != continuous {
		if kind != "" && strings.Contains(otherTypes, kind) {
			return nil, fmt.Errorf("the type %s: %w", kind, format.ErrUnsupported)
		}
		return nil, corrupt("the type of the file")
	}
	s.Next(174 + 768)
	unit, _ := s.Byte()
	count, _ := s.Byte()
	mask := s.Big16()
	text := func(n int) string {
		text, _, _ := strings.Cut(string(s.Next(n)), "\x00")
		return text
	}
	high, _ := number.Parse(text(14))
	wide, _ := number.Parse(text(14))
	height, width := number.ParseInteger(text(12)), number.ParseInteger(text(12))
	s.Next(200 + 768)
	separations := int(count)
	switch {
	case s.Short():
		return nil, corrupt("the end of the file is missing")
	case width < 1 || height < 1 || !(wide >= epsilon) || !(high >= epsilon):
		return nil, corrupt("the size of the image")
	case separations < 1 || separations > 4 || mask == inks && separations != 4:
		return nil, corrupt("the number of separations")
	case int64(width) > int64(s.Left()) || int64(width)*int64(height) > int64(s.Left()/separations):
		return nil, corrupt("the end of the file is missing")
	}
	space := raster.SRGB
	if mask == inks {
		space = raster.CMYK
	}
	m, err := o.NewImage(width, height, space)
	if err != nil {
		return nil, err
	}
	m.Depth = 16 // The value of ImageMagick.
	m.Resolution = raster.Resolution{X: float64(width) / wide, Y: float64(height) / high, Unit: raster.PixelsPerInch}
	if unit == 0 { // The size is in millimeters.
		m.Resolution = raster.Resolution{X: m.Resolution.X * 10, Y: m.Resolution.Y * 10, Unit: raster.PixelsPerCentimeter}
	}
	for y := range height {
		row := m.Row(y)
		for i := range separations {
			line := s.Next(width + width%2)
			if line == nil {
				return nil, corrupt("the end of the file is missing")
			}
			separation(row, line[:width], i, space == raster.CMYK)
		}
	}
	return []*raster.Image{m}, nil
}

// separation writes one component of a row.
//
// Parameters:
//   - row: the samples of the row.
//   - line: the bytes of the component.
//   - i: the number of the component.
//   - ink: the image has inks, and the highest value is for no ink.
func separation(row []float32, line []byte, i int, ink bool) {
	n := len(row) / len(line)
	if i >= n {
		return // An image without inks has no fourth component.
	}
	for x, b := range line {
		v := raster.From8(b)
		pixel := row[x*n:][:n]
		if ink {
			pixel[i] = raster.Max - v
			continue
		}
		pixel[i] = v
		if i == 0 { // A file with one component is gray.
			pixel[1], pixel[2] = v, v
		}
	}
}

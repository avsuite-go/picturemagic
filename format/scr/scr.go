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

// Changed: ported to Go from coders/scr.c in ImageMagick 7.1.2-39.

// Package scr reads the screens of the computer ZX Spectrum. A screen has one bit for each pixel, and two colors for each block with 8 by 8
// pixels.
package scr

import (
	"fmt"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/raster"
)

// These are the size of a screen, and the size of a third part of the pixels and of the colors in a file.
const (
	width, height = 256, 192
	stride        = width / 8
	thirdRows     = height / 3
	third         = thirdRows * stride
	blocks        = height / 8 * stride
)

// init registers the name.
func init() {
	format.Register(&format.Format{Name: "SCR", Description: "ZX-Spectrum SCREEN$", Single: true, Decode: decode})
}

// color returns a color of the computer. The bits 0, 1 and 2 are blue, red and green.
//
// Parameters:
//   - number: the number of the color.
//   - bright: tells if the color has full intensity.
func color(number byte, bright bool) [3]float32 {
	level := raster.From8(192)
	if bright {
		level = raster.Max
	}
	return [3]float32{level * float32(number>>1&1), level * float32(number>>2&1), level * float32(number&1)}
}

// decode reads a screen. It is the function [format.Format.Decode].
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	pixels, attributes := s.Next(3*third), s.Next(blocks)
	if pixels == nil || attributes == nil {
		return nil, fmt.Errorf("pixels: %w", format.ErrCorrupt)
	}
	m, err := o.NewImage(width, height, raster.SRGB)
	if err != nil {
		return nil, err
	}
	m.Depth = 8
	for y := range height {
		// In each third part of the screen, the first rows of all blocks come before the second rows.
		block, line := y%thirdRows/8, y%8
		source := pixels[y/thirdRows*third+(line*8+block)*stride:]
		row := m.Row(y)
		for x := range stride {
			attribute := attributes[y/8*stride+x]
			bright := attribute&0x40 != 0
			ink, paper := color(attribute&7, bright), color(attribute>>3&7, bright)
			for bit := range 8 {
				c := &paper
				if source[x]<<bit&0x80 != 0 {
					c = &ink
				}
				copy(row[(x*8+bit)*3:], c[:])
			}
		}
	}
	return []*raster.Image{m}, nil
}

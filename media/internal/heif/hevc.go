// HEIF codec.
// Copyright (c) 2017 Dirk Farin <dirk.farin@gmail.com>
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public License as
// published by the Free Software Foundation, either version 3 of the License, or (at your option) any later version.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the GNU Lesser General Public License for more details.
//
// You should have received a copy of the GNU Lesser General Public License along with this file. If not, see
// <http://www.gnu.org/licenses/>.

// Changed: ported to Go from encoder_kvazaar.cc and hevc_boxes.cc in libheif 1.23.7.

package heif

import (
	"bytes"

	"github.com/avsuite-go/picturemagic/media/internal/kvazaar"
)

// HEVC writes pictures with HEVC. The encoder uses 8 bits. It writes a gray picture, or a picture that has color differences with
// half of the width and the height.
type HEVC struct {
	Quality  int  // The quality from 0 to 100.
	Lossless bool // The decoder gives the same planes. A conversion from RGB before the coding is not without loss.
}

// encode codes a picture. It is the function of [Encoder].
func (e HEVC) encode(p *Picture, known bool) (*coded, error) {
	const largest = 1<<16 - 8
	if p.Width > largest || p.Height > largest {
		return nil, tooLarge("the picture")
	}
	planes := make([]kvazaar.Plane, len(p.Color))
	for i, plane := range p.Color {
		planes[i] = kvazaar.Plane{Samples: make([]uint8, len(plane.Pix)), Stride: plane.Width}
		for k, v := range plane.Pix {
			planes[i].Samples[k] = uint8(v)
		}
	}
	s := kvazaar.Settings{Quantizer: ((100-e.Quality)*51 + 50) / 100, Lossless: e.Lossless, FullRange: p.meaning.Full,
		Primaries: unknownColorValue, Transfer: unknownColorValue, Matrix: unknownColorValue}
	if known {
		s.Primaries, s.Transfer, s.Matrix = uint8(p.meaning.Primaries), uint8(p.meaning.Transfer), uint8(p.meaning.Matrix)
	}
	return newHEVC(kvazaar.Encode(planes, p.Width, p.Height, s), p), nil
}

// newHEVC divides the result of an encoder into the start information and the data.
//
// Parameters:
//   - data: the units, with the codes for their starts.
//   - p: the picture.
func newHEVC(data []byte, p *Picture) *coded {
	const video, sequence, parameters = 32, 33, 34 // The types of the units with the start information.
	c := &coded{kind: "hvc1", alpha: alphaNames[1], brand: "heic", width: (p.Width + 7) &^ 7, height: (p.Height + 7) &^ 7, planes: len(p.Color)}
	var units [3][]byte
	for _, unit := range bytes.Split(data, []byte{0, 0, 1})[1:] {
		switch kind := unit[0] >> 1; kind {
		case video, sequence, parameters:
			units[kind-video] = unit
		default:
			c.data = append(c.data, Join(len(unit), unit)...)
		}
	}
	chroma := byte(1)
	if len(p.Color) == 1 {
		chroma, c.brand = 0, "heix"
	}
	const start, size = 3, 12 // The position and the size of the profile in the unit for the sequence.
	profile := bytes.ReplaceAll(units[1], []byte{0, 0, 3}, []byte{0, 0})[start:][:size]
	config := Join(byte(1), profile, uint16(0xf000), byte(0xfc), 0xfc|chroma, byte(0xf8), byte(0xf8), uint16(0), byte(1<<3|3), byte(len(units)))
	for i, unit := range units {
		config = append(config, Join(byte(1<<6|(video+i)), uint16(1), uint16(len(unit)), unit)...)
	}
	c.config = Box("hvcC", config)
	return c
}

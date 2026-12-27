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

// Changed: ported to Go from encoder_rav1e.cc and avif_boxes.cc in libheif 1.23.7.

package heif

import (
	"github.com/avsuite-go/picturemagic/media/internal/rav1e"
)

// AV1 writes pictures with AV1. The samples can have 8, 10 or 12 bits. The encoder cannot write a gray picture
// without colors. It adds neutral color planes to an alpha plane.
type AV1 struct {
	Quality int // The quality from 0 to 100.
	Speed   int // The speed from 0 to 10.
}

// encode codes a picture. It is the function of [Encoder].
func (e AV1) encode(p *Picture, _ bool) (*coded, error) {
	const tiles = 4 // The largest number of columns and rows of tiles.
	meaning := p.meaning.orUsual()
	if len(p.Color) == 1 && meaning.Matrix == matrixRGB {
		meaning.Matrix = matrixRec601 // The matrix for RGB needs planes with all samples.
	}
	s := rav1e.Settings{Quantizer: ((100-e.Quality)*255 + 50) / 100, Speed: e.Speed, Depth: p.Color[0].Bits, TileColumns: tiles, TileRows: tiles,
		FullRange: meaning.Full, Sampling: rav1e.Sampling420,
		Color: &rav1e.Color{Primaries: uint8(meaning.Primaries), Transfer: uint8(meaning.Transfer), Matrix: uint8(meaning.Matrix)}}
	position := byte(0) // The position of the color differences is not known.
	if p.model == ycbcr && p.shiftY == 0 {
		s.Sampling, position = rav1e.Sampling422, 2
		if p.shiftX == 0 {
			s.Sampling = rav1e.Sampling444
		}
	}
	picture := rav1e.Picture{Width: p.Width, Height: p.Height}
	for i, plane := range p.Color {
		picture.Planes[i], picture.Strides[i] = plane.Pix, plane.Width
	}
	if len(p.Color) == 1 {
		neutral := newPlane((p.Width+1)/2, 1, s.Depth)
		for x := range neutral.Pix {
			neutral.Pix[x] = 1 << (s.Depth - 1)
		}
		picture.Planes[1], picture.Planes[2] = neutral.Pix, neutral.Pix // With the distance 0, all rows are the same.
	}
	data, err := rav1e.Encode(&picture, s)
	if err != nil {
		return nil, err
	}
	return &coded{kind: "av01", alpha: alphaNames[2], brand: "avif", width: p.Width, height: p.Height, planes: 3, data: data,
		config: newAV1Config(data, s, position)}, nil
}

// newAV1Config returns the box with the start information.
//
// Parameters:
//   - data: the result of the encoder.
//   - s: the settings of the encoder.
//   - position: the number for the position of the color differences.
func newAV1Config(data []byte, s rav1e.Settings, position byte) []byte {
	const (
		headerStart = 4 // The sequence header comes after the delimiter and the start of its own unit.
		version     = 0x81
		deep        = 1 << 6
		twelveBits  = 1 << 5
		halfColumns = 1 << 3
		halfRows    = 1 << 2
	)
	profile, level := data[headerStart]>>5, data[headerStart]&7<<2|data[headerStart+1]>>6
	flags := position
	if s.Depth > 8 {
		flags |= deep
	}
	if s.Depth == 12 {
		flags |= twelveBits
	}
	if s.Sampling != rav1e.Sampling444 {
		flags |= halfColumns
	}
	if s.Sampling == rav1e.Sampling420 {
		flags |= halfRows
	}
	return Box("av1C", byte(version), profile<<5|level, flags, byte(0))
}

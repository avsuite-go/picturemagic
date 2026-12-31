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

// Changed: ported to Go from coders/wbinfo.c in ImageMagick 7.1.2-39.

// Package wbinfo reads the icons of the Amiga Workbench, which have the extension ".info". The name is WBINFO.
//
// A file can have pictures of four generations: classic pictures with bit planes, NewIcons in lines of text, GlowIcons in chunks, and
// compressed ARGB pictures in chunks. The reader gives all of them in this sequence. Many icons are cut after the first pictures.
// Thus the reader ignores damage after a complete picture.
package wbinfo

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/raster"
)

// These are the limits for an icon.
const (
	maxSide     = 1024
	maxPictures = 8
	maxLines    = 4096
	maxChunks   = 64 << 20 // The largest number of bytes after the header.
)

// headerSize is the size of the header.
const headerSize = 78

// big is the order of the bytes in a file.
var big = binary.BigEndian

// These are the colors of the desktop for the classic pictures.
var (
	oldDesktop = colors(85, 170, 255, 255, 255, 255, 0, 0, 0, 255, 136, 0)
	newDesktop = colors(149, 149, 149, 0, 0, 0, 255, 255, 255, 59, 103, 162, 123, 123, 123, 175, 175, 175, 170, 144, 124, 255, 169, 151)
)

// init registers the name.
func init() {
	format.Register(&format.Format{Name: "WBINFO", Module: "WBINFO", Description: "Amiga Workbench Icon", MIME: "image/x-amiga-icon", Detect: hasMark,
		Decode: decode, Single: true})
}

// hasMark tells if a file starts with the mark of an icon.
func hasMark(start []byte) bool { return bytes.HasPrefix(start, []byte{0xe3, 0x10}) }

// colors makes a palette from the bytes for red, green and blue.
func colors(data ...byte) []raster.Color {
	list := make([]raster.Color, len(data)/3)
	for i := range list {
		list[i] = raster.Color{Red: raster.From8(data[3*i]), Green: raster.From8(data[3*i+1]), Blue: raster.From8(data[3*i+2]), Alpha: raster.Max}
	}
	return list
}

// reader has the state for a file.
type reader struct {
	*format.Source
	*format.DecodeOptions
	images []*raster.Image
}

// decode reads all pictures. It is the function [format.Format.Decode].
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	r := &reader{Source: s, DecodeOptions: o}
	header := s.Next(headerSize)
	if header == nil || !hasMark(header) {
		return nil, fmt.Errorf("header: %w", format.ErrCorrupt)
	}
	err := r.parts(header)
	if len(r.images) > 0 && !errors.Is(err, format.ErrLimit) {
		return r.images, nil
	}
	if err == nil {
		err = fmt.Errorf("no pictures: %w", format.ErrCorrupt)
	}
	return nil, err
}

// parts reads all parts after the header.
func (r *reader) parts(header []byte) error {
	has := func(position int) bool { return big.Uint32(header[position:]) != 0 }
	const picture, selected, version, tool, lines, drawer, window = 22, 26, 44, 50, 54, 66, 70
	isNew := header[version+3] != 0
	if has(drawer) && r.Next(56) == nil {
		return fmt.Errorf("drawer: %w", format.ErrCorrupt)
	}
	for _, position := range []int{picture, selected} {
		if has(position) {
			if err := r.classic(isNew); err != nil {
				return err
			}
		}
	}
	if has(tool) {
		if _, err := r.text(); err != nil {
			return err
		}
	}
	if has(lines) {
		if err := r.newIcons(); err != nil {
			return err
		}
	}
	if has(window) {
		if _, err := r.text(); err != nil {
			return err
		}
	}
	if has(drawer) && isNew && r.Next(6) == nil {
		return fmt.Errorf("drawer: %w", format.ErrCorrupt)
	}
	return r.chunks(r.Next(r.Left()))
}

// text reads a text and its length.
func (r *reader) text() ([]byte, error) {
	length := r.Big32()
	if r.Short() || int64(length) > int64(r.Left()) {
		return nil, fmt.Errorf("text: %w", format.ErrCorrupt)
	}
	return r.Next(int(length)), nil
}

// add adds a picture with the numbers of colors.
//
// Parameters:
//   - width, height: the size.
//   - pixels: the numbers of the colors. The color 0 replaces missing numbers.
//   - palette: the colors. A number after the last color is black.
//   - transparent: the number of the transparent color, or -1.
func (r *reader) add(width, height int, pixels []byte, palette []raster.Color, transparent int) error {
	m, err := r.NewImage(width, height, raster.SRGB, raster.Alpha)
	if err != nil {
		return err
	}
	m.Depth = 8
	var table [256]raster.Color
	for i := copy(table[:], palette); i < len(table); i++ {
		table[i].Alpha = raster.Max
	}
	if transparent >= 0 {
		table[transparent].Alpha = 0
	}
	for i := range width * height {
		c := &table[0]
		if i < len(pixels) {
			c = &table[pixels[i]]
		}
		copy(m.Pix[4*i:], []float32{c.Red, c.Green, c.Blue, c.Alpha})
	}
	r.images = append(r.images, m)
	return nil
}

// classic reads a picture with bit planes.
//
// Parameters:
//   - isNew: the picture has the colors of the desktop 2.0.
func (r *reader) classic(isNew bool) error {
	invalid := fmt.Errorf("classic picture: %w", format.ErrCorrupt)
	header := r.Next(20) // The first four bytes are a position, which is always zero in correct files.
	if header == nil {
		return invalid
	}
	width, height, depth := int(big.Uint16(header[4:])), int(big.Uint16(header[6:])), int(big.Uint16(header[8:]))
	used, set := header[14], header[15] // The planes in the file, and the planes with only ones.
	stride := (width + 15) / 16 * 2
	if min(width, height, depth) == 0 || max(width, height) > maxSide || depth > 8 {
		return invalid
	}
	planes := r.Next(stride * height * depth)
	if planes == nil {
		return invalid
	}
	pixels := make([]byte, width*height)
	for plane := range depth {
		switch bit := byte(1) << plane; {
		case used&bit != 0:
			for y := range height {
				row := planes[y*stride:]
				for x := range width {
					pixels[y*width+x] |= row[x/8] >> (7 - x%8) & 1 << plane
				}
			}
			planes = planes[stride*height:]
		case set&bit != 0:
			for i := range pixels {
				pixels[i] |= bit
			}
		}
	}
	palette := oldDesktop
	if isNew {
		palette = newDesktop
	}
	return r.add(width, height, pixels, palette, 0)
}

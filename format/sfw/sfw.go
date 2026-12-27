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

// Changed: ported to Go from coders/sfw.c in ImageMagick 7.1.2-39.

// Package sfw reads the photos of the company Seattle FilmWorks.
//
// A file is a JPEG file with different markers, without the usual Huffman tables, and with the top of the image at the bottom.
package sfw

import (
	"bytes"
	"fmt"
	"slices"
	"strings"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/jpeg" // For the image.
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

func init() {
	format.Register(&format.Format{
		Name: "SFW", Description: "Seattle Film Works", Single: true, Decode: decode,
		Detect: func(start []byte) bool { return hasPrefix(start, "SFW94") },
	})
}

const (
	shortest   = 141  // The lowest number of bytes in a file.
	headerSize = 140  // The lowest number of bytes after the first marker.
	startScan  = 0xda // The marker before the pixels.
)

// markers changes the second byte of a marker to the byte for JPEG.
var markers = map[byte]byte{0xc8: 0xd8, 0xd0: 0xe0, 0xcb: 0xdb, 0xa0: 0xc0, 0xa4: 0xc4, 0xca: startScan, 0xc9: 0xd9}

// corrupt returns the error for a file with incorrect data.
func corrupt(text string) error { return fmt.Errorf("%s: %w", text, format.ErrCorrupt) }

// hasPrefix tells if a file starts with a text. The function ignores the case of the letters.
func hasPrefix(data []byte, prefix string) bool {
	return len(data) >= len(prefix) && strings.EqualFold(string(data[:len(prefix)]), prefix)
}

// translate changes a marker.
//
// Parameters:
//   - data: starts with the marker.
func translate(data []byte) {
	if b, found := markers[data[1]]; found {
		data[1] = b
	}
}

// decode reads the image. It is the function [format.Format.Decode].
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	data := slices.Clone(s.Next(s.Left()))
	if len(data) < shortest || !hasPrefix(data, "SFW") {
		return nil, corrupt("the header")
	}
	file, err := convert(data)
	if err != nil {
		return nil, err
	}
	images, err := format.Find("JPEG").Decode(format.NewSource(file), o)
	if err != nil {
		return nil, err
	}
	m, err := transform.Flip(images[0])
	if err != nil {
		return nil, err
	}
	return []*raster.Image{m}, nil
}

// convert makes a JPEG file.
//
// Parameters:
//   - data: the file. The function changes it.
func convert(data []byte) ([]byte, error) {
	end := len(data) - 1 // ImageMagick does not examine the last byte.
	start := bytes.Index(data[:end-1], []byte{0xff, 0xc8, 0xff, 0xd0})
	if start < 0 || start+headerSize > len(data) {
		return nil, corrupt("the start of the image")
	}
	data = data[start:]
	end -= start
	translate(data)
	translate(data[2:])
	copy(data[6:], "JFIF\x00\x01\x00")
	next := func(position int) int { return position + int(data[position+2])<<8 + int(data[position+3]) + 2 }
	scan := next(2)
	for ; ; scan = next(scan) {
		if scan+4 > end {
			return nil, corrupt("the start of the pixels")
		}
		translate(data[scan:])
		if data[scan+1] == startScan {
			break
		}
	}
	last := bytes.Index(data[scan-1:end-1], []byte{0xff, 0xc9})
	if last < 0 {
		return nil, corrupt("the end of the pixels")
	}
	last += scan - 1
	translate(data[last:])
	return slices.Concat(data[:scan], huffmanTables, data[scan:last+2]), nil
}

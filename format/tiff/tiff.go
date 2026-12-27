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

// Changed: ported to Go from coders/tiff.c in ImageMagick 7.1.2-39.

// Package tiff reads and writes the Tagged Image File Format, and raw data of CCITT Group 4.
//
// A file has one or more directories. A directory describes one image with tags, such as the width and the compression. The pixels
// are in strips or in tiles, and each of them has its own compressed data.
package tiff

import (
	"strings"

	"github.com/avsuite-go/picturemagic/format"
)

// init registers the names. The names of the TIFF files have the same reader.
func init() {
	const mime = "image/tiff"
	for _, f := range []*format.Format{
		{Name: "PTIF", Description: "Pyramid encoded TIFF"},
		{Name: "TIF", Description: "Tagged Image File Format"},
		{Name: "TIFF", Description: "Tagged Image File Format", Detect: detect},
		{Name: "TIFF64", Description: "Tagged Image File Format (64-bit)"},
	} {
		f.Module, f.MIME, f.Decode, f.Encode = "TIFF", mime, decode, encode
		format.Register(f)
	}
	format.Register(&format.Format{
		Name: "GROUP4", Module: "TIFF", Description: "Raw CCITT Group4", MIME: mime, Single: true, Decode: decodeGroup4, Encode: encodeGroup4,
	})
}

// detect tells if a file is a TIFF file. It is the function [format.Format.Detect].
//
// Parameters:
//   - start: the start of the file.
func detect(start []byte) bool {
	for _, magic := range []string{"MM\x00\x2a", "II\x2a\x00", "MM\x00\x2b\x00\x08\x00\x00", "II\x2b\x00\x08\x00\x00\x00"} {
		if strings.HasPrefix(string(start[:min(len(start), 8)]), magic) {
			return true
		}
	}
	return false
}

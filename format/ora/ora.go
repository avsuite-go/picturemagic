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

// Changed: ported to Go from coders/ora.c in ImageMagick 7.1.2-39.

// Package ora reads the files of the format OpenRaster. A file is a ZIP archive with many layers, and with a PNG file that shows all
// layers together. The reader uses only this picture.
package ora

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/raster"
)

// merged is the name of the picture with all layers.
const merged = "mergedimage.png"

// maxSize is the largest size of this picture in bytes, after the decompression.
const maxSize = 1 << 30

// init registers the name.
func init() {
	format.Register(&format.Format{Name: "ORA", Description: "OpenRaster format", MIME: "image/openraster", Decode: decode})
}

// decode reads the picture with all layers. It is the function [format.Format.Decode].
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	data := s.Next(s.Left())
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", format.ErrCorrupt, err)
	}
	file, err := archive.Open(merged)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", format.ErrCorrupt, err)
	}
	defer file.Close()
	picture, err := io.ReadAll(io.LimitReader(file, maxSize+1))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", format.ErrCorrupt, err)
	}
	if len(picture) > maxSize {
		return nil, format.ErrLimit
	}
	return format.Decode(picture, "PNG", o)
}

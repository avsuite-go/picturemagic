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

package tiff

import (
	"fmt"
	"io"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/tiff/internal/codec"
	"github.com/avsuite-go/picturemagic/format/tiff/internal/ifd"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/raster"
)

// decodeGroup4 reads the raw data of CCITT Group 4. The data do not tell the size of the image, thus the setting "size" is
// necessary. It is the function [format.Format.Decode] of GROUP4.
func decodeGroup4(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	text, _ := o.Defines.Get("size")
	var size geometry.Rect
	geometry.Absolute(text, &size)
	if size.Width <= 0 || size.Height <= 0 {
		return nil, fmt.Errorf("the size of the image is necessary: %w", format.ErrUnsupported)
	}
	data := s.Next(s.Left())
	if len(data) == 0 {
		return nil, corrupt("the pixels")
	}
	// Make a complete TIFF file from the data, as the C program does.
	d := &ifd.Directory{}
	file := ifd.NewWriter(false, false)
	for _, t := range []struct {
		id    uint16
		value uint64
	}{
		{tagWidth, uint64(size.Width)}, {tagHeight, uint64(size.Height)}, {tagRowsPerStrip, uint64(size.Height)},
		{tagPhotometric, blackIsZero}, {tagCompression, uint64(codec.Fax4)},
		{tagStripOffsets, file.Append(data)}, {tagStripByteCounts, uint64(len(data))},
	} {
		file.SetIntegers(d, t.id, ifd.Long, t.value)
	}
	if err := file.Finish(d); err != nil {
		return nil, err
	}
	return decode(format.NewSource(file.Data), o)
}

// encodeGroup4 writes the raw data of CCITT Group 4. It is the function [format.Format.Encode] of GROUP4.
func encodeGroup4(w io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
	if len(images) > 1 {
		return fmt.Errorf("%d images in one file: %w", len(images), format.ErrUnsupported)
	}
	m, err := toBilevel(images[0])
	if err != nil {
		return err
	}
	e := &encoder{EncodeOptions: &format.EncodeOptions{Compression: raster.CompressionGroup4, Defines: o.Defines}}
	if err := e.prepare(m); err != nil {
		return err
	}
	data, err := e.block().Encode(e.pixels(0, 0, 0, e.packer()))
	if err != nil {
		return err
	}
	_, err = w.Write(data)
	return err
}

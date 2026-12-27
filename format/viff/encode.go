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

// Changed: ported to Go from coders/viff.c in ImageMagick 7.1.2-39.

package viff

import (
	"encoding/binary"
	"io"
	"math"
	"math/bits"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/indexed"
	"github.com/avsuite-go/picturemagic/format/internal/rows"
	"github.com/avsuite-go/picturemagic/raster"
)

// encode writes all images. It is the function [format.Format.Encode].
func encode(w io.Writer, images []*raster.Image, _ *format.EncodeOptions) error {
	for _, m := range images {
		if m.Width() > math.MaxUint32 || m.Height() > math.MaxUint32 {
			return format.ErrLimit
		}
		if m.Space != raster.SRGB { // The palette of a gray image is then not available, as in ImageMagick.
			var err error
			if m, err = colors.Convert(m, raster.SRGB, colors.Options{}); err != nil {
				return err
			}
		}
		if err := write(w, m); err != nil {
			return err
		}
	}
	return nil
}

// write writes one image. An image without a palette always has three colors. For an image with a palette, the content depends on
// the colors of the pixels.
//
// Parameters:
//   - w: the file.
//   - m: the image.
func write(w io.Writer, m *raster.Image) error {
	n := numbers{
		Width: uint32(m.Width()), Height: uint32(m.Height()), X: math.MaxUint32, Y: math.MaxUint32,
		PixelWidth: math.Float32bits(1), PixelHeight: math.Float32bits(1), LocationType: locationImplicit, Images: 1,
		Bands: 1, Storage: storageByte, MapEnable: 1,
	}
	var data []byte
	switch {
	case !indexed.Has(m, 256):
		n.Bands, n.Colors = 3, colorsRGB
		if m.Has(raster.Alpha) {
			n.Bands = 4
		}
		data = planes(m, int(n.Bands))
	case !rows.IsGray(m):
		n.MapScheme, n.MapStorage, n.MapRows, n.MapColumns = mapPlanes, storageByte, 3, uint32(len(m.Palette))
		data = colorNumbers(m)
	case len(m.Palette) <= 2:
		n.Storage = storageBit
		data = darkBits(m)
	default:
		data = lights(m)
	}
	const release, version, ieee = 1, 3, 2
	header := append(make([]byte, 0, 1024), mark, 1, release, version, ieee, 0, 0, 0)
	comment, _ := m.Properties.Get("comment")
	header = append(header, make([]byte, commentSize)...)
	copy(header[len(header)-commentSize:len(header)-1], comment)
	header, err := binary.Append(header, binary.BigEndian, &n)
	if err != nil {
		return err
	}
	if _, err := w.Write(append(header, make([]byte, paddingSize)...)); err != nil {
		return err
	}
	_, err = w.Write(data)
	return err
}

// planes returns the bytes of all samples, one component after the other.
//
// Parameters:
//   - m: the image.
//   - count: the number of components.
func planes(m *raster.Image, count int) []byte {
	width, height := m.Width(), m.Height()
	data := make([]byte, count*width*height)
	r, g, b := m.ColorOffsets()
	for i, offset := range []int{r, g, b, m.Offset(raster.Alpha)}[:count] {
		for y := range height {
			rows.WritePlane(data[(i*height+y)*width:], m, y, offset)
		}
	}
	return data
}

// colorNumbers returns the red, green and blue bytes of the palette, and then the color numbers of all pixels.
func colorNumbers(m *raster.Image) []byte {
	width, count := m.Width(), len(m.Palette)
	data := make([]byte, 3*count+width*m.Height())
	for i, c := range m.Palette {
		data[i], data[count+i], data[2*count+i] = raster.To8(c.Red), raster.To8(c.Green), raster.To8(c.Blue)
	}
	for y := range m.Height() {
		indexed.Numbers(data[3*count+y*width:][:width], m, y)
	}
	return data
}

// darkBits returns a bit for each pixel, which is 1 for a dark pixel. The first pixel is in the lowest bit.
func darkBits(m *raster.Image) []byte {
	stride := (m.Width() + 7) / 8
	data := make([]byte, stride*m.Height())
	for y := range m.Height() {
		rows.Bits(data[y*stride:(y+1)*stride], m, y, true)
	}
	for i, v := range data {
		data[i] = bits.Reverse8(v)
	}
	return data
}

// lights returns a byte for each pixel of a gray image. As in ImageMagick, only the samples from 0 to 255 of the range of 16 bits are
// different, and all brighter samples become 255.
func lights(m *raster.Image) []byte {
	data := make([]byte, 0, m.Width()*m.Height())
	r, g, b := m.ColorOffsets()
	for pix, n := m.Pix, len(m.Channels()); len(pix) >= n; pix = pix[n:] {
		data = append(data, toByte(float64(raster.Sample(raster.Luma(pix[r], pix[g], pix[b])))))
	}
	return data
}

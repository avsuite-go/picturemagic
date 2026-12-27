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

// Changed: ported to Go from coders/icon.c in ImageMagick 7.1.2-39.

package ico

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"strings"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/dib"
	"github.com/avsuite-go/picturemagic/format/internal/indexed"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// maxSize is the largest width and height of an image in an icon.
const maxSize = 512

// encode writes all images to one file. It is the function [format.Format.Encode].
//
// The setting "icon:auto-resize" makes an icon with several sizes from the first image. Its value is a list of sizes, such as
// "64,32,16". The setting "icon:png-compression-size" is the smallest size for which the function writes PNG images.
func encode(w io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
	if list, found := o.Defines.Get("icon:auto-resize"); found {
		var err error
		if images, err = resized(images[0], list); err != nil {
			return err
		}
	}
	if len(images) > maxImages {
		return fmt.Errorf("%d images: %w", len(images), format.ErrLimit)
	}
	setting, _ := o.Defines.Get("icon:png-compression-size")
	smallest, _ := number.Parse(setting)
	le := binary.LittleEndian
	head := le.AppendUint16([]byte{0, 0, 1, 0}, uint16(len(images)))
	var body []byte
	for _, m := range images {
		if m.Width() > maxSize || m.Height() > maxSize {
			return format.ErrLimit
		}
		start := len(body)
		count, bits := 0, 32
		var err error
		if usesPNG(m, int(smallest), o) {
			body, err = appendPNG(body, m)
		} else {
			body, count, bits, err = appendBitmap(body, m)
		}
		if err != nil {
			return err
		}
		head = append(head, small(m.Width()), small(m.Height()), byte(count), 0)
		head = le.AppendUint16(head, 1)
		head = le.AppendUint16(head, uint16(bits))
		head = le.AppendUint32(head, uint32(len(body)-start))
		head = le.AppendUint32(head, uint32(directorySize+entrySize*len(images)+start))
	}
	_, err := w.Write(append(head, body...))
	return err
}

// small returns a size for the list of the images. The value 0 is for 256 or more pixels.
func small(size int) byte {
	if size < 256 {
		return byte(size)
	}
	return 0
}

// resized returns square images with different sizes.
//
// Parameters:
//   - m: the image.
//   - list: the sizes, with commas or spaces between them. An empty text selects the usual sizes.
func resized(m *raster.Image, list string) ([]*raster.Image, error) {
	const largestCount = 16
	sizes := []int{256, 192, 128, 96, 64, 48, 40, 32, 24, 16}
	if list != "" {
		sizes = nil
	}
	separators := func(r rune) bool { return r == ',' || strings.ContainsRune(" \t\n\v\f\r", r) }
	for _, text := range strings.FieldsFunc(list, separators) {
		size, used := number.Parse(text)
		if used != len(text) || size < 16 || size > maxSize || size != float64(int(size)) {
			return nil, fmt.Errorf("the size %q of an icon is not possible", text)
		}
		if len(sizes) < largestCount {
			sizes = append(sizes, int(size))
		}
	}
	var images []*raster.Image
	for _, size := range sizes {
		result, err := transform.Resize(m, size, size, transform.FilterOptions{})
		if err != nil {
			return nil, err
		}
		images = append(images, result)
	}
	return images, nil
}

// usesPNG tells if an image becomes a PNG file in the icon.
//
// Parameters:
//   - m: the image.
//   - smallest: the smallest size for PNG from the settings, or 0.
//   - o: the options with the compression.
func usesPNG(m *raster.Image, smallest int, o *format.EncodeOptions) bool {
	if size := min(m.Width(), m.Height()); size <= 256 {
		return smallest != 0 && size >= smallest
	} else if smallest != 0 && size >= smallest {
		return true
	}
	compression := o.Compression
	if compression == raster.CompressionUnknown {
		compression = m.Compression
	}
	return compression == raster.CompressionUnknown || compression == raster.CompressionZip
}

// appendPNG adds an image as a PNG file to the data.
func appendPNG(b []byte, m *raster.Image) ([]byte, error) {
	f, err := png("PNG32")
	if err != nil {
		return nil, err
	}
	var o format.EncodeOptions
	o.Defines.Set("png:include-chunk", "none,gama,tRNS")
	file := bytes.NewBuffer(b)
	if err := format.Encode(file, []*raster.Image{m}, f.Name, &o); err != nil {
		return nil, err
	}
	return file.Bytes(), nil
}

// appendBitmap adds an image as a bitmap with a transparency mask to the data. It also returns the number of colors in the palette
// and the number of bits of a pixel.
func appendBitmap(b []byte, m *raster.Image) (result []byte, count, bits int, err error) {
	if m.Space != raster.SRGB {
		if m, err = colors.Convert(m, raster.SRGB, colors.Options{}); err != nil {
			return nil, 0, 0, err
		}
	}
	bits = 32
	if m.Has(raster.Index) && len(m.Palette) <= 256 {
		switch size := len(m.Palette); {
		case size <= 2:
			bits = 1
		case size <= 16:
			bits = 4
		default:
			bits = 8
		}
		count = 1 << bits
	}
	stride, maskStride := dib.Stride(m.Width(), bits), dib.Stride(m.Width(), 1)
	x, y := dib.PixelsPerMeter(m.Resolution)
	le := binary.LittleEndian
	for _, v := range []int{headerSize, m.Width(), 2 * m.Height()} {
		b = le.AppendUint32(b, uint32(v))
	}
	b = le.AppendUint16(b, 1)
	b = le.AppendUint16(b, uint16(bits))
	for _, v := range []int{0, stride * m.Height(), int(x), int(y), count, count} {
		b = le.AppendUint32(b, uint32(v))
	}
	b = dib.AppendPalette(b, m.Palette, count, 4)
	pixels := len(b)
	b = append(b, make([]byte, (stride+maskStride)*m.Height())...)
	mask := pixels + stride*m.Height()
	numbers := make([]byte, m.Width())
	for i := range m.Height() {
		row, y := b[pixels+i*stride:][:stride], m.Height()-1-i
		if bits == 32 {
			dib.WriteColors(row, m, y, 4)
		} else {
			indexed.Numbers(numbers, m, y)
			dib.Pack(row, numbers, bits)
		}
		dib.WriteMask(b[mask+i*maskStride:][:maskStride], m, y)
	}
	return b, count, bits, nil
}

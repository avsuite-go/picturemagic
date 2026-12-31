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

package wbinfo

import (
	"bytes"
	"fmt"
	"io"

	"github.com/klauspost/compress/zlib"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/raster"
)

// chunkStart is the size of the name and the size of a chunk.
const chunkStart = 8

// chunks finds the form with the new pictures, and reads its chunks.
//
// Parameters:
//   - data: the remaining part of the file.
func (r *reader) chunks(data []byte) error {
	if len(data) <= 16 || len(data) > maxChunks {
		return nil
	}
	for {
		start := bytes.Index(data, []byte("FORM"))
		if start < 0 || len(data) < start+12 {
			return nil
		}
		form := data[start:]
		if size := int(big.Uint32(form[4:])); string(form[8:12]) == "ICON" && size <= len(form)-chunkStart {
			return r.form(form[12:max(size+chunkStart, 12)])
		}
		data = form[1:]
	}
}

// form reads the chunks with the new pictures.
func (r *reader) form(data []byte) error {
	width, height, count := 0, 0, 0
	var palette []raster.Color
	for len(data) >= chunkStart {
		name, size := string(data[:4]), int(big.Uint32(data[4:]))
		if data = data[chunkStart:]; size == 0 || size > len(data) {
			break
		}
		chunk := data[:size]
		data = data[min(size+size%2, len(data)):]
		if name == "FACE" && size >= 4 {
			width, height = int(chunk[0])+1, int(chunk[1])+1
		}
		if name != "IMAG" && name != "ARGB" {
			continue
		}
		if count++; count > maxPictures || len(r.images) >= maxPictures {
			break
		}
		if size < 10 || width == 0 {
			continue
		}
		var err error
		if name == "IMAG" {
			palette, err = r.glowIcon(chunk, width, height, palette)
		} else {
			err = r.argb(chunk[10:], width, height)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// glowIcon reads a picture with a palette. It returns the palette, which can also be for the next picture.
//
// Parameters:
//   - chunk: the header, the pixels and the palette.
//   - width, height: the size.
//   - palette: the palette of the picture before.
func (r *reader) glowIcon(chunk []byte, width, height int, palette []raster.Color) ([]raster.Color, error) {
	const hasTransparent, hasPalette = 1, 2
	flags, depth := chunk[2], int(chunk[5])
	size, paletteSize := int(big.Uint16(chunk[6:]))+1, int(big.Uint16(chunk[8:]))+1
	data := chunk[10:]
	if depth == 0 || depth > 8 || size > len(data) {
		return nil, fmt.Errorf("picture: %w", format.ErrCorrupt)
	}
	pixels, err := unpack(data[:size], chunk[3], depth, width*height)
	if err != nil {
		return nil, err
	}
	if data = data[size:]; flags&hasPalette != 0 && paletteSize <= len(data) {
		list, err := unpack(data[:paletteSize], chunk[4], 8, (int(chunk[1])+1)*3)
		if err != nil {
			return nil, err
		}
		palette = colors(list...)
	}
	transparent := -1
	if flags&hasTransparent != 0 {
		transparent = int(chunk[0])
	}
	return palette, r.add(width, height, pixels, palette, transparent)
}

// unpack returns values that can be compressed. The start of each run has always 8 bits, but a value has less bits.
//
// Parameters:
//   - data: the bytes from the file.
//   - method: the value 1 selects compression.
//   - depth: the number of bits of a compressed value.
//   - count: the number of values.
func unpack(data []byte, method byte, depth, count int) ([]byte, error) {
	if method != 1 {
		return data[:min(count, len(data))], nil
	}
	result := make([]byte, 0, count)
	bits := bitReader{data: data, size: 8 * len(data)}
	for len(result) < count {
		if !bits.has(8) {
			return nil, fmt.Errorf("compressed values: %w", format.ErrCorrupt)
		}
		control := int(bits.next(8))
		switch {
		case control < 128:
			for range min(control+1, count-len(result)) {
				if !bits.has(depth) {
					return nil, fmt.Errorf("compressed values: %w", format.ErrCorrupt)
				}
				result = append(result, bits.next(depth))
			}
		case control > 128:
			if !bits.has(depth) {
				return nil, fmt.Errorf("compressed values: %w", format.ErrCorrupt)
			}
			value := bits.next(depth)
			for range min(257-control, count-len(result)) {
				result = append(result, value)
			}
		}
	}
	return result, nil
}

// argb reads a compressed picture with colors and alpha. It ignores a damaged picture.
//
// Parameters:
//   - data: the compressed samples.
//   - width, height: the size.
func (r *reader) argb(data []byte, width, height int) error {
	z, err := zlib.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	defer z.Close()
	size := width * height * 4
	samples, err := io.ReadAll(io.LimitReader(z, int64(size)+1))
	if err != nil || len(samples) > size {
		return nil
	}
	m, err := r.NewImage(width, height, raster.SRGB, raster.Alpha)
	if err != nil {
		return err
	}
	m.Depth = 8
	for i := 0; i+4 <= len(samples); i += 4 { // The missing pixels are transparent.
		m.Pix[i], m.Pix[i+1] = raster.From8(samples[i+1]), raster.From8(samples[i+2])
		m.Pix[i+2], m.Pix[i+3] = raster.From8(samples[i+3]), raster.From8(samples[i])
	}
	r.images = append(r.images, m)
	return nil
}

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

// Changed: ported to Go from coders/ase.c in ImageMagick 7.1.2-39.

package ase

import (
	"bytes"
	"io"
	"math"
	"slices"

	"github.com/klauspost/compress/zlib"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/indexed"
	"github.com/avsuite-go/picturemagic/format/internal/rows"
	"github.com/avsuite-go/picturemagic/raster"
)

// chunk returns a chunk with its header.
//
// Parameters:
//   - kind: the type.
//   - parts: the contents.
func chunk(kind uint16, parts ...[]byte) []byte {
	data := bytes.Join(parts, nil)
	return append(little.AppendUint16(little.AppendUint32(nil, uint32(chunkSize+len(data))), kind), data...)
}

// numbers returns numbers with 16 bits as bytes.
func numbers(list ...int) (b []byte) {
	for _, v := range list {
		b = little.AppendUint16(b, uint16(v))
	}
	return b
}

// sharePalette tells if all images have the same palette with not more than 256 colors.
func sharePalette(images []*raster.Image) bool {
	for _, m := range images {
		if !indexed.Has(m, 256) || !slices.Equal(m.Palette, images[0].Palette) {
			return false
		}
	}
	return true
}

// delay returns the time of an image in milliseconds.
func delay(m *raster.Image) int {
	ticks := m.Animation.Ticks
	if ticks <= 0 {
		ticks = 100
	}
	return int(min(float64(m.Animation.Delay)*milliseconds/float64(ticks)+0.5, math.MaxUint16))
}

// encode writes each image as a frame with one layer. It is the function [format.Format.Encode].
func encode(w io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
	first := images[0]
	if max(first.Width(), first.Height(), len(images)) > math.MaxUint16 || first.Width()*first.Height() > math.MaxUint32/4-64 {
		return format.ErrLimit
	}
	isIndexed := sharePalette(images)
	depth, colors, transparent, flags := colorDepth, 0, 0, visibleLayer
	start := [][]byte{nil} // The chunk for the layer, and the chunk for the palette.
	if isIndexed {
		depth, colors = indexedDepth, len(first.Palette)
		transparent = slices.IndexFunc(first.Palette, func(c raster.Color) bool { return c.Alpha == 0 })
		if transparent < 0 { // All colors are opaque, and also the color 0.
			transparent, flags = 0, visibleLayer|backgroundLayer
		}
		data := numbers(colors, 0, 0, 0, colors-1, 0, 0, 0, 0, 0)
		for _, c := range first.Palette {
			data = append(data, 0, 0, raster.To8(c.Red), raster.To8(c.Green), raster.To8(c.Blue), raster.To8(c.Alpha))
		}
		start = append(start, chunk(paletteChunk, data))
	}
	start[0] = chunk(layerChunk, numbers(flags, 0, 0, 0, 0, 0), []byte{255, 0, 0, 0}, numbers(0))

	file := slices.Concat(numbers(0, 0, fileMark, len(images), first.Width(), first.Height(), depth, 1, 0, delay(first), 0, 0, 0, 0, transparent, 0, colors),
		[]byte{1, 1})
	file = append(file, make([]byte, headerSize-len(file))...)
	for _, m := range images {
		picture, err := encodeCel(m, min(m.Width(), first.Width()), min(m.Height(), first.Height()), isIndexed, o.Compression == raster.CompressionNone)
		if err != nil {
			return err
		}
		chunks := append(start, picture)
		start = nil
		size := frameSize
		for _, c := range chunks {
			size += len(c)
		}
		file = little.AppendUint32(file, uint32(size))
		file = append(file, numbers(frameMark, len(chunks), delay(m), 0, len(chunks), 0)...)
		file = append(file, bytes.Join(chunks, nil)...)
	}
	if len(file) > math.MaxUint32 {
		return format.ErrLimit
	}
	little.PutUint32(file, uint32(len(file)))
	_, err := w.Write(file)
	return err
}

// encodeCel returns the chunk with the pixels of an image.
//
// Parameters:
//   - m: the image.
//   - width, height: the part of the image that is in the sprite.
//   - isIndexed: write the numbers of the colors.
//   - isRaw: do not compress the pixels.
func encodeCel(m *raster.Image, width, height int, isIndexed, isRaw bool) ([]byte, error) {
	var pixels []byte
	if isIndexed {
		line := make([]byte, m.Width())
		pixels = make([]byte, 0, width*height)
		for y := range height {
			indexed.Numbers(line, m, y)
			pixels = append(pixels, line[:width]...)
		}
	} else {
		m, err := rows.Color(m)
		if err != nil {
			return nil, err
		}
		if m, err = m.Arrange(raster.SRGB, raster.Alpha); err != nil {
			return nil, err
		}
		pixels = make([]byte, 0, width*height*4)
		for y := range height {
			for _, v := range m.Row(y)[:width*4] {
				pixels = append(pixels, raster.To8(v))
			}
		}
	}
	kind := rawCel
	if !isRaw {
		kind = compressedCel
		var buffer bytes.Buffer
		z, err := zlib.NewWriterLevel(&buffer, zlib.BestCompression)
		if err != nil {
			return nil, err
		}
		if _, err := z.Write(pixels); err != nil {
			return nil, err
		}
		if err := z.Close(); err != nil {
			return nil, err
		}
		pixels = buffer.Bytes()
	}
	return chunk(celChunk, numbers(0, 0, 0), []byte{255}, numbers(kind, 0), make([]byte, 5), numbers(width, height), pixels), nil
}

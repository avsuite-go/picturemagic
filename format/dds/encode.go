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

// Changed: ported to Go from coders/dds.c in ImageMagick 7.1.2-39.

package dds

import (
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"strings"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// writer has the settings for the method.
type writer struct {
	code        uint32 // The method, or 0 for pixels without compression.
	cluster     bool   // Use the slow method.
	alphaWeight bool   // The opaque pixels are more important.
}

// encode writes the first image. It is the function [format.Format.Encode].
func encode(out io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
	m, err := toSRGB(images[0])
	if err != nil {
		return err
	}
	w := newWriter(m, o)
	copies, fromList := countCopies(images, o)
	var data []byte
	if format.Enabled(&o.Defines, "dds:raw") {
		copies = 0
	} else if data, err = w.header(m, copies); err != nil {
		return err
	}
	data = append(data, w.pixels(m)...)
	source, fast := m, format.Enabled(&o.Defines, "dds:fast-mipmaps")
	for i, width, height := 1, m.Width(), m.Height(); i <= copies; i++ {
		width, height = half(width), half(height)
		var smaller *raster.Image
		if fromList {
			if smaller, err = toSRGB(images[i]); err == nil && (smaller.Width() != width || smaller.Height() != height) {
				err = fmt.Errorf("the image %d must have %d×%d pixels: %w", i, width, height, raster.ErrSize)
			}
		} else if smaller, err = transform.Resize(source, width, height, transform.FilterOptions{Filter: transform.FilterTriangle}); fast {
			source = smaller
		}
		if err != nil {
			return err
		}
		data = append(data, w.pixels(smaller)...)
	}
	_, err = out.Write(data)
	return err
}

// toSRGB returns an image with the space SRGB. It returns the same image if no change is necessary.
func toSRGB(m *raster.Image) (*raster.Image, error) {
	if m.Space.IsSRGBCompatible() {
		return m, nil
	}
	return colors.Convert(m, raster.SRGB, colors.Options{})
}

// newWriter selects the method.
//
// Parameters:
//   - m: the image.
//   - o: the options of the user.
func newWriter(m *raster.Image, o *format.EncodeOptions) *writer {
	w := &writer{code: codeDXT1}
	if m.Has(raster.Alpha) {
		w.code = codeDXT5
	}
	compress := true
	if o.Name == "DXT1" || o.Compression == raster.CompressionDXT1 {
		w.code = codeDXT1
	} else if o.Compression == raster.CompressionNone {
		compress = false
	}
	text, _ := o.Defines.Get("dds:compression")
	switch strings.ToLower(text) {
	case "dxt1":
		w.code = codeDXT1
	case "dxt5":
		w.code = codeDXT5
	case "none":
		compress = false
	}
	if !compress {
		w.code = 0
		return w
	}
	w.cluster = format.Enabled(&o.Defines, "dds:cluster-fit")
	w.alphaWeight = w.cluster && w.code != codeDXT1 && format.Enabled(&o.Defines, "dds:weight-by-alpha")
	return w
}

// countCopies returns the number of smaller copies for the file. The second result tells that they are the subsequent images.
func countCopies(images []*raster.Image, o *format.EncodeOptions) (copies int, fromList bool) {
	text, found := o.Defines.Get("dds:mipmaps")
	if len(text) >= 8 && strings.EqualFold(text[:8], "fromlist") {
		return len(images) - 1, true
	}
	width, height := images[0].Width(), images[0].Height()
	if width&(width-1) != 0 || height&(height-1) != 0 {
		return 0, false // Only sizes that are a power of 2 have smaller copies.
	}
	limit := math.MaxInt
	if found {
		if v, _ := number.Parse(text); v >= 0 && v < math.MaxInt32 {
			limit = int(v)
		}
	}
	for width, height := width, height; (width > 1 || height > 1) && copies < limit; copies++ {
		width, height = half(width), half(height)
	}
	return copies, false
}

// header returns the start of the file.
//
// Parameters:
//   - m: the image.
//   - copies: the number of smaller copies.
func (w *writer) header(m *raster.Image, copies int) ([]byte, error) {
	h := header{Size: headerSize, Flags: necessary | hasPitch, Height: uint32(m.Height()), Width: uint32(m.Width()), Mipmaps: uint32(copies + 1),
		PixelSize: pixelFormatSize, Caps: capsTexture}
	copy(h.Software[:], "PICTUREMAGIC")
	switch {
	case w.code != 0:
		h.Flags ^= hasPitch | hasLinearSize
		h.PixelFlags, h.FourCC = pixelCode, w.code
		h.Pitch = uint32((m.Width() + 3) / 4 * ((m.Height() + 3) / 4) * w.blockSize())
	case m.Has(raster.Alpha):
		h.PixelFlags, h.Bits, h.Pitch = pixelRGB|pixelHasAlpha, 32, uint32(4*m.Width())
		h.Masks = masks{Red: 0xff0000, Green: 0xff00, Blue: 0xff, Alpha: 0xff000000}
	default:
		h.PixelFlags, h.Bits, h.Pitch = pixelRGB, 24, uint32(3*m.Width())
		h.Masks = masks{Red: 0xff0000, Green: 0xff00, Blue: 0xff}
	}
	if copies > 0 {
		h.Flags |= hasMipmaps
		h.Caps |= capsMipmap | capsComplex
	}
	return binary.Append([]byte("DDS "), order, &h)
}

// blockSize returns the number of bytes for a block.
func (w *writer) blockSize() int {
	if w.code == codeDXT5 {
		return bc3.bytes
	}
	return bc1.bytes
}

// pixels returns the data of an image.
func (w *writer) pixels(m *raster.Image) []byte {
	if w.code == 0 {
		return plain(m)
	}
	columns, rows, size := (m.Width()+3)/4, (m.Height()+3)/4, w.blockSize()
	data := make([]byte, columns*rows*size)
	parallel.Tasks(rows, func(row int) {
		for column := range columns {
			w.block(data[(row*columns+column)*size:][:size], m, 4*column, 4*row)
		}
	})
	return data
}

// plain returns the pixels of an image without compression.
func plain(m *raster.Image) []byte {
	red, green, blue := m.ColorOffsets()
	alpha, step := m.Offset(raster.Alpha), len(m.Channels())
	data := make([]byte, 0, 4*m.Width()*m.Height())
	for y := range m.Height() {
		for row := m.Row(y); len(row) > 0; row = row[step:] {
			data = append(data, raster.To8(row[blue]), raster.To8(row[green]), raster.To8(row[red]))
			if alpha >= 0 {
				data = append(data, raster.To8(row[alpha]))
			}
		}
	}
	return data
}

// block writes one block.
//
// Parameters:
//   - out: receives the data.
//   - m: the image.
//   - left, top: the position of the block. It can be partially outside of the image.
func (w *writer) block(out []byte, m *raster.Image, left, top int) {
	red, green, blue := m.ColorOffsets()
	alpha, step := m.Offset(raster.Alpha), len(m.Channels())
	var c cluster
	var alphas [16]int
	for i := range alphas {
		alphas[i], c.position[i] = -1, -1
	}
	for y := range min(4, m.Height()-top) {
		row := m.Row(top + y)[left*step:]
		for x := range min(4, m.Width()-left) {
			p, a := row[x*step:][:step], uint8(255)
			if w.code == codeDXT5 && alpha >= 0 {
				a = raster.To8(p[alpha])
			}
			alphas[4*y+x] = int(a)
			weight := float32(1)
			if w.alphaWeight {
				weight = float32(int(a)+1) / 256
			}
			c.add(4*y+x, vector{unit(p[red]), unit(p[green]), unit(p[blue]), weight})
		}
	}
	for i := range c.count {
		c.points[i].weight = float32(math.Sqrt(float64(c.points[i].weight)))
	}
	if w.code == codeDXT5 {
		writeAlphas(out, &alphas)
		out = out[8:]
	}
	switch {
	case c.count == 1:
		c.single(out)
	case w.cluster:
		c.slow(out)
	default:
		c.quick(out)
	}
}

// unit returns a sample with 8 bits as a number from 0 to 1.
func unit(v float32) float32 { return float32(raster.To8(v)) / 255 }

// writeAlphas writes the alpha values of a block. It uses six steps, or four steps together with the values 0 and 255.
//
// Parameters:
//   - out: receives 8 bytes.
//   - alphas: the values, or -1 outside of the image.
func writeAlphas(out []byte, alphas *[16]int) {
	low4, high4, low6, high6 := 255, 0, 255, 0
	for _, a := range alphas {
		if a < 0 {
			continue
		}
		low6, high6 = min(low6, a), max(high6, a)
		if a != 0 {
			low4 = min(low4, a)
		}
		if a != 255 {
			high4 = max(high4, a)
		}
	}
	low4, high4 = widen(low4, high4, 5)
	low6, high6 = widen(low6, high6, 7)
	numbers, loss := nearest(low4, high4, 5, alphas)
	if other, less := nearest(low6, high6, 7, alphas); less < loss {
		// The order of the two values selects the method, thus the numbers change.
		low4, high4 = high6, low6
		for i, n := range other {
			if n < 2 {
				numbers[i] = n ^ 1
			} else {
				numbers[i] = 9 - n
			}
		}
	}
	value := uint64(low4) | uint64(high4)<<8
	for i, n := range numbers {
		value |= uint64(n) << (16 + 3*i)
	}
	order.PutUint64(out, value)
}

// widen makes sure that a range has a sufficient size.
//
// Parameters:
//   - low, high: the range.
//   - steps: the smallest difference.
func widen(low, high, steps int) (int, int) {
	low = min(low, high)
	if high-low < steps {
		high = min(low+steps, 255)
	}
	if high-low < steps {
		low = max(high-steps, 0)
	}
	return low, high
}

// nearest returns the numbers of the values that are nearest to the alpha values, and the sum of the squares of the differences.
//
// Parameters:
//   - low, high: the ends of the range.
//   - steps: the number of steps in the range.
//   - alphas: the alpha values, or -1 outside of the image.
func nearest(low, high, steps int, alphas *[16]int) (numbers [16]uint8, loss int) {
	values := [8]int{0: low, 1: high, 7: 255}
	for i := 1; i < steps; i++ {
		values[i+1] = ((steps-i)*low + i*high) / steps
	}
	for i, a := range alphas {
		if a < 0 {
			continue
		}
		least := math.MaxInt
		for n, v := range values {
			if square := (a - v) * (a - v); square < least {
				least, numbers[i] = square, uint8(n)
			}
		}
		loss += least
	}
	return numbers, loss
}

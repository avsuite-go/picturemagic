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

// Changed: ported to Go from coders/jpeg.c in ImageMagick 7.1.2-39.

package jpeg

import (
	"bytes"
	"fmt"
	"math"
	"strconv"
	"strings"

	codec "github.com/avsuite-go/imagelibs/jpeg"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
)

const (
	minFile  = 107  // The size of the smallest file that ImageMagick accepts.
	maxScans = 1023 // The highest number of scans. A small file with more scans can use much time.
	block    = 256  // The number of rows that the package converts at a time.
	epsilon  = 1e-12
)

// decode reads the first picture of a file. It is the function [format.Format.Decode].
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	data := s.Next(s.Left())
	if len(data) < minFile {
		return nil, fmt.Errorf("the file has only %d bytes: %w", len(data), format.ErrCorrupt)
	}
	m, _, err := decodeOne(data, o)
	if err != nil {
		return nil, err
	}
	return []*raster.Image{m}, nil
}

// decodeAll reads all pictures of an MPO file. It is the function [format.Format.Decode].
func decodeAll(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	data := s.Next(s.Left())
	images, err := decode(format.NewSource(data), o)
	if err != nil {
		return nil, err
	}
	if _, found := images[0].Profiles.Get("mpf"); !found {
		return images, nil
	}
	// The first picture gives the positions of the others, but ImageMagick looks for the start of a picture.
	start := []byte("\xff\xd8\xff")
	position := codec.NewDecoder(data)
	if _, err := position.ReadHeader(); err != nil {
		return nil, corrupt(err)
	}
	for rest := data[position.Offset():]; ; {
		i := bytes.Index(rest, start)
		if i < 0 || i+len(start) >= len(rest) {
			return images, nil
		}
		if rest = rest[i:]; rest[len(start)]&^1 != markerAPP0 {
			rest = rest[2:]
			continue
		}
		m, size, err := decodeOne(rest, o)
		if err != nil {
			return nil, err
		}
		images = append(images, m)
		rest = rest[size:]
	}
}

// decodeOne reads one picture. The second result is the size of its header.
//
// Parameters:
//   - data: the file, from the start of the picture.
//   - o: the options.
func decodeOne(data []byte, o *format.DecodeOptions) (*raster.Image, int, error) {
	d := codec.NewDecoder(data)
	h, err := d.ReadHeader()
	if err != nil {
		return nil, 0, corrupt(err)
	}
	size, before := d.Offset(), len(h.Markers)
	options := readOptions(h, o)
	fax := h.ColorSpace == codec.ColorYCbCr && isFax(h.Markers)
	if fax {
		options.ColorSpace = codec.ColorYCbCr
	}
	out, err := d.Start(options)
	if err != nil {
		return nil, 0, corrupt(err)
	}
	if out.Components == 1 && out.Palette == nil { // ImageMagick uses a palette with all shades of gray.
		palette := make([]uint16, raster.DepthMax(out.Precision)+1)
		for i := range palette {
			palette[i] = uint16(i)
		}
		gray := *out
		out, gray.Palette = &gray, [][]uint16{palette}
	}
	m, err := newImage(out, o)
	if err != nil {
		return nil, 0, err
	}
	if fax {
		m.Space = raster.Lab
	}
	skip, _ := o.Defines.Get("profile:skip")
	metadata := collector{
		m: m, skipICC: format.IsMember("icc", skip), skipAPP: format.IsMember("app", skip), skipIPTC: format.IsMember("iptc", skip),
	}
	describe(m, h, out)
	metadata.setMetadata(h.Markers[:before])
	if err := readPixels(m, d, out); err != nil {
		return nil, 0, corrupt(err)
	}
	// All pixels are there, thus an error after them has no effect.
	_ = d.Finish()
	metadata.late = true
	metadata.setMetadata(h.Markers[before:])
	return m, size, nil
}

// isFax tells if a file is a color fax. Its samples are Lab, and not YCbCr.
func isFax(markers []codec.Marker) bool {
	for _, marker := range markers {
		if marker.Code == markerAPP0+indexPhotoshop {
			return hasPrefix(marker.Data, photoshopName+"G3FAX")
		}
	}
	return false
}

// readOptions returns the options for the library.
//
// Parameters:
//   - h: the header of the file.
//   - o: the options of the caller.
func readOptions(h *codec.Header, o *format.DecodeOptions) codec.DecodeOptions {
	defines := &o.Defines
	options := codec.DecodeOptions{MaxScans: maxScans, DCT: transform(defines, codec.DCTSlow)}
	if name, _ := defines.Get("colorspace"); h.ColorSpace == codec.ColorYCbCr {
		switch space, _ := raster.ParseColorspace(name); space {
		case raster.YCbCr, raster.Rec601YCbCr, raster.Rec709YCbCr:
			options.ColorSpace = codec.ColorYCbCr
		}
	}
	if text, found := defines.Get("jpeg:size"); found && options.ColorSpace != codec.ColorYCbCr {
		options.ScaleNum, options.ScaleDenom = scale(h, text), 8
	}
	if text, found := defines.Get("jpeg:colors"); found {
		count, _ := number.Parse(text)
		options.Palette = &codec.PaletteOptions{Colors: int(min(max(1, count), math.MaxInt16))}
	}
	if _, found := defines.Get("jpeg:block-smoothing"); found {
		options.NoBlockSmoothing = !format.Enabled(defines, "jpeg:block-smoothing")
	}
	if _, found := defines.Get("jpeg:fancy-upsampling"); found {
		options.PlainUpsampling = !format.Enabled(defines, "jpeg:fancy-upsampling")
	}
	return options
}

// scale returns the smallest scale from 1/8 to 16/8 that makes a picture as large as a size. The result is the first number.
//
// Parameters:
//   - h: the header of the file.
//   - text: the size, such as "200x100".
func scale(h *codec.Header, text string) int {
	size, flags := geometry.Parse(text)
	if !flags.Has(geometry.HasHeight) {
		size.Sigma = size.Rho
	}
	factor := 1.0
	if size.Rho > 0 {
		factor = float64(h.Width) / size.Rho
	}
	if size.Sigma > 0 {
		factor = min(factor, float64(h.Height)/size.Sigma)
	}
	return int(max(1, math.Ceil(min(8/factor, 16)-epsilon)))
}

// newImage makes the image for the pixels.
//
// Parameters:
//   - out: the format of the pixels that the library gives.
//   - o: the options.
func newImage(out *codec.OutputFormat, o *format.DecodeOptions) (*raster.Image, error) {
	space := raster.SRGB
	switch out.ColorSpace {
	case codec.ColorGray:
		space = raster.GRAY
	case codec.ColorYCbCr:
		space = raster.YCbCr
	case codec.ColorCMYK:
		space = raster.CMYK
	default:
		if out.Components != 3 && out.Components != 1 {
			return nil, fmt.Errorf("%d components: %w", out.Components, format.ErrUnsupported)
		}
	}
	var more []raster.Channel
	if out.Palette != nil && space != raster.CMYK { // A palette has no black channel.
		more = append(more, raster.Index)
	}
	return o.NewImage(out.Width, out.Height, space, more...)
}

// describe sets the metadata that the header gives.
//
// Parameters:
//   - m: the image.
//   - h: the header of the file.
//   - out: the format of the pixels.
func describe(m *raster.Image, h *codec.Header, out *codec.OutputFormat) {
	m.Depth, m.Compression, m.Interlace = h.Precision, raster.CompressionJPEG, raster.InterlaceNone
	if h.Progressive {
		m.Interlace = raster.InterlaceJPEG
	}
	if m.Space == raster.GRAY {
		m.Type, m.Intent = raster.Grayscale, raster.IntentUnknown
	}
	m.Quality = estimateQuality(h)
	if h.HasJFIF {
		m.Resolution = resolution(h.Density)
	}
	factors := make([]string, len(h.Components))
	for i, c := range h.Components {
		factors[i] = fmt.Sprintf("%dx%d", c.H, c.V)
	}
	m.Properties.Set(propertySampling, strings.Join(factors, ","))
	m.Properties.Set(propertyColors, strconv.Itoa(colorNumbers[out.ColorSpace]))
	if h.Arithmetic {
		m.Properties.Set(arithmeticCoding, "true")
	}
}

// resolution changes a pixel density to a resolution. Some usual proportions of a pixel are not a resolution.
func resolution(d codec.Density) raster.Resolution {
	r := raster.Resolution{X: float64(d.X), Y: float64(d.Y)}
	switch d.Unit {
	case 0:
		switch [2]uint16{d.X, d.Y} {
		case [2]uint16{1, 1}, [2]uint16{3, 2}, [2]uint16{4, 3}, [2]uint16{16, 9}, [2]uint16{16, 10}:
			r = raster.Resolution{}
		}
	case 1:
		r.Unit = raster.PixelsPerInch
	case 2:
		r.Unit = raster.PixelsPerCentimeter
	}
	return r
}

// sample is the type of a sample in the library.
type sample interface{ uint8 | uint16 }

// readPixels reads all rows.
//
// Parameters:
//   - m: the image.
//   - d: the decoder.
//   - out: the format of the pixels.
func readPixels(m *raster.Image, d *codec.Decoder, out *codec.OutputFormat) error {
	if out.Precision > 8 {
		return readRows(m, d.ReadRows16, out)
	}
	return readRows(m, d.ReadRows, out)
}

// readRows reads all rows and changes the samples.
//
// Parameters:
//   - m: the image.
//   - read: reads the next rows.
//   - out: the format of the pixels.
func readRows[S sample](m *raster.Image, read func(dst []S, stride, rows int) (int, error), out *codec.OutputFormat) error {
	convert := converter[S](m, out)
	stride := m.Width() * out.Components
	if out.Palette != nil {
		stride = m.Width()
	}
	rows := make([]S, stride*min(block, m.Height()))
	for y := 0; y < m.Height(); y += block {
		n := min(block, m.Height()-y)
		if _, err := read(rows, stride, n); err != nil {
			return err
		}
		parallel.Rows(n, func(from, to int) {
			for i := from; i < to; i++ {
				convert(m.Row(y+i), rows[i*stride:][:stride])
			}
		})
	}
	return nil
}

// converter returns the function that changes one row of samples.
//
// Parameters:
//   - m: the image. The function also sets its palette.
//   - out: the format of the pixels.
func converter[S sample](m *raster.Image, out *codec.OutputFormat) func(dst []float32, src []S) {
	if out.Palette != nil {
		return paletteConverter[S](m, out)
	}
	table := newTable(out)
	if len(table) == 256 && out.Precision == 8 {
		fixed := (*[256]float32)(table)
		return func(dst []float32, src []S) {
			dst = dst[:len(src)]
			for i, v := range src {
				dst[i] = fixed[uint8(v)]
			}
		}
	}
	return func(dst []float32, src []S) {
		for i, v := range src {
			dst[i] = table[min(int(v), len(table)-1)]
		}
	}
}

// newTable returns the sample of the image for each number of the library.
func newTable(out *codec.OutputFormat) []float32 {
	limit := raster.DepthMax(out.Precision)
	table := make([]float32, limit+1)
	for i := range table {
		switch {
		case out.ColorSpace == codec.ColorGray || out.Components == 1:
			// ImageMagick uses a palette with all shades of gray, and rounds in a different way.
			table[i] = float32(float64(i) * (raster.Max / float64(limit)))
		case out.Precision == 8:
			table[i] = raster.From8(uint8(i))
		default:
			table[i] = raster.FromRange(uint64(i), limit)
		}
		if out.ColorSpace == codec.ColorCMYK { // The files of Adobe have the inverse values.
			table[i] = float32(raster.Max - float64(table[i]))
		}
	}
	return table
}

// paletteConverter returns the function that changes one row of color numbers. It also sets the palette of the image.
//
// Parameters:
//   - m: the image.
//   - out: the format of the pixels, with a palette.
func paletteConverter[S sample](m *raster.Image, out *codec.OutputFormat) func(dst []float32, src []S) {
	table := newTable(out)
	palette := make([]raster.Color, len(out.Palette[0]))
	for i := range palette {
		var v [4]float32
		for j, values := range out.Palette {
			v[j] = table[values[i]]
		}
		if len(out.Palette) == 1 {
			v[1], v[2] = v[0], v[0]
		}
		palette[i] = raster.Color{Red: v[0], Green: v[1], Blue: v[2], Black: v[3], Alpha: raster.Max}
	}
	n := len(m.Channels())
	r, g, b := m.ColorOffsets()
	black, index := m.Offset(raster.Black), m.Offset(raster.Index)
	if index >= 0 {
		m.Palette = palette
	}
	return func(dst []float32, src []S) {
		for i, v := range src {
			number := min(int(v), len(palette)-1)
			c, p := &palette[number], dst[i*n:][:n]
			p[r], p[g], p[b] = c.Red, c.Green, c.Blue
			if black >= 0 {
				p[black] = c.Black
			}
			if index >= 0 {
				p[index] = float32(number)
			}
		}
	}
}

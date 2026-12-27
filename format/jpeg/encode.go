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
	"cmp"
	"io"
	"math"
	"strings"

	codec "github.com/avsuite-go/imagelibs/jpeg"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
)

const (
	usualQuality = 92
	maxSize      = 65500 // The largest width and height that the library permits.
)

// encode writes each image as one picture. It is the function [format.Format.Encode].
func encode(w io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
	for _, m := range images {
		e, err := newEncoder(m, o)
		if err != nil {
			return err
		}
		quality := cmp.Or(o.Quality, m.Quality)
		if text, found := o.Defines.Get("jpeg:extent"); found {
			if quality, err = e.search(number.ParseSize(text)); err != nil {
				return err
			}
		}
		if err := e.write(w, quality); err != nil {
			return err
		}
	}
	return nil
}

// encoder writes one image.
type encoder struct {
	m        *raster.Image
	o        *format.EncodeOptions
	color    codec.ColorSpace // The color space of the samples for the library.
	tables   [4]*codec.QuantTable
	numbers  []int // The number of the quantization table of each component, or nil for the usual numbers.
	restart  int
	sampling [][2]int // The sampling factors from the options or from the image, or nil.
}

// newEncoder changes the color space of the image if this is necessary, and reads the settings that do not depend on the quality.
//
// Parameters:
//   - m: the image. It does not change.
//   - o: the options.
func newEncoder(m *raster.Image, o *format.EncodeOptions) (*encoder, error) {
	if m.Width() > maxSize || m.Height() > maxSize {
		return nil, format.ErrLimit
	}
	e := &encoder{m: m, o: o, color: codec.ColorRGB}
	kind, _ := o.Defines.Get("type")
	full := strings.EqualFold(kind, raster.TrueColor.String())
	switch m.Space {
	case raster.CMYK:
		e.color = codec.ColorCMYK
	case raster.YCbCr, raster.Rec601YCbCr, raster.Rec709YCbCr:
		e.color = codec.ColorYCbCr
	default:
		if !m.Space.IsSRGBCompatible() {
			var err error
			if e.m, err = colors.Convert(m, raster.SRGB, colors.Options{}); err != nil {
				return nil, err
			}
		}
		if !full && (m.Space.IsGray() || e.m.GrayType().IsGray()) {
			e.color = codec.ColorGray
		}
	}
	if text, found := o.Defines.Get("jpeg:restart-interval"); found {
		if n, _ := number.Parse(text); n >= 0 && n <= math.MaxUint16 {
			e.restart = int(n)
		}
	}
	e.setSampling()
	return e, e.setTables()
}

// components returns the number of samples of a pixel for the library.
func (e *encoder) components() int {
	switch e.color {
	case codec.ColorGray:
		return 1
	case codec.ColorCMYK:
		return 4
	default:
		return 3
	}
}

// setSampling reads the sampling factors. Those of the image are only correct for the same color space.
func (e *encoder) setSampling() {
	defines, properties := &e.o.Defines, &e.m.Properties
	// first returns the setting, or the property of the image if there is no setting.
	first := func(name string) (string, bool) {
		if text, found := defines.Get(name); found {
			return text, true
		}
		return properties.Get(name)
	}
	same := true
	if text, found := first(propertyColors); found {
		n, _ := number.Parse(text)
		same = int(n) == colorNumbers[e.color]
	}
	text, found := "", false
	if same {
		text, found = first(propertySampling)
	}
	if setting, set := defines.Get("sampling-factor"); set {
		text, found = setting, true
	}
	if !found {
		return
	}
	e.sampling = make([][2]int, e.components())
	parts := strings.Split(text, ",")
	for i := range e.sampling {
		factor := geometry.Values{Rho: 1, Sigma: 1}
		if i < len(parts) {
			var flags geometry.Flags
			if factor, flags = geometry.Parse(parts[i]); !flags.Has(geometry.HasHeight) {
				factor.Sigma = factor.Rho
			}
		}
		e.sampling[i] = [2]int{int(factor.Rho), int(factor.Sigma)}
	}
}

// progressive tells if the file becomes clear step by step.
func (e *encoder) progressive() bool {
	return e.o.Name == "PJPEG" || e.o.Interlace != raster.InterlaceUnknown && e.o.Interlace != raster.InterlaceNone
}

// options returns the options for the library.
//
// Parameters:
//   - quality: the quality of the image, or 0 for the usual quality. For a file without loss, it selects the method.
func (e *encoder) options(quality int) codec.EncodeOptions {
	defines, m := &e.o.Defines, e.m
	arithmetic := format.Enabled(defines, arithmeticCoding)
	options := codec.EncodeOptions{
		Width: m.Width(), Height: m.Height(), Components: e.components(), Precision: 8, InputColor: e.color,
		Progressive: e.progressive(), Arithmetic: arithmetic, Optimize: !arithmetic, RestartInterval: e.restart, TableNumbers: e.numbers,
	}
	if _, found := defines.Get("jpeg:optimize-coding"); found && !arithmetic {
		options.Optimize = format.Enabled(defines, "jpeg:optimize-coding")
	}
	wanted := e.o.Compression == raster.CompressionLosslessJPEG
	e.setPrecision(&options, wanted && quality >= 100)
	level := usualQuality
	if !wanted && quality <= 100 {
		level = cmp.Or(quality, usualQuality)
	} else if quality >= 100 && !options.Progressive { // The list of the progressive scans replaces the lossless method.
		options.Lossless = &codec.LosslessOptions{Predictor: quality / 100, PointTransform: quality % 20}
		return options
	}
	usual := codec.DCTSlow
	if level <= 90 {
		usual = codec.DCTFast
	}
	options.Quality, options.DCT = level, transform(defines, usual)
	if text, found := defines.Get("quality"); found {
		if v, flags := geometry.Parse(text); flags.Has(geometry.HasWidth) && flags.Has(geometry.HasHeight) {
			options.Quality, options.ChromaQuality = limited(v.Rho), limited(v.Sigma)
		}
	}
	for i, table := range e.tables {
		if table != nil {
			options.QuantTables[i] = codec.ScaledQuantTable(table, level, true)
		}
	}
	if options.Sampling = e.sampling; e.sampling == nil && level >= 90 {
		options.Sampling = make([][2]int, options.Components)
		for i := range options.Sampling {
			options.Sampling[i] = [2]int{1, 1}
		}
	}
	if e.color == codec.ColorCMYK {
		options.ColorSpace = codec.ColorYCCK
	}
	if d, found := density(m.Resolution); found {
		options.Density, options.ForceJFIF = d, true
	}
	return options
}

// limited returns the quality for one table as an integer from 1 to 100.
func limited(v float64) int { return int(max(1, min(v+0.5, 100))) }

// setPrecision selects the number of bits of a sample. The usual number is 8.
//
// Parameters:
//   - options: the options that get the number.
//   - lossless: the file has no loss.
func (e *encoder) setPrecision(options *codec.EncodeOptions, lossless bool) {
	depth := e.m.Depth
	switch {
	case !format.Enabled(&e.o.Defines, "jpeg:high-bit-depth"):
	case lossless && e.o.Quality >= 100:
		options.Precision = max(2, min(depth, 16))
	case lossless && depth > 12:
		options.Precision = 16
	case depth > 8:
		options.Precision = 12
	}
}

// density changes a resolution to a pixel density. The second result is false if the file cannot contain it.
func density(r raster.Resolution) (codec.Density, bool) {
	possible := func(v float64) bool { return v >= 0.5 && v < math.MaxInt16 }
	if !possible(r.X) || !possible(r.Y) {
		return codec.Density{}, false
	}
	d := codec.Density{X: uint16(r.X + 0.5), Y: uint16(r.Y + 0.5)}
	switch r.Unit {
	case raster.PixelsPerInch:
		d.Unit = 1
	case raster.PixelsPerCentimeter:
		d.Unit = 2
	}
	return d, true
}

// counter counts the bytes that a file has.
type counter int64

// Write is the function of [io.Writer].
func (c *counter) Write(data []byte) (int, error) {
	*c += counter(len(data))
	return len(data), nil
}

// search returns the highest quality whose file is not larger than a size.
//
// Parameters:
//   - extent: the size in bytes.
func (e *encoder) search(extent float64) (int, error) {
	low, high := 2, e.o.Quality
	if high < 2 || high > 100 {
		high = 100
	}
	for low < high {
		middle := low + (high-low+1)/2
		var size counter
		if err := e.write(&size, middle); err != nil {
			return 0, err
		}
		if float64(size) <= extent {
			low = middle
		} else {
			high = middle - 1
		}
	}
	return low, nil
}

// write writes the file.
//
// Parameters:
//   - w: the destination.
//   - quality: the quality of the image, or 0 for the usual quality.
func (e *encoder) write(w io.Writer, quality int) error {
	options := e.options(quality)
	to, err := codec.NewEncoder(w, options)
	if err != nil {
		return err
	}
	if err := writeMetadata(to, e.m); err != nil {
		return err
	}
	if options.Precision > 8 {
		err = writeRows(e, to.WriteRows16, options.Precision)
	} else {
		err = writeRows(e, to.WriteRows, options.Precision)
	}
	if err != nil {
		return err
	}
	return to.Close()
}

// writeRows changes the samples of all rows and writes them.
//
// Parameters:
//   - e: the encoder.
//   - write: writes the next rows.
//   - precision: the number of bits of a sample.
func writeRows[S sample](e *encoder, write func(src []S, stride, rows int) error, precision int) error {
	stride := e.m.Width() * e.components()
	convert := integer[S](precision)
	rows := make([]S, stride*min(block, e.m.Height()))
	for y := 0; y < e.m.Height(); y += block {
		n := min(block, e.m.Height()-y)
		parallel.Rows(n, func(from, to int) {
			for i := from; i < to; i++ {
				pack(rows[i*stride:][:stride], e.m, y+i, e.color, convert)
			}
		})
		if err := write(rows, stride, n); err != nil {
			return err
		}
	}
	return nil
}

// integer returns the function that changes a sample to an integer.
//
// Parameters:
//   - precision: the number of bits of the integer.
func integer[S sample](precision int) func(float32) S {
	switch precision {
	case 8:
		return func(v float32) S { return S(raster.To8(v)) }
	case 16:
		return func(v float32) S { return S(raster.To16(v)) }
	default:
		limit := raster.DepthMax(precision)
		return func(v float32) S { return S(raster.ToRange(v, limit)) }
	}
}

// pack changes the samples of one row.
//
// Parameters:
//   - dst: the integers for the library.
//   - m: the image.
//   - y: the number of the row.
//   - color: the color space for the library.
//   - convert: changes one sample.
func pack[S sample](dst []S, m *raster.Image, y int, color codec.ColorSpace, convert func(float32) S) {
	row, n := m.Row(y), len(m.Channels())
	r, g, b := m.ColorOffsets()
	switch color {
	case codec.ColorGray:
		for i := range dst {
			p := row[i*n:][:n]
			dst[i] = convert(float32(raster.Luma(p[r], p[g], p[b])))
		}
	case codec.ColorCMYK:
		offsets := [4]int{r, g, b, m.Offset(raster.Black)}
		for ; len(dst) >= 4; dst, row = dst[4:], row[n:] {
			for i, offset := range offsets {
				dst[i] = convert(float32(raster.Max - float64(row[offset])))
			}
		}
	default:
		for ; len(dst) >= 3; dst, row = dst[3:], row[n:] {
			dst[0], dst[1], dst[2] = convert(row[r]), convert(row[g]), convert(row[b])
		}
	}
}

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

// Changed: ported to Go from coders/mat.c in ImageMagick 7.1.2-39.

// Package mat reads and writes matrices of MATLAB as images. It reads the files of the levels 4 and 5, and writes the level 5.
//
// A file has the pixels in columns. The result has the same differences from the data as in ImageMagick: the smallest number of a
// matrix with floating-point numbers is black, but the largest number is not white. The colors blue and red show negative and
// positive imaginary parts.
package mat

import (
	"fmt"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/internal/samples"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// init registers the format.
func init() {
	format.Register(&format.Format{Name: "MAT", Description: "MATLAB level 5 image format", Decode: decode, Encode: encode})
}

// corrupt returns the error for a file with incorrect data.
func corrupt(text string) error { return fmt.Errorf("%s: %w", text, format.ErrCorrupt) }

// decode reads all matrices that are images. It is the function [format.Format.Decode].
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	data := s.Next(s.Left())
	if len(data) < textSize {
		return nil, corrupt("the header")
	}
	read := readLevel4
	if string(data[:len(signature)]) == signature {
		read = readLevel5
	}
	images, err := read(data, o)
	if err == nil && len(images) == 0 {
		err = corrupt("the header")
	}
	return images, err
}

// matrix has the pixels of a matrix before the program exchanges its rows and columns.
type matrix struct {
	*raster.Image
	encoding samples.Encoding
	values   []float32 // One row of samples.
}

// newMatrix makes a white image for a matrix.
//
// Parameters:
//   - o: the options.
//   - rows, columns: the size of the matrix. A column of the matrix is a row of the image in the result.
//   - space: the color space.
//   - e: tells how the file stores the numbers.
func newMatrix(o *format.DecodeOptions, rows, columns int, space raster.Colorspace, e samples.Encoding) (*matrix, error) {
	m, err := o.NewImage(rows, columns, space)
	if err != nil {
		return nil, err
	}
	for i := range m.Pix {
		m.Pix[i] = raster.Max
	}
	return &matrix{m, e, make([]float32, rows)}, nil
}

// readPlane copies the samples of one component from a file.
//
// Parameters:
//   - data: the bytes of all rows.
//   - c: the component.
func (m *matrix) readPlane(data []byte, c samples.Component) {
	size, unpack := m.encoding.RowSize(m.Width()), m.encoding.Unpacker()
	for y := range m.Height() {
		unpack(m.values, data[y*size:])
		m.scatter(y, c)
	}
}

// scatter copies the current samples to a row. In an image with three color channels, ImageMagick writes the component
// [samples.Gray] only to the red channel.
//
// Parameters:
//   - y: the number of the row.
//   - c: the component.
func (m *matrix) scatter(y int, c samples.Component) {
	offset := 0
	if c != samples.Gray {
		offset = m.Offset(c.Channel())
	}
	m.encoding.Scatter(m.Row(y)[offset:], m.values, c, m.Width(), len(m.Channels()), 1)
}

// shiftSigned moves samples from numbers with a sign to the middle of the range. If the image is gray, ImageMagick does this three
// times for the same sample.
func (m *matrix) shiftSigned() {
	red, green, blue := m.ColorOffsets()
	m.EachPixel(func(p []float32) {
		for _, i := range [3]int{red, green, blue} {
			p[i] = float32(p[i]+raster.Max/2.0) + 1
		}
	})
}

// addImaginary shows the imaginary parts of one row as colors.
//
// Parameters:
//   - y: the number of the row in the file.
//   - values: the imaginary parts.
//   - low, high: the lowest and the highest imaginary part of the matrix.
//   - single: tells that the numbers have the type float32. ImageMagick uses a different formula for them.
func (m *matrix) addImaginary(y int, values []float64, low, high float64, single bool) {
	if low >= 0 {
		low = -1
	}
	if high <= 0 {
		high = 1
	}
	red, green, blue := m.ColorOffsets()
	row, step := m.Row(m.Height()-1-y), len(m.Channels()) // ImageMagick has these rows in the opposite order.
	for x, v := range values {
		if p := row[x*step : (x+1)*step]; v > 0 {
			tint(p, v/high*(raster.Max-float64(p[red])), red, green, blue, single)
		} else if v < 0 {
			tint(p, v/low*float64(raster.Max-p[blue]), blue, green, red, single)
		}
	}
}

// tint changes the color of a pixel.
//
// Parameters:
//   - p: the pixel.
//   - change: the increase of the higher sample.
//   - up: the offset of the channel that gets a higher sample.
//   - green: the offset of the green channel, which gets a lower sample.
//   - down: the offset of the other channel that gets a lower sample.
//   - single: selects the formula for the type float32.
func tint(p []float32, change float64, up, green, down int, single bool) {
	if change != change {
		change = 0
	}
	if change+float64(p[up]) >= raster.Max {
		p[up] = raster.Max
	} else {
		p[up] += float32(change)
	}
	if single {
		if change /= 2; change < float64(p[green]) {
			p[down] -= float32(change)
			p[green] = p[down]
			return
		}
		p[green], p[down] = 0, 0
		return
	}
	rest := float32(float64(p[green]) - change/2)
	if !(rest > 0) {
		rest = 0
	}
	p[green], p[down] = rest, rest
}

// finish returns the image with rows and columns as in the matrix.
//
// Parameters:
//   - depth: the number of bits of a sample in the file.
func (m *matrix) finish(depth int) (*raster.Image, error) {
	result, err := transform.Transpose(m.Image)
	if err != nil {
		return nil, err
	}
	result.Page = raster.Page{}
	result.Depth = depth
	if depth == 1 {
		result.Type = raster.Bilevel
	} else if result.Space == raster.GRAY {
		result.Type = raster.Grayscale
	}
	return result, nil
}

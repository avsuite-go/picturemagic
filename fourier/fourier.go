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

// Changed: ported to Go from MagickCore/fourier.c in ImageMagick 7.1.2-39. The transform itself is in plan.go. The C program uses
// the library FFTW for it.

// Package fourier has the discrete Fourier transform of an image, and operations on images with complex numbers.
package fourier

import (
	"errors"
	"math"

	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// Normalization tells which of the two transforms divides by the number of pixels.
type Normalization uint8

// These are the values of [Normalization].
const (
	NormalizeForward Normalization = iota
	NormalizeInverse
	NormalizeNone
)

// Options has the settings of a transform.
type Options struct {
	// Cartesian selects the real and the imaginary part for the two images. Usually, they have the magnitude and the phase.
	Cartesian bool
	Normalize Normalization
}

// These are the errors for a pair of images.
var (
	ErrSize = errors.New("the images do not have the same size")
	ErrPair = errors.New("the operation needs two images")
)

// scale is the factor from a sample to the range from 0 to 1.
const scale = 1.0 / raster.Max

// spectrum has the complex numbers of one channel. The input and the result are real, thus only one half of the columns is necessary.
type spectrum struct {
	width, height int
	center        int          // The number of columns of the half.
	values        []complex128 // The rows, which start with the frequency 0.
	rows, columns *plan
}

// newSpectrum makes an empty spectrum.
//
// Parameters:
//   - width, height: the size of the image.
func newSpectrum(width, height int) *spectrum {
	s := &spectrum{width: width, height: height, center: width/2 + 1, rows: newPlan(width)}
	if s.columns = s.rows; width != height {
		s.columns = newPlan(height)
	}
	s.values = make([]complex128, s.center*height)
	return s
}

// row returns the numbers of a row. The caller can change them.
func (s *spectrum) row(y int) []complex128 { return s.values[y*s.center:][:s.center] }

// eachColumn does a transform of each column.
//
// Parameters:
//   - change: the transform.
func (s *spectrum) eachColumn(change func([]complex128)) {
	parallel.Rows(s.center, func(from, to int) {
		// Read all columns of the block together, because the memory is much faster for adjacent numbers.
		block := make([]complex128, (to-from)*s.height)
		for y := range s.height {
			for i, v := range s.row(y)[from:to] {
				block[i*s.height+y] = v
			}
		}
		for i := range to - from {
			change(block[i*s.height:][:s.height])
		}
		for y := range s.height {
			row := s.row(y)[from:to]
			for i := range row {
				row[i] = block[i*s.height+y]
			}
		}
	})
}

// forward calculates the transform of one channel.
//
// Parameters:
//   - m: the image. The pixels outside of it are 0. The size of the spectrum is even.
//   - offset: the position of the channel in a pixel.
//   - factor: the factor for the results.
func (s *spectrum) forward(m *raster.Image, offset int, factor float64) {
	n := len(m.Channels())
	// One transform can do two rows with real numbers: one row is the imaginary part.
	parallel.Rows((s.height+1)/2, func(from, to int) {
		line := make([]complex128, s.width)
		for y := 2 * from; y < min(2*to, s.height); y += 2 {
			clear(line)
			if y < m.Height() {
				for x, i := 0, offset; x < m.Width(); x, i = x+1, i+n {
					line[x] = complex(scale*float64(m.Row(y)[i]), 0)
				}
			}
			if y+1 < m.Height() {
				for x, i := 0, offset; x < m.Width(); x, i = x+1, i+n {
					line[x] += complex(0, scale*float64(m.Row(y + 1)[i]))
				}
			}
			s.rows.transform(line)
			first := s.row(y)
			var second []complex128
			if y+1 < s.height {
				second = s.row(y + 1)
			}
			for x := range first {
				a, b := line[x], conjugate(line[(s.width-x)%s.width])
				first[x] = (a + b) / 2
				if second != nil {
					d := (a - b) / 2
					second[x] = complex(imag(d), -real(d))
				}
			}
		}
	})
	s.eachColumn(s.columns.transform)
	// These numbers are the same as their conjugates. Remove the small errors, because they select the sign of the phase.
	for x := 0; x < s.width; x += s.width / 2 {
		for y := 0; y < s.height; y += s.height / 2 {
			v := &s.row(y)[x]
			*v = complex(real(*v), 0)
		}
	}
	if factor != 1 {
		for i, v := range s.values {
			s.values[i] = complex(factor*real(v), factor*imag(v))
		}
	}
}

// inverse calculates the image from the spectrum. It destroys the numbers.
//
// Parameters:
//   - m: the image that gets the samples.
//   - offset: the position of the channel in a pixel.
//   - factor: the factor for the results.
func (s *spectrum) inverse(m *raster.Image, offset int, factor float64) {
	s.eachColumn(s.columns.inverse)
	n := len(m.Channels())
	parallel.Rows((s.height+1)/2, func(from, to int) {
		line := make([]complex128, s.width)
		for y := 2 * from; y < min(2*to, s.height); y += 2 {
			clear(line)
			s.expand(line, y, 1)
			if y+1 < s.height {
				s.expand(line, y+1, 1i)
			}
			s.rows.inverse(line)
			for x, i := 0, offset; x < s.width; x, i = x+1, i+n {
				m.Row(y)[i] = raster.Sample(raster.Max * (factor * real(line[x])))
				if y+1 < s.height {
					m.Row(y + 1)[i] = raster.Sample(raster.Max * (factor * imag(line[x])))
				}
			}
		}
	})
}

// expand adds a row with all columns. The second half has the conjugate numbers of the first half.
//
// Parameters:
//   - line: the destination.
//   - y: the row.
//   - factor: the factor for the numbers.
func (s *spectrum) expand(line []complex128, y int, factor complex128) {
	for x, v := range s.row(y) {
		if 2*x%s.width == 0 {
			line[x] += complex(real(v), 0) * factor // A real result is not possible with an imaginary part here.
			continue
		}
		line[x] += v * factor
		line[s.width-x] += conjugate(v) * factor
	}
}

// Forward calculates the discrete Fourier transform of an image.
//
// The first result has the magnitudes, or the real parts. The second one has the phases, or the imaginary parts. The frequency 0 is
// in the center. If the width or the height is odd, the results have one more column or row.
//
// Parameters:
//   - m: the image. It does not change.
func Forward(m *raster.Image, o Options) (first, second *raster.Image, err error) {
	if m, err = m.Direct(false, false); err != nil {
		return nil, nil, err
	}
	width, height := m.Width()+m.Width()%2, m.Height()+m.Height()%2
	if first, err = m.NewLike(width, height); err != nil {
		return nil, nil, err
	}
	first.Page, first.Depth = transform.ScalePage(m, width, height), 32
	second = first.Clone()
	factor := 1.0
	if o.Normalize == NormalizeForward {
		factor = 1 / (float64(width) * float64(height))
	}
	s, n := newSpectrum(width, height), len(m.Channels())
	for offset := range m.Channels() {
		s.forward(m, offset, factor)
		parallel.Rows(height, func(from, to int) {
			for y := from; y < to; y++ {
				row := s.row(y)
				mirror := s.row((height - y) % height)
				toY := (y + height/2) % height
				firstRow, secondRow := first.Row(toY), second.Row(toY)
				for x := range width {
					var a, b float64
					if x < s.center {
						a, b = o.parts(row[x])
					} else {
						a, b = o.parts(mirror[width-x])
						b = -b
					}
					if !o.Cartesian {
						b = b/(2*math.Pi) + 0.5
					}
					i := (x+width/2)%width*n + offset
					firstRow[i], secondRow[i] = raster.Sample(raster.Max*a), raster.Sample(raster.Max*b)
				}
			}
		})
	}
	return first, second, nil
}

// parts returns the two numbers for the two images.
func (o Options) parts(v complex128) (first, second float64) {
	if o.Cartesian {
		return real(v), imag(v)
	}
	return math.Hypot(real(v), imag(v)), math.Atan2(imag(v), real(v))
}

// Inverse calculates an image from its discrete Fourier transform.
//
// Parameters:
//   - first, second: the images from [Forward]. They do not change. The result has the metadata of the first image.
func Inverse(first, second *raster.Image, o Options) (*raster.Image, error) {
	if first.Width() != second.Width() || first.Height() != second.Height() {
		return nil, ErrSize
	}
	first, err := first.Direct(false, false)
	if err != nil {
		return nil, err
	}
	width, height := first.Width(), first.Height()
	result, err := first.NewLike(width, height)
	if err != nil {
		return nil, err
	}
	factor := 1.0
	if o.Normalize == NormalizeInverse {
		factor = 1 / (float64(width) * float64(height))
	}
	s, n, step := newSpectrum(width, height), len(first.Channels()), len(second.Channels())
	for offset, c := range first.Channels() {
		other := position(second, first, c)
		parallel.Rows(height, func(from, to int) {
			for y := from; y < to; y++ {
				fromY := (y + height/2) % height
				firstRow, secondRow, row := first.Row(fromY), second.Row(fromY), s.row(y)
				for x := range row {
					fromX := (x + width/2) % width
					a, b := scale*float64(firstRow[fromX*n+offset]), 0.0
					if other >= 0 {
						b = scale * float64(secondRow[fromX*step+other])
					} else if c == raster.Alpha {
						b = 1
					}
					if !o.Cartesian {
						sin, cos := math.Sincos((b - 0.5) * (2 * math.Pi))
						a, b = a*cos, a*sin
					}
					row[x] = complex(a, b)
				}
			}
		})
		s.inverse(result, offset, factor)
	}
	return result, nil
}

// position returns the position in the second image for a channel of the first image, or a negative number.
//
// Parameters:
//   - second, first: the images. A gray image has the same sample for all colors. If only the first image is gray, the C program uses
//     each color, and the result for blue replaces the others.
//   - c: the channel.
func position(second, first *raster.Image, c raster.Channel) int {
	if c >= raster.Black {
		return second.Offset(c)
	}
	if first.Space.IsGray() {
		c = raster.Blue
	}
	return max(second.Offset(c), 0)
}

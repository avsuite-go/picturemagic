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

// Changed: ported to Go from MagickCore/stream.c and MagickCore/quantum-private.h in ImageMagick 7.1.2-39.

// Package stream writes the samples of an image as raw bytes, for programs that do not read image files.
package stream

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
)

// These are the errors for a map of components.
var (
	ErrMap   = errors.New("unrecognized pixel map")
	ErrSpace = errors.New("color separated image required")
)

// Storage is the type of the numbers in the output. The bytes of a number have the order of small computers: the first byte has the low
// bits.
type Storage uint8

// The types. Integers use their full range. For the types with a decimal point, refer to [Options].
const (
	Char     Storage = iota // 8 bits.
	Short                   // 16 bits.
	Long                    // 32 bits.
	LongLong                // 64 bits.
	Float                   // 32 bits, with a decimal point.
	Double                  // 64 bits, with a decimal point.
	Quantum                 // 32 bits, with a decimal point, from 0 to [raster.Max]. The scale has no effect.
)

// storages has the names that ImageMagick uses, the sizes in bytes, and the functions that write one sample.
var storages = [...]struct {
	name string
	size int
	put  func(target []byte, v float64, o *Options)
}{
	Char: {"Char", 1, func(t []byte, v float64, _ *Options) { t[0] = uint8(limited(float64(float32(v)/257), math.MaxUint8)) }},
	Short: {"Short", 2, func(t []byte, v float64, _ *Options) {
		binary.LittleEndian.PutUint16(t, uint16(limited(v, math.MaxUint16)))
	}},
	Long: {"Long", 4, func(t []byte, v float64, _ *Options) {
		binary.LittleEndian.PutUint32(t, uint32(limited(float64(65537*float64(float32(v))), math.MaxUint32)))
	}},
	LongLong: {"LongLong", 8, func(t []byte, v float64, _ *Options) {
		binary.LittleEndian.PutUint64(t, limited(float64(281479271743489*float64(float32(v))), math.MaxUint64))
	}},
	Float: {"Float", 4, func(t []byte, v float64, o *Options) {
		binary.LittleEndian.PutUint32(t, math.Float32bits(float32(o.scaled(v))))
	}},
	Double: {"Double", 8, func(t []byte, v float64, o *Options) { binary.LittleEndian.PutUint64(t, math.Float64bits(o.scaled(v))) }},
	Quantum: {"Quantum", 4, func(t []byte, v float64, _ *Options) {
		binary.LittleEndian.PutUint32(t, math.Float32bits(float32(v)))
	}},
}

// limited returns the nearest integer from 0 to a limit.
//
// Parameters:
//   - v: the number.
//   - limit: the largest result.
func limited(v float64, limit uint64) uint64 {
	switch {
	case !(v > 0):
		return 0
	case v >= float64(limit):
		return limit
	}
	return uint64(v + 0.5)
}

// ParseStorage returns the type with a name. The second result tells if the name is known. The function ignores the case of the letters.
func ParseStorage(text string) (Storage, bool) {
	for i := range storages {
		if strings.EqualFold(storages[i].name, text) {
			return Storage(i), true
		}
	}
	return Char, false
}

// Options are the settings of [Encode].
type Options struct {
	// Map has one letter for each number of a pixel: R, G, B, A for alpha, O for the opposite of alpha, C, M, Y, K, I for the brightness,
	// and P for the number 0. An empty text selects RGB.
	Map     string
	Storage Storage

	// Scale is the number for the largest usual sample with the types [Float] and [Double], and Minimum is the number for 0.
	Scale, Minimum float64
}

// scaled changes the range of a sample.
func (o *Options) scaled(v float64) float64 { return float64(1.0/raster.Max*v*o.Scale) + o.Minimum }

// Encode returns the numbers of an image, row after row.
//
// Parameters:
//   - m: the image.
//   - o: the settings.
func Encode(m *raster.Image, o Options) ([]byte, error) {
	if o.Map == "" {
		o.Map = "RGB"
	}
	parts := make([]func(pixel []float32) float64, len(o.Map))
	for i := range parts {
		var err error
		if parts[i], err = part(m, o.Map[i]); err != nil {
			return nil, fmt.Errorf("%w '%s'", err, o.Map)
		}
	}
	s := storages[o.Storage]
	step, size := len(m.Channels()), s.size*len(parts)
	data := make([]byte, m.Width()*m.Height()*size)
	parallel.Rows(m.Height(), func(y, end int) {
		for ; y < end; y++ {
			row, target := m.Row(y), data[y*m.Width()*size:]
			for x := range m.Width() {
				pixel := row[x*step : (x+1)*step]
				for i, value := range parts {
					s.put(target[(x*len(parts)+i)*s.size:], value(pixel), &o)
				}
			}
		}
	})
	return data, nil
}

// part returns the function that gets one number from a pixel.
//
// Parameters:
//   - m: the image.
//   - letter: the letter from the map.
func part(m *raster.Image, letter byte) (func(pixel []float32) float64, error) {
	at := func(offset int) func([]float32) float64 {
		return func(p []float32) float64 { return float64(p[offset]) }
	}
	red, green, blue := m.ColorOffsets()
	letter &^= 0x20 // This gives a capital letter.
	if strings.IndexByte("CMYK", letter) >= 0 && m.Space != raster.CMYK {
		return nil, ErrSpace
	}
	switch letter {
	case 'R', 'C':
		return at(red), nil
	case 'G', 'M':
		return at(green), nil
	case 'B', 'Y':
		return at(blue), nil
	case 'K':
		return at(m.Offset(raster.Black)), nil
	case 'P':
		return func([]float32) float64 { return 0 }, nil
	case 'I':
		bright := colors.Intensity(m.Intensity, m.Space)
		return func(p []float32) float64 { return bright(float64(p[red]), float64(p[green]), float64(p[blue])) }, nil
	case 'A', 'O':
		alpha := m.Offset(raster.Alpha)
		opaque := letter == 'A'
		return func(p []float32) float64 {
			v := float32(raster.Max)
			if alpha >= 0 {
				v = p[alpha]
			}
			if !opaque {
				v = raster.Max - v
			}
			return float64(v)
		}, nil
	}
	return nil, ErrMap
}

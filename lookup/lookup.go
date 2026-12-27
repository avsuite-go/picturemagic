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

// Changed: ported to Go from ClutImage and HaldClutImage in MagickCore/enhance.c in ImageMagick 7.1.2-39.

// Package lookup replaces the colors of an image with colors from a table. The table is a second image.
package lookup

import (
	"errors"
	"math"
	"sync/atomic"

	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// ErrTable tells that a table does not have a color for a value of the image.
var ErrTable = errors.New("the color table does not have a color for a value")

// Options has the settings for the positions between the pixels of a table and outside of it.
type Options struct {
	Virtual       transform.VirtualPixel
	Interpolation transform.Interpolation
	Channels      raster.Selection // The channels that change.
}

// Clut replaces each sample with a sample of a table. The function finds the position on the line from the top left corner of the
// table to the bottom right corner. The value 0 gives the first pixel, and the maximum value gives the last pixel.
//
// Parameters:
//   - m: the image. It does not change.
//   - table: the image with the new colors. Usually, it has one row or one column.
func Clut(m, table *raster.Image, o Options) (*raster.Image, error) {
	space := m.Space
	if space.IsGray() && !table.Space.IsGray() {
		space = raster.SRGB
	}
	result, err := arrange(m, space, m.Has(raster.Alpha))
	if err != nil {
		return nil, err
	}
	values, err := line(table, o)
	if err != nil {
		return nil, err
	}
	return replace(result, o.Channels, func() func(p, q *transform.Values) bool {
		return func(p, q *transform.Values) bool {
			for c, v := range p {
				q[c] = float64(values[c][index(v)])
			}
			return true
		}
	})
}

// line reads the colors of a table for [Clut]. The first index of the result is the channel, and the second is the value of the sample.
//
// Parameters:
//   - table, o: refer to [Clut].
func line(table *raster.Image, o Options) (*[raster.Alpha + 1][raster.Max + 1]float32, error) {
	sampler, err := transform.NewSampler(table, o.Virtual, o.Interpolation)
	if err != nil {
		return nil, err
	}
	width, height := float64(table.Width()-1), float64(table.Height()-1)
	if o.Interpolation == transform.InterpolateInteger { // This method does not use the next pixel, so each pixel gets the same range.
		width, height = width+1, height+1
	}
	values := new([raster.Alpha + 1][raster.Max + 1]float32)
	for i := range raster.Max + 1 {
		color, ok := sampler.At(float64(i)*width/raster.Max, float64(i)*height/raster.Max)
		if !ok {
			return nil, ErrTable
		}
		for c, v := range color {
			values[c][i] = float32(v)
		}
	}
	return values, nil
}

// index returns the position of a sample in the result of [line].
func index(v float64) int {
	switch {
	case v >= raster.Max:
		return raster.Max
	case v > 0:
		return int(float32(v) + 0.5)
	}
	return 0 // This includes the values that are not a number.
}

// Hald replaces each color with a color from a table with three dimensions. The image "hald:8" is a table that changes nothing. Red
// selects the column in a group of pixels, and green and blue select the group. The result always has an alpha channel.
//
// Parameters:
//   - m: the image. It does not change.
//   - table: the image with the new colors.
func Hald(m, table *raster.Image, o Options) (*raster.Image, error) {
	result, err := arrange(m, table.Space, true)
	if err != nil {
		return nil, err
	}
	if _, err := transform.NewSampler(table, o.Virtual, o.Interpolation); err != nil {
		return nil, err
	}
	level := 2
	for level*level*level < min(table.Width(), table.Height()) {
		level++
	}
	level *= level
	width, step, plane := float64(table.Width()), float64(level), float64(level*level)
	return replace(result, o.Channels, func() func(p, q *transform.Values) bool {
		sampler, _ := transform.NewSampler(table, o.Virtual, o.Interpolation)
		// between mixes the colors at two positions.
		between := func(offset, area float64) (color transform.Values, ok bool) {
			a, first := sampler.At(math.Mod(offset, width), math.Floor(offset/width))
			b, second := sampler.At(math.Mod(offset+step, width), math.Floor((offset+step)/width))
			return mix(&a, &b, area), first && second
		}
		return func(p, q *transform.Values) bool {
			x, y, z := unit*(step-1)*p[raster.Red], unit*(step-1)*p[raster.Green], unit*(step-1)*p[raster.Blue]
			offset := x + float64(step*math.Floor(y)) + float64(plane*math.Floor(z))
			y, z = y-math.Floor(y), z-math.Floor(z)
			if o.Interpolation == transform.InterpolateNearest {
				y, z = math.Floor(y+0.5), math.Floor(z+0.5)
			}
			front, ok := between(offset, y)
			back, also := between(offset+plane, y)
			*q = mix(&front, &back, z)
			return ok && also
		}
	})
}

// unit is the factor from a sample to the range from 0 to 1.
const unit = 1.0 / raster.Max

// mix adds two colors. The alpha values are also weights.
//
// Parameters:
//   - a, b: the colors.
//   - part: the quantity of the second color, from 0 to 1.
func mix(a, b *transform.Values, part float64) (color transform.Values) {
	first, second := unit*((1-part)*a[raster.Alpha]), unit*(part*b[raster.Alpha])
	opacity := first + second
	if !(opacity > 0) {
		opacity = 0
	}
	opacity = min(opacity, 1)
	factor := number.Reciprocal(opacity)
	for c := range raster.Alpha {
		color[c] = factor * (float64(first*a[c]) + float64(second*b[c]))
	}
	color[raster.Alpha] = raster.Max * opacity
	return color
}

// arrange returns a copy of an image without a palette. The samples do not change if the color space changes.
//
// Parameters:
//   - space, alpha: the color space of the copy, and if it has an alpha channel.
func arrange(m *raster.Image, space raster.Colorspace, alpha bool) (*raster.Image, error) {
	if alpha {
		return m.Arrange(space, raster.Alpha)
	}
	return m.Arrange(space)
}

// replace changes all pixels of an image.
//
// Parameters:
//   - channels: the channels that change.
//   - start: the function returns the calculation of a color q from a color p. Each goroutine calls it once. The calculation returns
//     false if it is not possible.
func replace(m *raster.Image, channels raster.Selection, start func() func(p, q *transform.Values) bool) (*raster.Image, error) {
	n := len(m.Channels())
	offsets, to := m.Offsets(channels), m.Channels()
	r, g, b := m.ColorOffsets()
	from := [5]int{r, g, b, m.Offset(raster.Black), m.Offset(raster.Alpha)}
	if r == b { // In a gray image, blue is the result, and the C program does not use the selection for it.
		to = append([]raster.Channel{raster.Blue}, to[1:]...)
		if !channels.Has(raster.Red) {
			offsets = append([]int{0}, offsets...)
		}
	}
	var failed atomic.Bool
	parallel.Rows(m.Height(), func(y, end int) {
		work := start()
		p, q := transform.Values{raster.Alpha: raster.Max}, transform.Values{}
		for ; y < end; y++ {
			for row := m.Row(y); len(row) >= n; row = row[n:] {
				for c, i := range from {
					if i >= 0 {
						p[c] = float64(row[i])
					}
				}
				if !work(&p, &q) {
					failed.Store(true)
					return
				}
				for _, i := range offsets {
					row[i] = float32(q[to[i]])
				}
			}
		}
	})
	if failed.Load() {
		return nil, ErrTable
	}
	return m, nil
}

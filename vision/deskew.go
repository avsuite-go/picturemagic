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

// Changed: ported to Go from DeskewImage in MagickCore/shear.c in ImageMagick 7.1.2-39.

// Package vision finds shapes in images, such as the lines of a text or areas with the same color.
package vision

import (
	"math"
	"slices"

	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/statistics"
	"github.com/avsuite-go/picturemagic/transform"
)

const unit = 1.0 / raster.Max

// DeskewOptions has the settings of [Deskew].
type DeskewOptions struct {
	Threshold float64 // A pixel is a part of the text if one of its samples is less than this limit.

	// AutoCrop removes the edges of the result that have the color of the background.
	AutoCrop bool
	// Border is the width of the frame, in pixels, that gives the average color for the background. It has an effect only with AutoCrop.
	// The value 0 selects the background in the metadata of the image.
	Border int

	Channels raster.Selection         // The channels that change.
	Trim     transform.TrimOptions    // The settings to find the edges for AutoCrop.
	Distort  transform.DistortOptions // The settings of the rotation. The function does not use the method for the positions outside.
}

// Deskew turns a scanned page until its lines of text are horizontal. The second result is the angle in degrees.
//
// Parameters:
//   - m: the image. It does not change.
//   - o: the settings.
func Deskew(m *raster.Image, o DeskewOptions) (*raster.Image, float64, error) {
	degrees := Skew(m, o.Threshold)
	source := *m
	if o.AutoCrop && o.Border > 0 {
		source.Background = frameColor(m, o.Border, o.Channels)
	}
	sin, cos := number.SinCos(math.Pi * math.Mod(degrees, 360) / 180)
	o.Distort.Fit, o.Distort.Virtual = true, transform.VirtualBackground
	result, err := transform.Distort(&source, transform.DistortAffineProjection, []float64{cos, sin, -sin, cos, 0, 0}, o.Distort)
	if err != nil || !o.AutoCrop {
		return result, degrees, err
	}
	// The median removes small spots at the edges.
	median, err := statistics.Filter(result, statistics.Median, 3, 3,
		statistics.FilterOptions{Channels: o.Channels, Virtual: transform.VirtualBackground})
	if err != nil {
		return nil, 0, err
	}
	box, err := transform.BoundingBox(median, o.Trim)
	if err != nil { // All pixels have the same color.
		result, err = transform.TransparentPixel(result, result.Width(), result.Height())
		return result, degrees, err
	}
	result, err = transform.Crop(result, box.Width, box.Height, box.X+result.Page.X, box.Y+result.Page.Y)
	return result, degrees, err
}

// frameColor returns the average color of the pixels near the edges of an image.
//
// Parameters:
//   - width: the width of the frame in pixels.
//   - channels: the selection of the user. If it does not contain alpha, the alpha value of the background does not change.
func frameColor(m *raster.Image, width int, channels raster.Selection) raster.Color {
	r, g, b := m.ColorOffsets()
	offsets, n := []int{r, g, b}, len(m.Channels())
	if m.Has(raster.Alpha) && m.Changes(channels, raster.Alpha) {
		offsets = append(offsets, m.Offset(raster.Alpha))
	}
	sums, count := make([]float64, len(offsets)), 0.0
	for y := range m.Height() {
		row := m.Row(y)
		for x := range m.Width() {
			if y >= width && y < m.Height()-width && x >= width && x < m.Width()-width {
				continue
			}
			for i, offset := range offsets {
				sums[i] += unit * float64(row[x*n+offset])
			}
			count++
		}
	}
	c := m.Background
	for i, to := range []*float32{&c.Red, &c.Green, &c.Blue, &c.Alpha}[:len(offsets)] {
		*to = raster.Sample(raster.Max * sums[i] / count)
	}
	return c
}

// Skew returns the angle, in degrees, that makes the lines of text in an image horizontal.
//
// The lines are horizontal if the sums of the dark pixels in the rows have the largest differences. The Radon transform calculates the
// sums for all angles from -45 to 45 degrees.
//
// Parameters:
//   - threshold: refer to [DeskewOptions].
func Skew(m *raster.Image, threshold float64) float64 {
	columns := darkPixels(m, threshold)
	width := 1
	for width < len(columns) {
		width *= 2
	}
	mirrored := slices.Clone(columns)
	slices.Reverse(mirrored)
	negative, positive := differences(mirrored, width, m.Height()), differences(columns, width, m.Height())

	// If two angles have the same value, the program uses the smaller one. The values for 0 are the same in the two lists.
	largest, skew := 0, 0
	for i := 1 - width; i < width; i++ {
		value := positive[max(i, 0)]
		if i < 0 {
			value = negative[-i]
		}
		if value > largest {
			largest, skew = value, i
		}
	}
	return 180 * (-math.Atan(float64(skew) / float64(width) / 8)) / math.Pi
}

// darkPixels returns the number of dark pixels in each group of eight pixels of a row. The first index is the position of the group in its
// row, and the second index is the row.
//
// Parameters:
//   - threshold: refer to [DeskewOptions].
func darkPixels(m *raster.Image, threshold float64) [][]uint16 {
	columns := make([][]uint16, (m.Width()+7)/8)
	for i := range columns {
		columns[i] = make([]uint16, m.Height())
	}
	r, g, b := m.ColorOffsets()
	n := len(m.Channels())
	parallel.Rows(m.Height(), func(y, end int) {
		for ; y < end; y++ {
			row := m.Row(y)
			for x := range m.Width() {
				if p := row[x*n : (x+1)*n]; float64(p[r]) < threshold || float64(p[g]) < threshold || float64(p[b]) < threshold {
					columns[x/8][y]++
				}
			}
		}
	})
	return columns
}

// differences returns the sum of the squares of the differences between the rows, for each angle.
//
// Parameters:
//   - columns: refer to [darkPixels]. They do not change.
//   - width: the number of angles. It is a power of 2 and is not less than the number of columns.
//   - height: the number of rows.
func differences(columns [][]uint16, width, height int) []int {
	from, to := make([][]uint16, width), make([][]uint16, width)
	for i := range from {
		from[i], to[i] = make([]uint16, height), make([]uint16, height)
		if i < len(columns) {
			copy(from[i], columns[i])
		}
	}
	// Each step adds groups of columns. Thus the number of additions is much smaller than for a separate sum for each angle.
	for step := 1; step < width; step *= 2 {
		for x := 0; x < width; x += 2 * step {
			for i := range step {
				addShifted(to[x+2*i], from[x+i], from[x+i+step], i)
				addShifted(to[x+2*i+1], from[x+i], from[x+i+step], i+1)
			}
		}
		from, to = to, from
	}
	result := make([]int, width)
	for x, column := range from {
		for y := range height - 1 {
			d := int(column[y]) - int(column[y+1])
			result[x] += d * d
		}
	}
	return result
}

// addShifted adds two columns.
//
// Parameters:
//   - result: the destination.
//   - first, second: the columns.
//   - shift: the number of rows that the second column moves up.
func addShifted(result, first, second []uint16, shift int) {
	copy(result, first)
	for y := range len(first) - shift {
		result[y] += second[y+shift]
	}
}

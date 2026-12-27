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

// Changed: ported to Go from CharcoalImage and SketchImage in MagickCore/visual-effects.c, OilPaintImage in MagickCore/effect.c, and
// EnhanceImage in MagickCore/enhance.c in ImageMagick 7.1.2-39.

package effects

import (
	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/composite"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/internal/random"
	"github.com/avsuite-go/picturemagic/morphology"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// lineWidth and squareWidth return the size of the area for a radius. Refer to [morphology.OptimalWidth].
func lineWidth(radius, sigma float64) int   { return morphology.OptimalWidth(radius, sigma, false) }
func squareWidth(radius, sigma float64) int { return morphology.OptimalWidth(radius, sigma, true) }

// around returns the settings for the package morphology.
func (o Options) around() morphology.Options {
	return morphology.Options{Channels: o.Channels, Virtual: o.Virtual}
}

// lines increases the contrast of the edges in an image to the full range, and makes them dark.
func lines(m *raster.Image, o Options) (*raster.Image, error) {
	return m.Steps(o.Channels, func(m *raster.Image) (*raster.Image, error) { return colors.Normalize(m, o.Channels) },
		func(m *raster.Image) (*raster.Image, error) { return colors.Negate(m, false, o.Channels), nil })
}

// Charcoal makes a drawing from the edges in the image. The result is gray and has no alpha channel.
//
// Parameters:
//   - m: the image. It does not change.
//   - radius: the thickness of the lines in pixels, or 0 for the usual one.
//   - sigma: the standard deviation of the blur.
//   - o: the settings.
func Charcoal(m *raster.Image, radius, sigma float64, o Options) (*raster.Image, error) {
	return m.Steps(o.Channels,
		func(m *raster.Image) (*raster.Image, error) {
			edges, err := morphology.Edge(m, radius, o.around())
			if err != nil {
				return nil, err
			}
			edges, err = edges.Protect(m, o.Channels)
			if err != nil {
				return nil, err
			}
			opaque, err := colors.Relabel(edges, edges.Space) // This removes the alpha channel.
			if err != nil {
				return nil, err
			}
			return opaque.SetMasks(m.ReadMask, m.WriteMask), nil
		},
		func(m *raster.Image) (*raster.Image, error) { return colors.Clamp(m, o.Channels), nil },
		func(m *raster.Image) (*raster.Image, error) { return morphology.Blur(m, radius, sigma, o.around()) },
		func(m *raster.Image) (*raster.Image, error) { return lines(m, o) },
		func(m *raster.Image) (*raster.Image, error) { return colors.Grayscale(m, m.Intensity) })
}

// Sketch makes a drawing with short parallel lines.
//
// Parameters:
//   - m: the image. It does not change.
//   - radius, sigma: the length of the lines. Refer to [MotionBlur].
//   - angle: the direction of the lines in degrees.
//   - o: the settings.
func Sketch(m *raster.Image, radius, sigma, angle float64, o Options) (*raster.Image, error) {
	m, err := m.Direct(false, false)
	if err != nil {
		return nil, err
	}
	// The lines are random dots with a blur in one direction.
	paper, err := noise(m, o.Seed)
	if err != nil {
		return nil, err
	}
	if paper, err = MotionBlur(paper, radius, sigma, angle, o); err != nil {
		return nil, err
	}
	if paper, err = morphology.Edge(paper, radius, o.around()); err != nil {
		return nil, err
	}
	if paper, err = lines(colors.Clamp(paper, o.Channels), o); err != nil {
		return nil, err
	}
	if paper, err = transform.Resize(paper, m.Width(), m.Height(), o.Filter); err != nil {
		return nil, err
	}
	settings := composite.Options{Channels: o.Channels}
	result, err := composite.Apply(m, paper, composite.ColorDodge, settings)
	if err != nil {
		return nil, err
	}
	// Add the colors of the image. ImageMagick has the percentages 20 and 80 for this step, but the values do not reach the calculation.
	source := m
	if !m.Has(raster.Alpha) {
		if source, err = m.Direct(true, false); err != nil {
			return nil, err
		}
		for i := source.Offset(raster.Alpha); i < len(source.Pix); i += len(source.Channels()) {
			source.Pix[i] = 0
		}
	}
	return composite.Apply(result, source, composite.Blend, settings)
}

// noise makes an image with random gray pixels. Its width and height are two times those of the other image.
//
// Parameters:
//   - m: the image that gives the color space and the metadata.
//   - seed: refer to [Options].
func noise(m *raster.Image, seed *uint64) (*raster.Image, error) {
	result, err := m.NewLike(2*m.Width(), 2*m.Height())
	if err != nil {
		return nil, err
	}
	n := len(result.Channels())
	work := func(y, end int) {
		numbers := random.New(seed)
		for ; y < end; y++ {
			for row := result.Row(y); len(row) >= n; row = row[n:] {
				v := float32(raster.Max * numbers.Next())
				for i := range row[:n] {
					row[i] = v
				}
			}
		}
	}
	if seed != nil { // One generator makes all numbers. Thus the result does not change with the number of processors.
		work(0, result.Height())
	} else {
		parallel.Rows(result.Height(), work)
	}
	return result, nil
}

// Paint gives each pixel the most frequent color in the area around it, as in a painting with oil.
//
// Parameters:
//   - m: the image. It does not change.
//   - radius: the size of the area in pixels, or 0 if the function must calculate it.
//   - sigma: the function calculates the size of the area from this number if radius is 0.
//   - o: the settings.
func Paint(m *raster.Image, radius, sigma float64, o Options) (*raster.Image, error) {
	view, err := transform.NewView(m, o.Virtual)
	if err != nil {
		return nil, err
	}
	m = view.Image()
	result := m.Clone()
	size := squareWidth(radius, sigma)
	meter, n, width := colors.Meter(m), len(m.Channels()), m.Width()+size
	offsets := result.Offsets(o.Channels)
	parallel.Rows(m.Height(), func(y, end int) {
		window := view.Window(-(size / 2), width, size)
		// The brightness has 256 levels. The rows move together with those of the window.
		levels := make([][]uint8, size)
		for i := range levels {
			levels[i] = make([]uint8, width)
		}
		for first := true; y < end; y++ {
			rows := window.Rows(y - size/2)
			old := levels[0]
			copy(levels, levels[1:])
			levels[size-1] = old
			for i, row := range rows {
				if first || i == size-1 {
					for x := range levels[i] {
						levels[i][x] = raster.To8(float32(meter(row[x*n:])))
					}
				}
			}
			first = false
			out := result.Row(y)
			for x := range m.Width() {
				i, j := frequent(levels, x)
				p := rows[i][j*n:]
				for _, c := range offsets {
					out[x*n+c] = p[c]
				}
			}
		}
	})
	return result, nil
}

// frequent finds the most frequent level in a square. It returns the row and the column of the pixel that completes the largest group.
//
// Parameters:
//   - levels: the rows.
//   - x: the first column of the square.
func frequent(levels [][]uint8, x int) (row, column int) {
	var counts [256]int32
	most := int32(0)
	for i, line := range levels {
		for j, level := range line[x : x+len(levels)] {
			counts[level]++
			if counts[level] > most {
				most, row, column = counts[level], i, x+j
			}
		}
	}
	return row, column
}

// Enhance removes noise. It calculates the average of the near pixels that have almost the same color.
//
// Parameters:
//   - m: the image. It does not change.
//   - o: the settings.
func Enhance(m *raster.Image, o Options) (*raster.Image, error) {
	view, err := transform.NewView(m, o.Virtual)
	if err != nil {
		return nil, err
	}
	m = view.Image()
	result, err := m.NewLike(m.Width(), m.Height())
	if err != nil {
		return nil, err
	}
	n := len(m.Channels())
	r, g, b := m.ColorOffsets()
	black, alpha := m.Offset(raster.Black), m.Offset(raster.Alpha)
	// color returns red, green, blue, black and alpha.
	color := func(p []float32) (c [5]float64) {
		c = [5]float64{float64(p[r]), float64(p[g]), float64(p[b]), 0, raster.Max}
		if black >= 0 {
			c[3] = float64(p[black])
		}
		if alpha >= 0 {
			c[4] = float64(p[alpha])
		}
		return c
	}
	weights := [5][5]float64{{5, 8, 10, 8, 5}, {8, 20, 40, 20, 8}, {10, 40, 80, 40, 10}, {8, 20, 40, 20, 8}, {5, 8, 10, 8, 5}}
	parallel.Rows(m.Height(), func(y, end int) {
		window := view.Window(-2, m.Width()+4, 5)
		for ; y < end; y++ {
			rows, out := window.Rows(y-2), result.Row(y)
			for x := range m.Width() {
				center := color(rows[2][(x+2)*n:])
				sums, total := [5]float64{4: raster.Max}, 0.0
				for i, row := range rows {
					for j, weight := range weights[i] {
						near := color(row[(x+j)*n:])
						if unlike(&near, &center) >= 0.069 {
							continue
						}
						for k, v := range near {
							sums[k] += float64(weight * v)
						}
						total += weight
					}
				}
				p := out[x*n : (x+1)*n]
				for k, offset := range [...]int{r, g, b, black, alpha} {
					if offset >= 0 {
						p[offset] = raster.Sample((sums[k] + total/2) / total) // The total is not 0, because it includes the center.
					}
				}
			}
		}
	})
	return result, nil
}

// unlike calculates the difference between two colors for the human eye. Refer to [Enhance].
func unlike(a, b *[5]float64) float64 {
	sum := 0.0
	for k, v := range a {
		mean, distance := unit*(v+b[k])/2, unit*(v-b[k])
		var factor float64
		switch k {
		case 0:
			factor = 4 + mean
		case 1:
			factor = 7 - mean
		default:
			factor = 5 - mean
		}
		sum += float64(factor * distance * distance)
	}
	return sum
}

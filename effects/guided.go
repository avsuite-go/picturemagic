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

// Changed: ported to Go from GuidedFilterImage in MagickCore/effect.c in ImageMagick 7.1.2-39.

package effects

import (
	"errors"
	"math"
	"strings"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
)

// GuideMode tells which values of the guide have an effect on a channel in [GuidedFilter].
type GuideMode uint8

// These are the modes.
const (
	GuideAuto    GuideMode = iota // GuideChannel without a guide. With a guide, GuideGray or GuideColor.
	GuideChannel                  // The same channel of the guide.
	GuideGray                     // The brightness of the guide.
	GuideColor                    // The three color channels of the guide.
)

// ParseGuideMode returns the mode with a name. The function ignores the case of the letters.
func ParseGuideMode(text string) (GuideMode, bool) {
	switch strings.ToLower(text) {
	case "channel":
		return GuideChannel, true
	case "gray", "grayscale":
		return GuideGray, true
	case "color", "rgb":
		return GuideColor, true
	}
	return GuideAuto, false
}

// ErrGuide is the error for a guide with a different size.
var ErrGuide = errors.New("the guide does not have the size of the image")

// GuidedOptions has the settings of [GuidedFilter].
type GuidedOptions struct {
	Guide       *raster.Image // An image with the same size and with clear edges. The value nil selects the image itself.
	Mode        GuideMode
	Radius      float64 // The distance from a pixel to the side of its window. The minimum is 1.
	Epsilon     float64 // Differences with a square that is much smaller than this number disappear. The full intensity is 1.
	Subsampling int     // A number above 1 makes the calculation faster, but less accurate. The filter then uses a smaller image.
}

// tiny is the smallest number that the filter accepts as a divisor.
const tiny = 1e-12

// GuidedFilter makes an image smooth, but keeps the edges of a guide.
//
// In each window, the filter finds the linear function that changes the guide to the best copy of the image. The time does not depend on
// the radius.
//
// Parameters:
//   - m: the image. It does not change.
//   - channels: the channels that change.
func GuidedFilter(m *raster.Image, channels raster.Selection, o GuidedOptions) (*raster.Image, error) {
	m, err := m.Direct(false, false)
	if err != nil {
		return nil, err
	}
	guide := m
	if o.Guide != nil {
		if guide = o.Guide; guide.Width() != m.Width() || guide.Height() != m.Height() {
			return nil, ErrGuide
		}
	}
	mode := o.Mode
	switch {
	case mode != GuideAuto:
	case o.Guide == nil:
		mode = GuideChannel
	case guide.Space.IsGray() || guide.Type.IsGray():
		mode = GuideGray
	default:
		mode = GuideColor
	}
	width, height := m.Width(), m.Height()
	radius := int(min(max(o.Radius, 1), float64(max(width, height))) + 0.5)
	factor := min(max(o.Subsampling, 1), width, height)
	g := &guided{
		size: size{width, height}, small: size{(width + factor - 1) / factor, (height + factor - 1) / factor},
		factor: factor, epsilon: max(o.Epsilon, tiny),
	}
	g.radius = max(int(float64(radius)/float64(factor)+0.5), 1)
	g.buffer = g.small.plane()

	switch mode {
	case GuideGray:
		g.setGuide(g.read(guide, reader(guide, -1)))
	case GuideColor:
		r, green, b := guide.ColorOffsets()
		g.setGuide(g.read(guide, reader(guide, r)), g.read(guide, reader(guide, green)), g.read(guide, reader(guide, b)))
	}

	// The colors get the weight of alpha. Thus the filter for alpha is first, also if the channel alpha itself does not change.
	order := make([]raster.Channel, 0, len(m.Channels()))
	colorful := false
	for _, c := range m.Channels() {
		if c != raster.Alpha && m.Changes(channels, c) {
			order, colorful = append(order, c), true
		}
	}
	alphaOffset := m.Offset(raster.Alpha)
	changesAlpha := alphaOffset >= 0 && m.Changes(channels, raster.Alpha)
	if changesAlpha || alphaOffset >= 0 && colorful {
		order = append([]raster.Channel{raster.Alpha}, order...)
	}
	result := m.Clone()
	var alpha []float64
	for _, c := range order {
		offset := m.Offset(c)
		read := reader(m, offset)
		if alphaOffset >= 0 && c != raster.Alpha {
			read = func(p []float32) float64 { return scale * float64(p[alphaOffset]) * scale * float64(p[offset]) }
		}
		input := g.read(m, read)
		if mode == GuideChannel {
			if o.Guide == nil {
				g.setGuide(input)
			} else {
				g.setGuide(g.read(guide, reader(guide, sameChannel(guide, c))))
			}
		}
		values := g.filter(input)
		if c == raster.Alpha {
			alpha = make([]float64, len(values)) // The result can be out of the range, but not the divisor below.
			for i, v := range values {
				alpha[i] = max(min(v, 1), 0)
			}
			if !changesAlpha {
				continue
			}
		}
		n := len(m.Channels())
		parallel.Rows(height, func(from, to int) {
			for i, x := from*width, from*width*n+offset; i < to*width; i, x = i+1, x+n {
				v := values[i]
				if alpha != nil && c != raster.Alpha {
					if !(alpha[i] > tiny) {
						continue // The pixel is not visible. Its color does not change.
					}
					v /= alpha[i]
				}
				result.Pix[x] = raster.Sample(raster.Max * v)
			}
		})
	}
	return result, nil
}

// scale is the factor from a sample to the range from 0 to 1.
const scale = 1.0 / raster.Max

// sameChannel returns the position of a channel in the guide, or -1 for the brightness if the guide does not have it.
//
// Parameters:
//   - guide: the guide.
//   - c: the channel of the image.
func sameChannel(guide *raster.Image, c raster.Channel) int {
	if offset := guide.Offset(c); offset >= 0 || c >= raster.Black {
		return offset
	}
	return 0 // A gray image has the same sample for all colors.
}

// reader returns the function that gets one value from a pixel.
//
// Parameters:
//   - m: the image.
//   - offset: the position of the sample in the pixel, or -1 for the brightness.
func reader(m *raster.Image, offset int) func(p []float32) float64 {
	if offset < 0 {
		light := colors.Meter(m)
		return func(p []float32) float64 { return scale * light(p) }
	}
	return func(p []float32) float64 { return scale * float64(p[offset]) }
}

// size is the size of a plane in pixels.
type size struct{ width, height int }

// plane returns a plane with one number for each pixel.
func (s size) plane() []float64 { return make([]float64, s.width*s.height) }

// layer is one channel with the full size, and the same channel with the size for the calculation.
type layer struct{ full, small []float64 }

// guided has the data for [GuidedFilter].
type guided struct {
	size, small size // The size of the image, and the size for the calculation.
	factor      int  // The relation between these sizes.
	radius      int  // The radius of the window in the small size.
	epsilon     float64
	guide       []layer      // One layer, or three layers for [GuideColor].
	means       [3][]float64 // The mean of the guide in each window.
	inverse     [6][]float64 // The inverse of the covariance matrix of the guide. The matrix is symmetrical, thus it has six different numbers.
	buffer      []float64
}

// each calls a function for all pixels of the small size.
//
// Parameters:
//   - work: the function. It gets the first pixel, and the pixel after the last one.
func (g *guided) each(work func(from, to int)) {
	parallel.Rows(g.small.height, func(from, to int) { work(from*g.small.width, to*g.small.width) })
}

// read gets one value from each pixel of an image.
//
// Parameters:
//   - m: the image.
//   - value: the function for one pixel.
func (g *guided) read(m *raster.Image, value func(p []float32) float64) layer {
	full, n := g.size.plane(), len(m.Channels())
	parallel.Rows(g.size.height, func(from, to int) {
		for i := from * g.size.width; i < to*g.size.width; i++ {
			full[i] = value(m.Pix[i*n : i*n+n])
		}
	})
	if g.factor == 1 {
		return layer{full, full}
	}
	small := g.small.plane()
	parallel.Rows(g.small.height, func(from, to int) {
		for y := from; y < to; y++ {
			top, bottom := y*g.factor, min((y+1)*g.factor, g.size.height)
			for x := range g.small.width {
				left, right := x*g.factor, min((x+1)*g.factor, g.size.width)
				sum := 0.0
				for v := top; v < bottom; v++ {
					for _, value := range full[v*g.size.width+left : v*g.size.width+right] {
						sum += value
					}
				}
				small[y*g.small.width+x] = sum / float64((bottom-top)*(right-left))
			}
		}
	})
	return layer{full, small}
}

// strip is the number of columns that [guided.mean] calculates together. The memory is much faster for adjacent numbers.
const strip = 64

// mean replaces each number with the mean of the numbers in its window. A window at the side of the image has fewer pixels.
//
// Parameters:
//   - to, from: the planes. They can be the same.
func (g *guided) mean(to, from []float64) {
	width, height, radius := g.small.width, g.small.height, g.radius
	parallel.Rows(height, func(first, end int) {
		for y := first; y < end; y++ {
			p, q := from[y*width:][:width], g.buffer[y*width:][:width]
			sum, count := 0.0, 0.0
			for _, v := range p[:min(radius+1, width)] {
				sum += v
				count++
			}
			for i := range q {
				q[i] = sum / count
				if i+radius+1 < width {
					sum += p[i+radius+1]
					count++
				}
				if i >= radius {
					sum -= p[i-radius]
					count--
				}
			}
		}
	})
	parallel.Tasks((width+strip-1)/strip, func(task int) {
		var sums [strip]float64
		left := task * strip
		sum := sums[:min(strip, width-left)]
		row := func(plane []float64, y int) []float64 { return plane[y*width+left:][:len(sum)] }
		count := 0.0
		for y := range min(radius+1, height) {
			for i, v := range row(g.buffer, y) {
				sum[i] += v
			}
			count++
		}
		for y := range height {
			gamma := 1 / count
			for i, q := 0, row(to, y); i < len(q); i++ {
				q[i] = gamma * sum[i]
			}
			if y+radius+1 < height {
				for i, v := range row(g.buffer, y+radius+1) {
					sum[i] += v
				}
				count++
			}
			if y >= radius {
				for i, v := range row(g.buffer, y-radius) {
					sum[i] -= v
				}
				count--
			}
		}
	})
}

// multiply calculates the mean of the product of two planes.
//
// Parameters:
//   - to: the result.
//   - a, b: the planes.
func (g *guided) multiply(to, a, b []float64) {
	g.each(func(from, end int) {
		for i := from; i < end; i++ {
			to[i] = a[i] * b[i]
		}
	})
	g.mean(to, to)
}

// setGuide calculates the statistics of the guide.
//
// Parameters:
//   - layers: one layer or three layers.
func (g *guided) setGuide(layers ...layer) {
	g.guide = layers
	for i, l := range layers {
		if g.means[i] == nil {
			g.means[i] = g.small.plane()
		}
		g.mean(g.means[i], l.small)
	}
	pair := 0
	for i := range layers {
		for j := i; j < len(layers); j++ {
			if g.inverse[pair] == nil {
				g.inverse[pair] = g.small.plane()
			}
			g.multiply(g.inverse[pair], layers[i].small, layers[j].small)
			pair++
		}
	}
	if len(layers) == 1 {
		g.each(func(from, to int) {
			mean, inverse := g.means[0], g.inverse[0]
			for i := from; i < to; i++ {
				variance := max(inverse[i]-float64(mean[i]*mean[i]), 0)
				inverse[i] = 1 / (variance + g.epsilon)
			}
		})
		return
	}
	g.each(g.invert)
}

// invert replaces the products of the colors with the inverse of the covariance matrix.
//
// Parameters:
//   - from, to: the first pixel, and the pixel after the last one.
func (g *guided) invert(from, to int) {
	s, m := &g.inverse, &g.means
	for i := from; i < to; i++ {
		covariance := func(k, x, y int) float64 { return s[k][i] - float64(m[x][i]*m[y][i]) }
		a, b, c := covariance(0, 0, 0)+g.epsilon, covariance(1, 0, 1), covariance(2, 0, 2)
		d, e, f := covariance(3, 1, 1)+g.epsilon, covariance(4, 1, 2), covariance(5, 2, 2)+g.epsilon
		// Divide the matrix into L·D·L'. No number in D can be less than epsilon, apart from errors of the rounding.
		a = max(a, g.epsilon)
		l10, l20 := b/a, c/a
		d = max(d-float64(l10*b), g.epsilon)
		e -= float64(l10 * c)
		l21 := e / d
		f = max(f-float64(l20*c)-float64(l21*e), g.epsilon)
		m20 := float64(l10*l21) - l20
		s[0][i] = 1/a + l10*l10/d + m20*m20/f
		s[1][i] = -l10/d - l21*m20/f
		s[2][i] = m20 / f
		s[3][i] = 1/d + l21*l21/f
		s[4][i] = -l21 / f
		s[5][i] = 1 / f
	}
}

// filter returns the smooth version of a channel.
//
// Parameters:
//   - input: the channel.
func (g *guided) filter(input layer) []float64 {
	// The result is the sum of the guide multiplied by factors, and of a rest. Find the factors and the rest for each window.
	rest := g.small.plane()
	g.mean(rest, input.small)
	factors := make([][]float64, len(g.guide))
	for i, l := range g.guide {
		factors[i] = g.small.plane()
		g.multiply(factors[i], l.small, input.small)
	}
	s, m := &g.inverse, &g.means
	g.each(func(from, to int) {
		if len(factors) == 1 {
			for i := from; i < to; i++ {
				a := (factors[0][i] - float64(m[0][i]*rest[i])) * s[0][i]
				factors[0][i] = a
				rest[i] -= float64(a * m[0][i])
			}
			return
		}
		for i := from; i < to; i++ {
			c0 := factors[0][i] - float64(m[0][i]*rest[i])
			c1 := factors[1][i] - float64(m[1][i]*rest[i])
			c2 := factors[2][i] - float64(m[2][i]*rest[i])
			a0 := float64(s[0][i]*c0) + float64(s[1][i]*c1) + float64(s[2][i]*c2)
			a1 := float64(s[1][i]*c0) + float64(s[3][i]*c1) + float64(s[4][i]*c2)
			a2 := float64(s[2][i]*c0) + float64(s[4][i]*c1) + float64(s[5][i]*c2)
			factors[0][i], factors[1][i], factors[2][i] = a0, a1, a2
			rest[i] -= float64(a0*m[0][i]) + float64(a1*m[1][i]) + float64(a2*m[2][i])
		}
	})
	// A pixel is in many windows. Use the mean of their factors.
	for _, plane := range factors {
		g.mean(plane, plane)
	}
	g.mean(rest, rest)

	result := g.size.plane()
	parallel.Rows(g.size.height, func(from, to int) {
		for y := from; y < to; y++ {
			row := result[y*g.size.width:][:g.size.width]
			g.enlarge(row, rest, y, func(x int, v float64) { row[x] = v })
			for i, l := range g.guide {
				values := l.full[y*g.size.width:]
				g.enlarge(row, factors[i], y, func(x int, v float64) { row[x] += float64(v * values[x]) })
			}
		}
	})
	return result
}

// enlarge calculates the values of a small plane for one row with the full size.
//
// Parameters:
//   - row: the row. Only its length is important.
//   - plane: the small plane.
//   - y: the number of the row in the full size.
//   - use: the function that gets the column and the value.
func (g *guided) enlarge(row, plane []float64, y int, use func(x int, v float64)) {
	width := g.small.width
	if g.factor == 1 {
		for x, v := range plane[y*width:][:width] {
			use(x, v)
		}
		return
	}
	y0, y1, weightY := g.between(y, g.small.height)
	above, below := plane[y0*width:][:width], plane[y1*width:][:width]
	for x := range row {
		x0, x1, weight := g.between(x, width)
		first := float64((1-weight)*above[x0]) + float64(weight*above[x1])
		second := float64((1-weight)*below[x0]) + float64(weight*below[x1])
		use(x, float64((1-weightY)*first)+float64(weightY*second))
	}
}

// between returns the two nearest positions in the small size, and the weight of the second one.
//
// Parameters:
//   - i: the position in the full size.
//   - count: the number of positions in the small size.
func (g *guided) between(i, count int) (first, second int, weight float64) {
	factor := float64(g.factor)
	position := max(min((float64(i)-0.5*(factor-1))/factor, float64(count-1)), 0)
	first = int(math.Floor(position))
	return first, min(first+1, count-1), position - float64(first)
}

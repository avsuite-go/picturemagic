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

package rows

import (
	"math"

	"github.com/avsuite-go/picturemagic/internal/kernel"
)

// Unit changes a sample of the alpha channel to the range from 0 to 1.
const Unit = 1.0 / 65535

// Span tells which adjacent pixels of a row have an effect on one pixel of the result.
type Span struct {
	First   int       // The first pixel.
	Weights []float64 // The weight of each pixel.
	Nearest int       // The pixel at the same position as the result.
}

// These functions read the samples of an image. An image with alpha has the samples red, green, blue and alpha for each pixel. The
// weight of a color is then weight·Unit·alpha, and the function also adds these weights to a list.
var (
	// MixSamples is the same as [Mix], but it reads samples.
	MixSamples = kernel.New(func(sums []float64, from [][]float32, weights []float64) { mixSamples(sums, from, weights, 0) })
	// MixColors is the same as MixSamples, but for an image with alpha.
	MixColors = kernel.New(func(sums, shares []float64, from [][]float32, weights []float64) {
		mixColors(sums, shares, from, weights, 0)
	})
	// Across calculates the sums of a span for each pixel of the result. The pixels have three samples. The list of sums must have one
	// more number at its end. Its value is not important.
	Across = kernel.New(across)
	// AcrossColors is the same as Across, but for an image with alpha.
	AcrossColors = kernel.New(acrossColors)
	// Store calculates out = sums · scale. NaN becomes 0.
	Store = kernel.New(store)
)

// mixSamples is the plain version of [MixSamples].
//
// Parameters:
//   - start: the position of the first sum to calculate.
func mixSamples(sums []float64, from [][]float32, weights []float64, start int) {
	n := len(sums)
	sums = sums[start:]
	for ; len(from) >= 4 && len(weights) >= 4; from, weights = from[4:], weights[4:] {
		a, b, c, d := from[0][start:n], from[1][start:n], from[2][start:n], from[3][start:n]
		a, b, c, d = a[:len(sums)], b[:len(sums)], c[:len(sums)], d[:len(sums)]
		wa, wb, wc, wd := weights[0], weights[1], weights[2], weights[3]
		for i, v := range sums {
			sums[i] = v + float64(wa*float64(a[i])) + float64(wb*float64(b[i])) + float64(wc*float64(c[i])) + float64(wd*float64(d[i]))
		}
	}
	for k, row := range from {
		weight := weights[k]
		for i, v := range row[start:n] {
			sums[i] += float64(weight * float64(v))
		}
	}
}

// addColor adds a pixel with alpha to its sums.
//
// Parameters:
//   - sums, p: the four sums and the four samples.
//   - weight: the weight of the pixel.
//
// It returns the weight of the color.
func addColor(sums *[4]float64, p *[4]float32, weight float64) float64 {
	share := float64(weight * Unit * float64(p[3])) // The conversion prevents a fused operation.
	sums[0] += float64(share * float64(p[0]))
	sums[1] += float64(share * float64(p[1]))
	sums[2] += float64(share * float64(p[2]))
	sums[3] += float64(weight * float64(p[3]))
	return share
}

// mixColors is the plain version of [MixColors].
//
// Parameters:
//   - start: the first pixel to calculate.
func mixColors(sums, shares []float64, from [][]float32, weights []float64, start int) {
	for k, row := range from {
		for x := start; x < len(shares); x++ {
			shares[x] += addColor((*[4]float64)(sums[x*4:]), (*[4]float32)(row[x*4:]), weights[k])
		}
	}
}

// across is the plain version of [Across].
func across(sums []float64, source []float32, spans []Span) {
	for x, span := range spans {
		var r, g, b float64
		pixels := source[span.First*3:]
		for _, weight := range span.Weights {
			p := (*[3]float32)(pixels)
			r += float64(weight * float64(p[0]))
			g += float64(weight * float64(p[1]))
			b += float64(weight * float64(p[2]))
			pixels = pixels[3:]
		}
		out := (*[3]float64)(sums[x*3:])
		out[0], out[1], out[2] = r, g, b
	}
}

// inside returns the number of spans before the first one that does not end before the end of the row.
//
// Parameters:
//   - spans: the spans.
//   - width: the number of pixels of the row.
func inside(spans []Span, width int) int {
	for i := range spans {
		if s := &spans[i]; s.First < 0 || s.First > width-len(s.Weights) {
			return i
		}
	}
	return len(spans)
}

// acrossColors is the plain version of [AcrossColors].
func acrossColors(sums, shares []float64, source []float32, spans []Span) {
	for x, span := range spans {
		var pixel [4]float64
		share, pixels := 0.0, source[span.First*4:]
		for _, weight := range span.Weights {
			share += addColor(&pixel, (*[4]float32)(pixels), weight)
			pixels = pixels[4:]
		}
		*(*[4]float64)(sums[x*4:]), shares[x] = pixel, share
	}
}

// store is the plain version of [Store].
func store(out []float32, sums []float64, scale float64) {
	out = out[:len(sums)]
	for i, v := range sums {
		if v *= scale; math.IsNaN(v) {
			v = 0
		}
		out[i] = float32(v)
	}
}

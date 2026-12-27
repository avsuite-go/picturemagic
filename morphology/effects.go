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

// Changed: ported to Go from MagickCore/effect.c in ImageMagick 7.1.2-39.

package morphology

import (
	"math"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
)

// Blur makes the image less sharp. It uses a line of weights in the horizontal direction and then in the vertical direction, which is
// faster than [GaussianBlur].
//
// Parameters:
//   - m: the image. It does not change.
//   - radius: the number of pixels on each side, or 0 if the function must calculate it.
//   - sigma: the standard deviation of the weights in pixels.
//   - o: the settings.
func Blur(m *raster.Image, radius, sigma float64, o Options) (*raster.Image, error) {
	kernels, err := builtIn("Blur", radius, sigma, 0)
	if err != nil {
		return nil, err
	}
	vertical, err := builtIn("Blur", radius, sigma, 90)
	if err != nil {
		return nil, err
	}
	return Apply(m, Convolve, 1, append(kernels, vertical...), o)
}

// GaussianBlur makes the image less sharp with a square of weights. Refer to [Blur] for the parameters.
func GaussianBlur(m *raster.Image, radius, sigma float64, o Options) (*raster.Image, error) {
	kernels, err := builtIn("Gaussian", radius, sigma, 0)
	if err != nil {
		return nil, err
	}
	return Apply(m, Convolve, 1, kernels, o)
}

// Sharpen makes the edges in the image stronger. Refer to [Blur] for the parameters.
func Sharpen(m *raster.Image, radius, sigma float64, o Options) (*raster.Image, error) {
	k, err := emptySquare(OptimalWidth(radius, sigma, true))
	if err != nil {
		return nil, err
	}
	density := bell(sigma)
	k.fill(func(u, v int) float64 { return -density(u, v) })
	*k.origin() = -2 * sum(k.Values)
	k.multiply(number.Reciprocal(sum(k.Values)))
	return Apply(m, Convolve, 1, []*Kernel{k}, o)
}

// Edge shows only the edges in the image.
//
// Parameters:
//   - m: the image. It does not change.
//   - radius: the number of pixels on each side, or 0 if the function must calculate it.
//   - o: the settings.
func Edge(m *raster.Image, radius float64, o Options) (*raster.Image, error) {
	k, err := emptySquare(OptimalWidth(radius, 0.5, false))
	if err != nil {
		return nil, err
	}
	k.fill(func(_, _ int) float64 { return -1 })
	*k.origin() = float64(len(k.Values)) - 1
	return Apply(m, Convolve, 1, []*Kernel{k}, o)
}

// Emboss shows the edges as if light came from one side. The result uses the full range of the samples. Refer to [Blur] for the
// parameters.
func Emboss(m *raster.Image, radius, sigma float64, o Options) (*raster.Image, error) {
	k, err := emptySquare(OptimalWidth(radius, sigma, false))
	if err != nil {
		return nil, err
	}
	density := bell(sigma)
	k.fill(func(u, v int) float64 {
		switch {
		case u != -v: // Only one diagonal has weights.
			return 0
		case u < 0 || v < 0:
			return -8 * density(u, v)
		}
		return 8 * density(u, v)
	})
	k.multiply(number.Reciprocal(sum(k.Values)))
	return m.Steps(o.Channels, func(m *raster.Image) (*raster.Image, error) { return Apply(m, Convolve, 1, []*Kernel{k}, o) },
		func(m *raster.Image) (*raster.Image, error) { return colors.Equalize(m, o.Channels), nil })
}

// Unsharp makes the edges in the image stronger. It adds the difference between the image and a blurred copy.
//
// Parameters:
//   - m: the image. It does not change.
//   - radius, sigma: the parameters of the blurred copy. Refer to [Blur].
//   - gain: the function multiplies the difference with this number.
//   - threshold: samples with a smaller difference do not change. The value 1 is the full range.
//   - o: the settings.
func Unsharp(m *raster.Image, radius, sigma, gain, threshold float64, o Options) (*raster.Image, error) {
	blurred, err := Blur(m, radius, sigma, o)
	if err != nil {
		return nil, err
	}
	result := blurred
	if m.WriteMask != nil { // Without a mask, the function can use the memory of the blurred copy again.
		result = blurred.Clone()
	}
	threshold *= raster.Max
	// The blurred copy can have more channels than the image. Those do not change.
	type pair struct{ from, to int }
	var pairs []pair
	for to, channel := range result.Channels() {
		if from := m.Offset(channel); from >= 0 && m.Changes(o.Channels, channel) {
			pairs = append(pairs, pair{from, to})
		}
	}
	parallel.Rows(m.Height(), func(y, end int) {
		for ; y < end; y++ {
			in, out := m.Row(y), result.Row(y)
			for x := range m.Width() {
				p, q := in[x*len(m.Channels()):], out[x*len(result.Channels()):]
				for _, i := range pairs {
					v := float64(p[i.from])
					if difference := v - float64(q[i.to]); !(math.Abs(2*difference) < threshold) {
						v += float64(gain * difference)
					}
					q[i.to] = sample(v)
				}
			}
		}
	})
	return result.Protect(blurred, o.Channels)
}

// emptySquare makes a kernel with the same width and height.
func emptySquare(width int) (*Kernel, error) { return newKernel("", width, width) }

// builtIn makes a kernel with a name.
//
// Parameters:
//   - name: the name.
//   - radius, sigma, angle: the arguments of the kernel.
func builtIn(name string, radius, sigma, angle float64) ([]*Kernel, error) {
	return buildNamed(name, geometry.Values{Rho: radius, Sigma: sigma, Xi: angle}, 0)
}

// bell returns the density of a normal distribution in two dimensions. Its sequence of calculations is not the same as in [normal],
// because the last digits must be the same as in ImageMagick.
//
// Parameters:
//   - sigma: the standard deviation.
func bell(sigma float64) func(u, v int) float64 {
	if math.Abs(sigma) < epsilon {
		sigma = epsilon
	}
	return func(u, v int) float64 {
		return number.Exp(-float64(u*u+v*v)/(2*sigma*sigma)) / (2 * math.Pi * sigma * sigma)
	}
}

// sum adds the values of a list.
func sum(values []float64) float64 {
	total := 0.0
	for _, v := range values {
		total += v
	}
	return total
}

// Normalize changes the values in such a way that their sum becomes 1. If the sum is 0, the values do not change.
func (k *Kernel) Normalize() {
	total := sum(k.Values)
	if math.Abs(total) <= epsilon {
		total = 1
	}
	k.multiply(1 / total)
}

// multiply multiplies all values with a factor.
func (k *Kernel) multiply(factor float64) {
	for i := range k.Values {
		k.Values[i] *= factor
	}
}

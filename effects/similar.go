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

// Changed: ported to Go from SelectiveBlurImage, BilateralBlurImage and KuwaharaImage in MagickCore/effect.c in ImageMagick
// 7.1.2-39.

package effects

import (
	"math"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/morphology"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// similar calculates the average of the near pixels that have almost the same brightness. The edges in the image stay sharp.
type similar struct {
	width, height int       // The size of the area.
	near          []float64 // The weights for the distances, one row after the other.

	center        *plane[float64] // The brightness of the pixel in the middle of the area.
	colors, alpha *plane[float64] // The brightness of the near pixels for the color channels and for the alpha channel.

	// weigh returns the weight for a position of near and the difference of the brightness.
	weigh func(near, difference float64) float64
	keep  bool // A pixel does not change if the sum of the weights is almost 0.
}

// apply calculates the image.
//
// Parameters:
//   - view: the image.
//   - channels: the channels that change.
func (s *similar) apply(view *transform.View, channels raster.Selection) *raster.Image {
	m := view.Image()
	result, n, alpha := m.Clone(), len(m.Channels()), m.Offset(raster.Alpha)
	offsets := m.Offsets(channels)
	left, top := s.width/2, s.height/2
	parallel.Rows(m.Height(), func(y, end int) {
		window := view.Window(-left, m.Width()+2*left, s.height)
		sums := make([]float64, n)
		for ; y < end; y++ {
			rows, out, center := window.Rows(y-top), result.Row(y), s.center.row(y)[left:]
			for x := range m.Width() {
				clear(sums)
				total, totalAlpha := 0.0, 0.0
				for v, row := range rows {
					light, lightAlpha := s.colors.row(y - top + v)[x:x+s.width], s.alpha.row(y - top + v)[x:x+s.width]
					for u, near := range s.near[v*s.width : (v+1)*s.width] {
						p := row[(x+u)*n : (x+u+1)*n]
						weight := s.weigh(near, light[u]-center[x])
						if alpha < 0 {
							total += weight
							for i, sample := range p {
								sums[i] += float64(weight * float64(sample))
							}
							continue
						}
						other := weight
						if s.alpha != s.colors {
							other = s.weigh(near, lightAlpha[u]-center[x])
						}
						totalAlpha += other
						weight *= unit * float64(p[alpha])
						total += weight
						for i, sample := range p[:alpha] {
							sums[i] += float64(weight * float64(sample))
						}
						sums[alpha] += float64(other * float64(p[alpha]))
					}
				}
				for _, i := range offsets {
					all := total
					if i == alpha {
						all = totalAlpha
					}
					if !s.keep || math.Abs(all) >= epsilon {
						out[x*n+i] = raster.Sample(number.Reciprocal(all) * sums[i])
					}
				}
			}
		}
	})
	return result
}

// SelectiveBlur blurs the image, but it ignores the near pixels with a different brightness.
//
// Parameters:
//   - m: the image. It does not change.
//   - radius, sigma: the size of the area and the standard deviation. Refer to [morphology.Blur].
//   - limit: the largest difference of the brightness. The value [raster.Max] is the difference between black and white.
//   - o: the settings.
func SelectiveBlur(m *raster.Image, radius, sigma, limit float64, o Options) (*raster.Image, error) {
	view, err := transform.NewView(m, o.Virtual)
	if err != nil {
		return nil, err
	}
	size := lineWidth(radius, sigma)
	if math.Abs(sigma) < epsilon {
		sigma = epsilon
	}
	s := &similar{width: size, height: size, keep: true, weigh: func(near, difference float64) float64 {
		if math.Abs(difference) < limit {
			return near
		}
		return 0
	}}
	for v := -(size / 2); v <= size/2; v++ {
		for u := -(size / 2); u <= size/2; u++ {
			s.near = append(s.near, number.Exp(-float64(u*u+v*v)/(2*sigma*sigma))/(2*math.Pi*sigma*sigma))
		}
	}
	// The C program uses a gray copy of the image for the channels that do not have alpha values as weights.
	gray, err := colors.Convert(m, raster.GRAY, colors.Options{})
	if err != nil {
		return nil, err
	}
	gray.Background = lastComponent(m.Background)
	grayView, err := transform.NewView(gray, o.Virtual)
	if err != nil {
		return nil, err
	}
	same := func(v float64) float64 { return v }
	s.center = newPlane(view, size/2, size/2, colors.Meter(view.Image()), same)
	s.colors = s.center
	s.alpha = newPlane(grayView, size/2, size/2, colors.Meter(grayView.Image()), same)
	if !view.Image().Has(raster.Alpha) {
		s.colors = s.alpha
	}
	return s.apply(view, o.Channels), nil
}

// BilateralOptions has the parameters of [BilateralBlur].
type BilateralOptions struct {
	Width, Height int     // The size of the area in pixels.
	Intensity     float64 // The standard deviation of the brightness. The difference between black and white is 255.
	Distance      float64 // The standard deviation of the distance in pixels.
}

// BilateralBlur blurs the image. The weight of a near pixel becomes smaller with its distance and with the difference of the brightness.
//
// Parameters:
//   - m: the image. It does not change.
//   - b: the parameters.
//   - o: the settings.
func BilateralBlur(m *raster.Image, b BilateralOptions, o Options) (*raster.Image, error) {
	if b.Width > math.MaxInt16 || b.Height > math.MaxInt16 {
		return nil, raster.ErrSize
	}
	view, err := transform.NewView(m, o.Virtual)
	if err != nil {
		return nil, err
	}
	density := func(squared, sigma float64) float64 {
		return number.Exp(-squared*number.Reciprocal(2*sigma*sigma)) * number.Reciprocal(2*math.Pi*sigma*sigma)
	}
	var lights [511]float64 // The weights for the differences from -255 to 255.
	for i := range lights {
		lights[i] = density(float64((i-255)*(i-255)), b.Intensity)
	}
	s := &similar{width: max(b.Width, 1), height: max(b.Height, 1), weigh: func(near, difference float64) float64 {
		return lights[int(difference)+255] * near
	}}
	for v := range s.height {
		for u := range s.width {
			x, y := float64(u-s.width/2), float64(v-s.height/2)
			distance := math.Sqrt(x*x + y*y)
			s.near = append(s.near, density(float64(distance*distance), b.Distance))
		}
	}
	s.colors = newPlane(view, s.width/2, s.height/2, colors.Meter(view.Image()), func(v float64) float64 { return float64(raster.To8(float32(v))) })
	s.center, s.alpha = s.colors, s.colors
	return s.apply(view, o.Channels), nil
}

// Kuwahara removes noise and keeps the edges. Each pixel has four squares around it. The function uses the color of the square with the
// smallest differences.
//
// Parameters:
//   - m: the image. It does not change.
//   - radius: the size of the squares in pixels.
//   - sigma: the standard deviation of a blur before this operation.
//   - o: the settings.
func Kuwahara(m *raster.Image, radius, sigma float64, o Options) (*raster.Image, error) {
	if !(math.Abs(radius) < math.MaxInt16) {
		return nil, raster.ErrSize
	}
	size := int(max(radius, 0)) + 1
	before := m
	m, err := morphology.Blur(m, radius, sigma, o.around())
	if err != nil {
		return nil, err
	}
	view, err := transform.NewView(m, o.Virtual)
	if err != nil {
		return nil, err
	}
	m = view.Image()
	variances := spreads(view, size)
	o.Seed = nil
	result, err := move(m, m.Height(), o, func() place {
		return func(x, y int) (float64, float64, bool) {
			// The row of a plane has size-1 numbers before the first pixel.
			above, below := variances.row(y-size+1), variances.row(y)
			least, left, top := above[x], x-size+1, y-size+1
			for i, v := range [...]float64{above[x+size-1], below[x], below[x+size-1]} {
				if v < least {
					least, left, top = v, x, y
					switch i {
					case 0:
						top -= size - 1
					case 1:
						left -= size - 1
					}
				}
			}
			return float64(left) + float64(size)/2, float64(top) + float64(size)/2, false
		}
	})
	if err != nil {
		return nil, err
	}
	return result.SetMasks(nil, nil).Protect(before, o.Channels)
}

// spreads calculates the variance of the brightness in squares. The position of a number is the top left pixel of the square.
//
// Parameters:
//   - view: the image.
//   - size: the width and the height of the squares.
func spreads(view *transform.View, size int) *plane[float64] {
	m, border := view.Image(), size-1
	n, height := len(m.Channels()), m.Height()+border
	r, g, b := m.ColorOffsets()
	result := &plane[float64]{left: border, top: border, width: m.Width() + border}
	result.values = make([]float64, result.width*height)
	parallel.Rows(height, func(y, end int) {
		window := view.Window(-border, result.width+border, size)
		lights := make([]float64, size*size)
		for ; y < end; y++ {
			rows, out := window.Rows(y-border), result.row(y-border)
			for x := range out {
				red, green, blue := 0.0, 0.0, 0.0
				for i, row := range rows {
					for j := range size {
						p := row[(x+j)*n : (x+j+1)*n]
						red, green, blue = red+float64(p[r]), green+float64(p[g]), blue+float64(p[b])
						lights[i*size+j] = raster.Luma(p[r], p[g], p[b])
					}
				}
				count := float64(len(lights))
				mean := float64(0.212656*(red/count)) + float64(0.715158*(green/count)) + float64(0.072186*(blue/count))
				variance := 0.0
				for _, v := range lights {
					variance += float64((v - mean) * (v - mean))
				}
				out[x] = variance
			}
		}
	})
	return result
}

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

// Changed: ported to Go from SwirlImage, ImplodeImage and WaveImage in MagickCore/visual-effects.c and from SpreadImage in
// MagickCore/effect.c in ImageMagick 7.1.2-39.

// Package effects changes images for an artistic result, or removes noise from them.
package effects

import (
	"errors"
	"math"
	"sync/atomic"

	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/internal/random"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// ErrPosition tells that the program cannot calculate a color, because its position is too far from the image.
var ErrPosition = errors.New("the position is too far from the image")

// Options has the settings of the effects. The zero value has the usual settings. Each effect uses only some of them.
type Options struct {
	Channels      raster.Selection        // The channels that change.
	Virtual       transform.VirtualPixel  // The method for the positions outside of the image.
	Interpolation transform.Interpolation // The method for the positions between the pixels.
	Filter        transform.FilterOptions // The filter for a change of the size.
	Seed          *uint64                 // With the same number, the random numbers are always the same. With nil, they are different each time.
}

// place gives the position of a color in the image for a pixel of the result.
//
// Parameters:
//   - x, y: the pixel of the result.
//
// If the third value is true, the pixel does not move.
type place func(x, y int) (fromX, fromY float64, same bool)

// move makes an image from the colors at other positions of an image.
//
// Parameters:
//   - m: the image. It does not change.
//   - height: the height of the result. The width does not change.
//   - o: the settings.
//   - start: the function gives the calculation of the positions. Each goroutine calls it one time.
func move(m *raster.Image, height int, o Options, start func() place) (*raster.Image, error) {
	view, err := transform.NewView(m, o.Virtual)
	if err != nil {
		return nil, err
	}
	m = view.Image()
	result, err := m.NewLike(m.Width(), height)
	if err != nil {
		return nil, err
	}
	var failed atomic.Bool
	n := len(m.Channels())
	work := func(y, end int) {
		sampler, err := transform.NewSampler(m, o.Virtual, o.Interpolation)
		if err != nil {
			failed.Store(true)
			return
		}
		position := start()
		for ; y < end; y++ {
			row := result.Row(y)
			for x := range m.Width() {
				p := row[x*n : (x+1)*n]
				fromX, fromY, same := position(x, y)
				if same {
					copy(p, m.Row(y)[x*n:])
				} else if !sampler.Read(p, fromX, fromY) {
					failed.Store(true)
					return
				}
			}
		}
	}
	if o.Seed != nil { // One generator makes all numbers. Thus the result does not change with the number of processors.
		work(0, height)
	} else {
		parallel.Rows(height, work)
	}
	if failed.Load() {
		return nil, ErrPosition
	}
	return result, nil
}

// withBackground adds an alpha channel to an image if its background is transparent.
func withBackground(m *raster.Image) (*raster.Image, error) {
	return m.Direct(m.Background.Alpha != raster.Max, false)
}

// ellipse is the largest ellipse in an image. The calculations use a square, thus the ellipse is a circle there.
type ellipse struct {
	x, y           float64 // The center.
	scaleX, scaleY float64 // The size of the square divided by the size of the image.
	radius         float64
}

// newEllipse finds the ellipse of an image.
func newEllipse(m *raster.Image) ellipse {
	width, height := float64(m.Width()), float64(m.Height())
	e := ellipse{x: width / 2, y: height / 2, scaleX: 1, scaleY: 1}
	e.radius = max(e.x, e.y)
	if width > height {
		e.scaleY = width / height
	} else {
		e.scaleX = height / width
	}
	return e
}

// inside changes the positions in the ellipse of an image.
//
// Parameters:
//   - m: the image. It does not change.
//   - o: the settings.
//   - change: the function gets the distance of a pixel from the center, in the square. It returns the distance of the color.
func inside(m *raster.Image, o Options, change func(e *ellipse, x, y, squared float64) (fromX, fromY float64)) (*raster.Image, error) {
	m, err := withBackground(m)
	if err != nil {
		return nil, err
	}
	e := newEllipse(m)
	o.Seed = nil
	return move(m, m.Height(), o, func() place {
		return func(column, row int) (float64, float64, bool) {
			x, y := e.scaleX*(float64(column)-e.x), e.scaleY*(float64(row)-e.y)
			squared := float64(x*x) + float64(y*y)
			if squared >= e.radius*e.radius {
				return 0, 0, true
			}
			x, y = change(&e, x, y, squared)
			x, y = x+e.x, y+e.y
			return x, y, !(math.Abs(x) <= 1e9 && math.Abs(y) <= 1e9)
		}
	})
}

// Swirl turns the pixels around the center. The pixels near the center turn more than the others.
//
// Parameters:
//   - m: the image. It does not change.
//   - angle: the angle at the center in degrees.
//   - o: the settings.
func Swirl(m *raster.Image, angle float64, o Options) (*raster.Image, error) {
	angle = radians(angle)
	return inside(m, o, func(e *ellipse, x, y, squared float64) (float64, float64) {
		factor := 1 - math.Sqrt(squared)/e.radius
		sine, cosine := math.Sincos(angle * factor * factor)
		return (float64(cosine*x) - float64(sine*y)) / e.scaleX, (float64(sine*x) + float64(cosine*y)) / e.scaleY
	})
}

// Implode moves the pixels to the center.
//
// Parameters:
//   - m: the image. It does not change.
//   - amount: the strength. With a negative number, the pixels move away from the center.
//   - o: the settings.
func Implode(m *raster.Image, amount float64, o Options) (*raster.Image, error) {
	return inside(m, o, func(e *ellipse, x, y, squared float64) (float64, float64) {
		factor := 1.0
		if squared > 0 {
			factor = number.Pow(math.Sin(math.Pi*math.Sqrt(squared)*number.Reciprocal(e.radius)/2), -amount)
		}
		return factor * x * number.Reciprocal(e.scaleX), factor * y * number.Reciprocal(e.scaleY)
	})
}

// Wave moves the columns up and down along a sine wave. The result is higher than the image, and has the color of the background at the
// top and at the bottom.
//
// Parameters:
//   - m: the image. It does not change.
//   - amplitude: the largest distance in pixels.
//   - length: the length of one wave in pixels.
//   - o: the settings.
func Wave(m *raster.Image, amplitude, length float64, o Options) (*raster.Image, error) {
	m, err := withBackground(m)
	if err != nil {
		return nil, err
	}
	height := float64(m.Height()) + float64(2*math.Abs(amplitude))
	if !(height < math.MaxInt32) {
		return nil, raster.ErrSize
	}
	distances := make([]float32, m.Width())
	for x := range distances {
		distances[x] = float32(math.Abs(amplitude) + float64(amplitude*math.Sin(2*math.Pi*float64(x)*number.Reciprocal(length))))
	}
	background := m.Background
	if m.Space.IsGray() && o.Virtual != transform.VirtualBackground {
		gray := *m
		gray.Background = lastComponent(background)
		m = &gray
	}
	o.Virtual, o.Seed = transform.VirtualBackground, nil
	result, err := move(m, int(height), o, func() place {
		return func(x, y int) (float64, float64, bool) { return float64(x), float64(float32(y) - distances[x]), false }
	})
	if err != nil {
		return nil, err
	}
	result.Background = background
	return result, nil
}

// lastComponent returns the color that the C program uses outside of a gray image. It writes red, green and blue to the same sample.
func lastComponent(c raster.Color) raster.Color {
	c.Red, c.Green = c.Blue, c.Blue
	return c
}

// Spread gives each pixel the color at a random position near it.
//
// Parameters:
//   - m: the image. It does not change.
//   - radius: the largest distance in pixels.
//   - o: the settings.
func Spread(m *raster.Image, radius float64, o Options) (*raster.Image, error) {
	width := float64(lineWidth(radius, 0.5))
	return move(m, m.Height(), o, func() place {
		numbers := random.New(o.Seed)
		return func(x, y int) (float64, float64, bool) {
			fromX := float64(x) + float64(width*(numbers.Next()-0.5))
			fromY := float64(y) + float64(width*(numbers.Next()-0.5))
			return fromX, fromY, false
		}
	})
}

// radians changes an angle in degrees to an angle in radians.
func radians(angle float64) float64 { return math.Pi * angle / 180 }

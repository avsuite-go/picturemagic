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

// Changed: ported to Go from MagickCore/composite.c in ImageMagick 7.1.2-39.

package composite

import (
	"errors"
	"fmt"
	"math"
	"sync/atomic"

	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// errPosition is the error for a position that is too far from the image.
var errPosition = errors.New("a position is too far from the canvas")

// reader calculates the color for one pixel of [warp].
//
// Parameters:
//   - x, y: the position in the source.
//   - p: the color of the source.
//
// The second result is false if there is no color.
type reader func(x, y float64, p transform.Values) (transform.Values, bool)

// warp makes the image that [Blur], [Displace] and [Distort] put on the canvas. It has the size of the source, but its colors come
// from the canvas. The source selects the position or the area of each color.
//
// Parameters:
//   - canvas, source: the images.
//   - method: the method.
//   - o: the settings.
func warp(canvas, source *raster.Image, method Method, o *Options) (*raster.Image, error) {
	newReader, err := displacer(canvas, source, method, o)
	if method == Blur {
		newReader, err = blurrer(canvas, o)
	}
	if err != nil {
		return nil, err
	}
	result, err := canvas.NewLike(source.Width(), source.Height())
	if err != nil {
		return nil, err
	}
	l := newLayout(canvas, source, o)
	channels, n, size := result.Channels(), len(result.Channels()), len(source.Channels())
	top, bottom := l.rows()
	var failed atomic.Bool
	parallel.Rows(max(bottom-top, 0), func(first, end int) {
		read := newReader()
		for y := top - l.y + first; y < top-l.y+end; y++ {
			dst, src := result.Row(y), source.Row(y)
			for x := l.left - l.x; x < l.right-l.x; x++ {
				color, ok := read(float64(x), float64(y), l.values(src[x*size:]))
				if !ok {
					failed.Store(true)
					return
				}
				for i, c := range channels {
					dst[x*n+i] = float32(color[c])
				}
			}
		}
	})
	if failed.Load() {
		return nil, errPosition
	}
	return result, nil
}

// displacer returns the function that makes the readers of [Displace] and [Distort]. Red gives the horizontal position and green
// gives the vertical position. The middle of the range is no change.
//
// Parameters:
//   - canvas, source, method, o: refer to [warp].
func displacer(canvas, source *raster.Image, method Method, o *Options) (func() reader, error) {
	args, flags := geometry.Parse(o.Args)
	sizeX, sizeY := float64(source.Width()-1), float64(source.Height()-1)
	startX, startY := float64(o.X), float64(o.Y) // The origin of the positions in the arguments.
	if flags.Has(geometry.Exact) {
		sizeX, sizeY = float64(canvas.Width()-1), float64(canvas.Height()-1)
		startX, startY = 0, 0
	}
	scaleX, scaleY := sizeX/2, sizeY/2
	if flags.Has(geometry.HasWidth | geometry.HasHeight) {
		scaleX, scaleY = args.Rho, args.Sigma
		if flags.Has(geometry.Percent) {
			scaleX, scaleY = scaleX*(sizeX/200), scaleY*(sizeY/200)
		}
		if !flags.Has(geometry.HasHeight) {
			scaleY = scaleX
		}
	}
	middleX, middleY := float64(o.X), float64(o.Y)
	if method == Distort {
		middleX, middleY = startX+sizeX/2, startY+sizeY/2
		if flags.Has(geometry.HasX) {
			middleX = startX + args.Xi
		}
		if flags.Has(geometry.HasY) {
			middleY = startY + args.Psi
		}
	}
	if _, err := transform.NewSampler(canvas, o.Virtual, o.Interpolation); err != nil {
		return nil, err
	}
	const middle = (raster.Max + 1.0) / 2
	return func() reader {
		colors, _ := transform.NewSampler(canvas, o.Virtual, o.Interpolation)
		return func(x, y float64, p transform.Values) (transform.Values, bool) {
			if method == Distort {
				x, y = 0, 0 // The positions do not depend on the pixel.
			}
			c, ok := colors.At(float64(scaleX*(p[raster.Red]-middle))/middle+middleX+x, float64(scaleY*(p[raster.Green]-middle))/middle+middleY+y)
			c[raster.Alpha] = raster.Max * (unit * c[raster.Alpha]) * (unit * p[raster.Alpha])
			return c, ok
		}
	}, nil
}

// blurrer returns the function that makes the readers of [Blur]. Red gives the width of the area, green gives its height, and blue
// gives its angle.
//
// Parameters:
//   - canvas, o: refer to [warp].
func blurrer(canvas *raster.Image, o *Options) (func() reader, error) {
	args, flags := geometry.Parse(o.Args)
	if !flags.Has(geometry.HasWidth) {
		return nil, fmt.Errorf("%v: %q: %w", Blur, o.Args, geometry.ErrInvalid)
	}
	// The usual sigma of the filter is 0.5, thus the area is two times as large as the argument.
	width, height := 2*args.Rho, 2*args.Rho
	if flags.Has(geometry.HasHeight) {
		height = 2 * args.Sigma
	}
	var start, change float64
	if flags.Has(geometry.HasX) {
		start = math.Pi * args.Xi / 180
	}
	if flags.Has(geometry.HasY) {
		change = math.Pi*args.Psi/180 - math.Pi*args.Xi/180
	}
	filter := o.Filter
	filter.Filter = transform.FilterGaussian
	newSampler, err := transform.NewAreaSampler(canvas, o.Virtual, o.Interpolation, filter)
	if err != nil {
		return nil, err
	}
	return func() reader {
		colors := newSampler()
		angle := math.NaN()
		var sin, cos float64
		return func(x, y float64, p transform.Values) (transform.Values, bool) {
			next := start
			if math.Abs(change) > epsilon {
				next += float64(change * unit * p[raster.Blue])
			}
			if next != angle {
				angle = next
				sin, cos = number.SinCos(angle)
			}
			red, green := p[raster.Red], p[raster.Green]
			colors.Scale(width*cos*unit*red, -height*sin*unit*green, width*sin*unit*red, height*cos*unit*green)
			return colors.At(float64(o.X)+x, float64(o.Y)+y)
		}
	}, nil
}

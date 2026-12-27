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

// Changed: ported to Go from the function DrawGradientImage of MagickCore/draw.c in ImageMagick 7.1.2-39.

// Package gradient paints areas whose color changes from place to place.
//
// [New] calculates the usual gradient for an image. [Gradient.Paint] paints it. A caller can also set all fields of [Gradient].
package gradient

import (
	"cmp"
	"errors"
	"math"
	"slices"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
)

// These are the errors of [Gradient.Paint].
var (
	ErrStops  = errors.New("the gradient has no colors")
	ErrBounds = errors.New("the area of the gradient is not in the image")
)

// Kind is the shape of a gradient.
type Kind uint8

// These are the values of [Kind].
const (
	Linear Kind = iota // The color changes along a line.
	Radial             // The color changes from the center of an ellipse to its edge.
)

// Spread selects the colors before the first and after the last stop.
type Spread uint8

// These are the values of [Spread].
const (
	Pad     Spread = iota // The color of the nearest stop.
	Reflect               // The gradient again, with each second copy in the opposite direction.
	Repeat                // The gradient again.
)

// Stop is a color at a position of a gradient. The offset is 0 at the start and 1 at the end.
type Stop struct {
	Offset float64
	Color  colors.Spec
}

// Point is a position in an image, in pixels.
type Point struct{ X, Y float64 }

// Gradient tells how the color changes.
type Gradient struct {
	Kind   Kind
	Spread Spread
	Stops  []Stop
	Bounds geometry.Rect // The area to paint.

	From, To Point // The line of a linear gradient.

	Center Point   // The center of the ellipse of a radial gradient.
	Radii  Point   // The radii of the ellipse.
	Radius float64 // The radius for [Repeat], which uses a circle.
	Angle  float64 // The rotation of the ellipse in degrees.
}

// Paint puts the gradient on the image. The colors of the image stay visible behind transparent colors.
//
// Parameters:
//   - m: the image. It changes. It must not have a palette.
func (g *Gradient) Paint(m *raster.Image) error {
	b := g.Bounds
	switch {
	case len(g.Stops) == 0:
		return ErrStops
	case b.X < 0 || b.Y < 0 || b.Width > m.Width()-b.X || b.Height > m.Height()-b.Y:
		return ErrBounds
	}
	p := newPainter(g)
	n, alpha, black := len(m.Channels()), m.Offset(raster.Alpha), m.Offset(raster.Black)
	red, green, blue := m.ColorOffsets()
	parallel.Rows(b.Height, func(y, end int) {
		for ; y < end; y++ {
			offset := p.start(b.Y + y)
			row := m.Row(b.Y + y)[b.X*n:]
			for x := range b.Width {
				var top Color
				top, offset = p.color(b.X+x, b.Y+y, offset)
				q := row[x*n : (x+1)*n]
				below := Color{float64(q[red]), float64(q[green]), float64(q[blue]), 0, raster.Max}
				if black >= 0 {
					below[raster.Black] = float64(q[black])
				}
				if alpha >= 0 {
					below[raster.Alpha] = float64(q[alpha])
				}
				mix := newMixture(top[raster.Alpha], below[raster.Alpha])
				// The three positions are the same in a gray image. As in ImageMagick, it then gets the blue component.
				q[red] = float32(mix.apply(top[0], below[0]))
				q[green] = float32(mix.apply(top[1], below[1]))
				q[blue] = float32(mix.apply(top[2], below[2]))
				if black >= 0 {
					q[black] = float32(mix.apply(top[3], below[3]))
				}
				if alpha >= 0 {
					q[alpha] = float32(mix.alpha())
				}
			}
		}
	})
	return nil
}

// painter calculates the colors of a gradient.
type painter struct {
	Gradient
	stops          []Stop
	colors         []Color
	alongX, alongY float64 // The direction of the line of a linear gradient.
	length         float64 // The length of the line.
	scale          float64 // The factor that changes a distance to an offset. [Repeat] does not use it.
	period         float64 // The distance after which [Repeat] starts again.
	sin, cos       float64 // The rotation of the ellipse.
	scaleX, scaleY float64 // The factors for the radii of the ellipse.
	startX, startY int     // The pixel at the start of the line. It has the offset of the pixel before it.
}

// newPainter prepares the values that are the same for all pixels.
func newPainter(g *Gradient) *painter {
	p := &painter{Gradient: *g, stops: slices.Clone(g.Stops)}
	slices.SortStableFunc(p.stops, func(a, b Stop) int {
		if math.Abs(a.Offset-b.Offset) <= epsilon {
			return 0
		}
		return cmp.Compare(a.Offset, b.Offset)
	})
	for _, s := range p.stops {
		p.colors = append(p.colors, NewColor(s.Color.Color))
	}
	p.alongX, p.alongY = g.To.X-g.From.X, g.To.Y-g.From.Y
	p.length = math.Sqrt(float64(p.alongX*p.alongX) + float64(p.alongY*p.alongY))
	p.scale, p.period = number.Reciprocal(p.length), p.length
	if g.Kind == Radial {
		p.scale, p.period = 1, g.Radius
	}
	p.sin, p.cos = number.SinCos(math.Pi * g.Angle / 180)
	p.scaleX, p.scaleY = number.Reciprocal(g.Radii.X), number.Reciprocal(g.Radii.Y)
	p.startX, p.startY = int(math.Ceil(g.From.X-0.5)), int(math.Ceil(g.From.Y-0.5))
	return p
}

// epsilon is the largest difference between two offsets that are the same.
const epsilon = 1e-12

// start returns the offset for a pixel at the left side of the image.
//
// Parameters:
//   - y: the row.
func (p *painter) start(y int) float64 { return p.distance(0, y) * p.scale }

// distance returns the distance of a pixel from the start of the gradient. For a linear gradient and for [Repeat], the unit is one
// pixel. For the other radial gradients, the value is 1 at the edge of the ellipse.
//
// Parameters:
//   - column, row: the position of the pixel.
func (p *painter) distance(column, row int) float64 {
	x, y := float64(column), float64(row)
	if p.Kind == Linear {
		x, y = x-p.From.X, y-p.From.Y
		length := math.Sqrt(float64(x*x) + float64(y*y))
		return number.Reciprocal(p.length*length) * (float64(p.alongX*x) + float64(p.alongY*y)) * length
	}
	x, y = x-p.Center.X, y-p.Center.Y
	if p.Spread != Repeat {
		x, y = (float64(x*p.cos)+float64(y*p.sin))*p.scaleX, (float64(x*p.sin)-float64(y*p.cos))*p.scaleY
	}
	return math.Sqrt(float64(x*x) + float64(y*y))
}

// color returns the color of a pixel, and its offset.
//
// Parameters:
//   - x, y: the position of the pixel.
//   - offset: the offset of the pixel before it.
func (p *painter) color(x, y int, offset float64) (Color, float64) {
	first := x == p.startX && y == p.startY
	if !first {
		offset = p.distance(x, y)
	}
	switch p.Spread {
	case Reflect:
		if !first {
			offset *= p.scale
		}
		offset = math.Abs(offset)
		if part := math.Mod(offset, 1); math.Mod(offset, 2) >= 1 {
			offset = 1 - part
		} else {
			offset = part
		}
	case Repeat:
		if !first {
			place := math.Mod(offset, p.period)
			if place < 0 {
				place = p.period - math.Mod(-place, p.period)
			}
			offset = number.Reciprocal(p.period) * place
			// The last pixel before a new copy is a mixture of the last and the first color.
			if place+1 > p.period && (place < p.period || p.Kind == Radial) && p.between(offset) {
				return p.mix(0, len(p.stops)-1, p.period-place), offset
			}
		}
	default:
		if !first {
			offset *= p.scale
		}
		if offset < 0 {
			return p.colors[0], offset
		}
		if offset > 1 && p.next(offset) > 0 {
			return p.colors[len(p.colors)-1], offset
		}
	}
	next := p.next(offset)
	switch next {
	case 0:
		return p.colors[0], offset
	case len(p.stops):
		return p.colors[next-1], offset
	}
	from := p.stops[next-1].Offset
	return p.mix(next-1, next, (offset-from)/(p.stops[next].Offset-from)), offset
}

// next returns the position of the first stop after an offset, or the number of stops.
func (p *painter) next(offset float64) int {
	for i := range p.stops {
		if offset < p.stops[i].Offset {
			return i
		}
	}
	return len(p.stops)
}

// between tells if an offset is between two stops.
func (p *painter) between(offset float64) bool {
	next := p.next(offset)
	return next > 0 && next < len(p.stops)
}

// mix returns a mixture of the colors of two stops.
//
// Parameters:
//   - i, j: the positions of the stops.
//   - part: the part of the second color, from 0 to 1.
func (p *painter) mix(i, j int, part float64) Color {
	a, b := &p.colors[i], &p.colors[j]
	first, second := unit*((1-part)*a[raster.Alpha]), unit*(part*b[raster.Alpha])
	alpha := limit(first + second)
	factor := number.Reciprocal(alpha)
	var c Color
	for k := range raster.Alpha {
		c[k] = factor * (float64(first*a[k]) + float64(second*b[k]))
	}
	if p.stops[j].Color.Space != raster.CMYK {
		c[raster.Black] = 0
	}
	c[raster.Alpha] = raster.Max * alpha
	return c
}

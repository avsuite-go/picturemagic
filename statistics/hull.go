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

// Changed: ported to Go from MagickCore/attribute.c in ImageMagick 7.1.2-39.

package statistics

import (
	"math"

	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/raster"
)

// Hull returns the corners of the smallest shape without dents around the pixels of a mask. The first corner is also the last one.
//
// Parameters:
//   - width, height: the size of the mask.
//   - inside: tells if a pixel is a part of the shape.
func Hull(width, height int, inside func(x, y int) bool) []raster.Point {
	var points []raster.Point
	for y := range height {
		// The pixels between the first and the last pixel of a row are never a corner.
		first, last := -1, -1
		for x := range width {
			if inside(x, y) {
				if first < 0 {
					first = x
				}
				last = x
			}
		}
		if first >= 0 {
			points = append(points, raster.Point{X: float64(first), Y: float64(y)})
		}
		if last > first {
			points = append(points, raster.Point{X: float64(last), Y: float64(y)})
		}
	}
	// Each side is a chain that always turns in the same direction.
	var chain []raster.Point
	add := func(start int, p raster.Point) {
		for len(chain) >= start+2 && !left(chain[len(chain)-2], chain[len(chain)-1], p) {
			chain = chain[:len(chain)-1]
		}
		chain = append(chain, p)
	}
	for _, p := range points {
		add(0, p)
	}
	start := len(chain) - 1
	for i := len(points) - 2; i >= 0; i-- {
		add(start, points[i])
	}
	return chain
}

// left tells if the way from a to b and then to c turns in the positive direction.
func left(a, b, c raster.Point) bool {
	return float64((b.X-a.X)*(c.Y-a.Y))-float64((b.Y-a.Y)*(c.X-a.X)) > 0
}

// edge is a straight line through two points.
type edge struct{ from, to raster.Point }

// position returns the distance of a point along the line, and the distance to the side of the line. The distances are infinite if the
// line has no length.
func (l edge) position(p raster.Point) (along, side float64) {
	dx, dy, x, y := l.to.X-l.from.X, l.to.Y-l.from.Y, p.X-l.from.X, p.Y-l.from.Y
	length := math.Hypot(dx, dy)
	length = math.Sqrt(float64(length * length)) // As in ImageMagick. The last digit can be different.
	if length*length < epsilon {
		return math.Inf(1), math.Inf(1)
	}
	return (float64(dx*x) + float64(y*dy)) / length, (float64(dx*y) - float64(x*dy)) / length
}

// Box is a rectangle around a shape. It can have an angle.
type Box struct {
	Corners             []raster.Point
	Area, Width, Height float64
	From, To            raster.Point // A side of the shape that is on a side of the rectangle.
	Opposite            raster.Point // The corner of the shape on the opposite side.
}

// SmallestBox returns the rectangle with the smallest area around a shape. The result is nil if there is no such rectangle.
//
// Parameters:
//   - hull: the corners of the shape, from [Hull].
//   - limit: the function ignores rectangles with an area of this size or larger.
func SmallestBox(hull []raster.Point, limit float64) *Box {
	var best *Box
	var side, high float64
	for i, from := range hull {
		l := edge{from, hull[(i+1)%len(hull)]}
		box := &Box{Width: -1, From: l.from, To: l.to}
		distance, low, top := 0.0, 0.0, 0.0
		for _, p := range hull {
			along, d := l.position(p)
			if math.Abs(d) > box.Width {
				box.Width, box.Opposite, distance = math.Abs(d), p, d
			}
			low, top = min(low, along), max(top, along)
		}
		box.Height = top - low
		if box.Area = box.Width * box.Height; box.Area < limit {
			best, limit, side, high = box, box.Area, distance, top
		}
	}
	if best == nil {
		return nil
	}
	angle := math.Atan2(best.To.Y-best.From.Y, best.To.X-best.From.X)
	// move returns the point at a distance from the last corner.
	move := func(p raster.Point, angle, distance float64) raster.Point {
		return raster.Point{X: p.X + float64(math.Cos(angle)*distance), Y: p.Y + float64(math.Sin(angle)*distance)}
	}
	best.Corners = []raster.Point{move(best.From, angle, high)}
	for _, step := range []struct{ angle, distance float64 }{
		{angle + math.Pi/2, side}, {angle, -best.Height}, {angle + math.Pi/2, -side},
	} {
		p := move(best.Corners[len(best.Corners)-1], step.angle, step.distance)
		best.Corners = append(best.Corners, raster.Point{X: math.Floor(p.X + 0.5), Y: math.Floor(p.Y + 0.5)})
	}
	return best
}

// Angle returns the angle of the side after the corner that is nearest to the position 0,0. The unit is a degree.
func (b *Box) Angle() float64 {
	nearest := 0
	for i, p := range b.Corners {
		if math.Hypot(p.X, p.Y) < math.Hypot(b.Corners[nearest].X, b.Corners[nearest].Y) {
			nearest = i
		}
	}
	p, q := b.Corners[nearest], b.Corners[(nearest+1)%len(b.Corners)]
	return 180 * math.Atan2(q.Y-p.Y, q.X-p.X) / math.Pi
}

// Upright moves the rectangle to the position 0,0, and returns its angle to a page.
//
// Parameters:
//   - landscape: the long side of the page is horizontal.
//   - portrait: the long side of the page is vertical.
func (b *Box) Upright(landscape, portrait bool) float64 {
	corners := b.Corners
	left, top := corners[0].X, corners[0].Y
	for _, p := range corners {
		left, top = min(left, p.X), min(top, p.Y)
	}
	for i := range corners {
		corners[i].X -= left
		corners[i].Y -= top
	}
	var side raster.Point // The side that is nearest to the position 0,0.
	least := 0.0
	for i, p := range corners {
		q := corners[(i+1)%len(corners)]
		dx, dy := q.X-p.X, q.Y-p.Y
		slope := dy * number.Reciprocal(dx)
		start := q.Y - float64(slope*p.X)
		d := math.Abs((float64(slope*p.X) - p.Y + start) * number.Reciprocal(math.Sqrt(float64(slope*slope)+1)))
		if i == 0 || d < least {
			least, side = d, raster.Point{X: dx, Y: dy}
		}
	}
	angle := 180 * math.Atan(side.Y*number.Reciprocal(side.X)) / math.Pi
	length := math.Hypot(side.X, side.Y)
	long, short := math.Abs(max(b.Width, b.Height)-length), math.Abs(length-min(b.Width, b.Height))
	const quarter = 90
	switch {
	case landscape && long > short && angle < 0, portrait && long < short && angle >= 0:
		angle += quarter
	case landscape && long > short, portrait && long < short:
		angle -= quarter
	}
	return angle
}

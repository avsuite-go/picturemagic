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

package metafile

import (
	"math"
	"strconv"
	"strings"

	"github.com/avsuite-go/picturemagic/draw"
)

// part is a line or a curve of an outline. A line has one point, which is its end. A curve has two control points and its end.
type part []draw.Point

// contour is a sequence of lines and curves.
type contour struct {
	start  draw.Point
	parts  []part
	closed bool
}

// outline is a shape with one or more contours. Its positions are those on the image.
type outline []contour

// current returns the last contour. If there is none, or if it is closed, the function starts one.
//
// Parameters:
//   - start: the start of a new contour.
func (o *outline) current(start draw.Point) *contour {
	if n := len(*o); n == 0 || (*o)[n-1].closed {
		*o = append(*o, contour{start: start})
	}
	return &(*o)[len(*o)-1]
}

// polygon returns an outline with straight lines.
//
// Parameters:
//   - points: the corners.
//   - closed: adds a line from the last corner to the first one.
func polygon(points []draw.Point, closed bool) outline {
	if len(points) == 0 {
		return nil
	}
	c := contour{start: points[0], closed: closed}
	for _, p := range points[1:] {
		c.parts = append(c.parts, part{p})
	}
	return outline{c}
}

// apply returns the outline after a change of all positions.
func (o outline) apply(a draw.Affine) outline {
	result := make(outline, len(o))
	for i, c := range o {
		result[i] = contour{start: a.Apply(c.start), closed: c.closed, parts: make([]part, len(c.parts))}
		for j, old := range c.parts {
			fresh := make(part, len(old))
			for k, p := range old {
				fresh[k] = a.Apply(p)
			}
			result[i].parts[j] = fresh
		}
	}
	return result
}

// each calls a function for all positions.
func (o outline) each(f func(p draw.Point)) {
	for _, c := range o {
		f(c.start)
		for _, part := range c.parts {
			for _, p := range part {
				f(p)
			}
		}
	}
}

// number returns the text of a number with three decimal places.
func number(v float64) string {
	const largest = 1e7
	if math.IsNaN(v) {
		v = 0
	}
	return strconv.FormatFloat(math.Round(min(max(v, -largest), largest)*1000)/1000, 'f', -1, 64)
}

// position returns the text of a position.
func position(p draw.Point) string { return number(p.X) + "," + number(p.Y) }

// text returns the outline in the language of the command "path".
func (o outline) text() string {
	var b strings.Builder
	for _, c := range o {
		b.WriteString("M" + position(c.start))
		for _, part := range c.parts {
			letter := "L"
			if len(part) == 3 {
				letter = "C"
			}
			for _, p := range part {
				b.WriteString(letter + position(p))
				letter = " "
			}
		}
		if c.closed {
			b.WriteString("Z")
		}
	}
	return b.String()
}

// flat returns the corners of each contour, with short lines in place of the curves.
func (o outline) flat() (polygons [][]draw.Point) {
	const steps = 16
	for _, c := range o {
		points := []draw.Point{c.start}
		for _, part := range c.parts {
			if len(part) != 3 {
				points = append(points, part...)
				continue
			}
			p := points[len(points)-1]
			for i := range steps {
				t := float64(i+1) / steps
				u := 1 - t
				mix := func(a, b, c, d float64) float64 {
					return float64(u*u*u*a) + float64(3*u*u*t*b) + float64(3*u*t*t*c) + float64(t*t*t*d)
				}
				points = append(points, draw.Point{X: mix(p.X, part[0].X, part[1].X, part[2].X), Y: mix(p.Y, part[0].Y, part[1].Y, part[2].Y)})
			}
		}
		polygons = append(polygons, points)
	}
	return polygons
}

// rectangle is an area with sides that are parallel to the axes.
type rectangle struct{ left, top, right, bottom float64 }

// newRectangle returns the area between two opposite corners.
func newRectangle(a, b draw.Point) rectangle {
	return rectangle{min(a.X, b.X), min(a.Y, b.Y), max(a.X, b.X), max(a.Y, b.Y)}
}

// corners returns the corners in the sequence of an outline.
func (r rectangle) corners() []draw.Point {
	return []draw.Point{{X: r.left, Y: r.top}, {X: r.right, Y: r.top}, {X: r.right, Y: r.bottom}, {X: r.left, Y: r.bottom}}
}

// include makes the area larger, so that a position is in it.
func (r *rectangle) include(p draw.Point) {
	r.left, r.top, r.right, r.bottom = min(r.left, p.X), min(r.top, p.Y), max(r.right, p.X), max(r.bottom, p.Y)
}

// without returns four areas that together are all positions outside of the rectangle.
func (r rectangle) without() []rectangle {
	return []rectangle{{-far, -far, far, r.top}, {-far, r.bottom, far, far}, {-far, r.top, r.left, r.bottom}, {r.right, r.top, far, r.bottom}}
}

// far is a distance that is outside of all images.
const far = 1e6

// cut returns the part of a polygon that is in the rectangle. The method is that of Sutherland and Hodgman: each side cuts the result of
// the side before it.
func (r rectangle) cut(points []draw.Point) []draw.Point {
	for _, side := range []func(p draw.Point) float64{ // The distance from a side is negative outside of the area.
		func(p draw.Point) float64 { return p.X - r.left }, func(p draw.Point) float64 { return r.right - p.X },
		func(p draw.Point) float64 { return p.Y - r.top }, func(p draw.Point) float64 { return r.bottom - p.Y },
	} {
		if len(points) == 0 {
			break
		}
		var result []draw.Point
		last := points[len(points)-1]
		for _, p := range points {
			a, b := side(last), side(p)
			if a >= 0 != (b >= 0) {
				t := a / (a - b)
				result = append(result, draw.Point{X: last.X + float64(t*(p.X-last.X)), Y: last.Y + float64(t*(p.Y-last.Y))})
			}
			if b >= 0 {
				result = append(result, p)
			}
			last = p
		}
		points = result
	}
	return points
}

// clip is the area where a file can draw.
type clip struct {
	polygons [][]draw.Point // The value nil tells that there is no limit.
	winding  bool           // The rule for polygons that cross themselves.
}

// intersect returns the area that is also in one of the rectangles, which have no common positions.
func (c clip) intersect(list []rectangle) clip {
	if c.polygons == nil {
		c.polygons = [][]draw.Point{{{X: -far, Y: -far}, {X: far, Y: -far}, {X: far, Y: far}, {X: -far, Y: far}}}
	}
	result := clip{polygons: [][]draw.Point{}, winding: c.winding}
	for _, r := range list {
		for _, p := range c.polygons {
			if p = r.cut(p); len(p) > 2 {
				result.polygons = append(result.polygons, p)
			}
		}
	}
	return result
}

// boxes returns the box around each polygon.
func (c clip) boxes() []rectangle {
	var result []rectangle
	for _, points := range c.polygons {
		if len(points) == 0 {
			continue
		}
		r := newRectangle(points[0], points[0])
		for _, p := range points[1:] {
			r.include(p)
		}
		result = append(result, r)
	}
	return result
}

// isSimple tells if all polygons are rectangles.
func (c clip) isSimple() bool {
	for _, p := range c.polygons {
		if len(p) != 4 || p[0].Y != p[1].Y || p[1].X != p[2].X || p[2].Y != p[3].Y || p[3].X != p[0].X {
			return false
		}
	}
	return true
}

// and returns the area that is in two clips. If the two clips are not simple, the function uses the boxes around the polygons of one of
// them.
func (c clip) and(other clip) clip {
	switch {
	case c.polygons == nil:
		return other
	case other.polygons == nil:
		return c
	case c.isSimple():
		return other.intersect(c.boxes())
	}
	return c.intersect(other.boxes())
}

// arc returns the curves for a part of an ellipse.
//
// Parameters:
//   - center, radius: the ellipse.
//   - from, to: the angles in radians. The angle increases from the x axis to the y axis.
func arc(center, radius draw.Point, from, to float64) contour {
	at := func(angle, r, side float64) draw.Point { // The position beside the ellipse in the direction of the curve.
		sin, cos := math.Sincos(angle)
		return draw.Point{X: center.X + float64(radius.X*(float64(cos*r)-float64(sin*side))),
			Y: center.Y + float64(radius.Y*(float64(sin*r)+float64(cos*side)))}
	}
	c := contour{start: at(from, 1, 0)}
	count := max(math.Ceil(math.Abs(to-from)/(math.Pi/2)-1e-9), 1)
	step := (to - from) / count
	distance := 4.0 / 3.0 * math.Tan(step/4)
	for i := range int(count) {
		a := from + float64(step*float64(i))
		b := a + step
		c.parts = append(c.parts, part{at(a, 1, distance), at(b, 1, -distance), at(b, 1, 0)})
	}
	return c
}

// roundRectangle returns a rectangle with round corners.
//
// Parameters:
//   - r: the area.
//   - x, y: the radius of the corners.
func roundRectangle(r rectangle, x, y float64) outline {
	x, y = min(math.Abs(x), (r.right-r.left)/2), min(math.Abs(y), (r.bottom-r.top)/2)
	if x == 0 || y == 0 {
		return polygon(r.corners(), true)
	}
	result := contour{closed: true}
	radius := draw.Point{X: x, Y: y}
	for i, center := range (rectangle{r.left + x, r.top + y, r.right - x, r.bottom - y}).corners() {
		angle := float64(i+2) * (math.Pi / 2)
		corner := arc(center, radius, angle, angle+math.Pi/2)
		if i == 0 {
			result.start = corner.start
		} else {
			result.parts = append(result.parts, part{corner.start})
		}
		result.parts = append(result.parts, corner.parts...)
	}
	return outline{result}
}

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

// Changed: ported to Go from the function GradientImage of MagickCore/paint.c in ImageMagick 7.1.2-39.

package gradient

import (
	"math"
	"strings"

	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/raster"
)

// New returns a gradient for a full image. The usual linear gradient goes from the top to the bottom. The caller must add the stops.
//
// Parameters:
//   - kind: the shape.
//   - width, height: the size of the image.
//   - settings: the settings that change the usual gradient. Their names are "gradient:angle", "gradient:bounding-box",
//     "gradient:center", "gradient:direction", "gradient:extent", "gradient:radii" and "gradient:vector".
func New(kind Kind, width, height int, settings *raster.Properties) *Gradient {
	right, bottom := float64(width-1), float64(height-1)
	g := &Gradient{Kind: kind, Bounds: geometry.Rect{Width: width, Height: height}, To: Point{right, bottom}}
	get := func(name string) (string, bool) { return settings.Get("gradient:" + name) }
	if text, found := get("bounding-box"); found {
		geometry.Absolute(text, &g.Bounds)
	}
	direction, hasDirection := get("direction")
	if hasDirection {
		g.direct(direction, right, bottom)
	}
	angle, hasAngle := get("angle")
	g.Angle, _ = number.Parse(angle)
	vector, hasVector := get("vector")
	scan(vector, &g.From.X, &g.From.Y, &g.To.X, &g.To.Y)
	extent, hasExtent := get("extent")
	if kind == Linear && g.To.Y != 0 && !hasDirection && !hasAngle && !hasVector && !hasExtent {
		g.To.X = 0
	}
	g.Center = Point{g.To.X / 2, g.To.Y / 2}
	text, _ := get("center")
	scan(text, &g.Center.X, &g.Center.Y)
	if kind == Linear && hasAngle {
		g.turn(right, bottom)
	}
	g.Radii = radii(extent, right, bottom)
	text, _ = get("radii")
	scan(text, &g.Radii.X, &g.Radii.Y)
	g.Radius = max(g.Radii.X, g.Radii.Y)
	return g
}

// direct lets the line go to a side or to a corner of the image.
//
// Parameters:
//   - name: the name of the gravity for the end of the line.
//   - right, bottom: the position of the last pixel.
func (g *Gradient) direct(name string, right, bottom float64) {
	direction, _ := geometry.ParseGravity(name)
	from, to := Point{}, Point{}
	switch direction {
	case geometry.NorthWest, geometry.West, geometry.SouthWest:
		from.X = right
	case geometry.NorthEast, geometry.East, geometry.SouthEast:
		to.X = right
	case geometry.North, geometry.South:
	default:
		return
	}
	switch direction {
	case geometry.NorthWest, geometry.North, geometry.NorthEast:
		from.Y = bottom
	case geometry.SouthWest, geometry.South, geometry.SouthEast:
		to.Y = bottom
	}
	g.From, g.To = from, to
}

// turn calculates the line for [Gradient.Angle]. The colors of the two stops are then in the corners of the image, as in CSS.
//
// Parameters:
//   - right, bottom: the position of the last pixel.
func (g *Gradient) turn(right, bottom float64) {
	sin, cos := number.SinCos(math.Pi * (g.Angle - 90) / 180)
	distance := math.Abs(right*cos) + math.Abs(bottom*sin)
	x, y := float64(distance*cos), float64(distance*sin)
	g.From, g.To = Point{0.5 * (right - x), 0.5 * (bottom - y)}, Point{0.5 * (right + x), 0.5 * (bottom + y)}
}

// radii returns the radii for the setting "gradient:extent".
//
// Parameters:
//   - extent: the value of the setting.
//   - right, bottom: the position of the last pixel.
func radii(extent string, right, bottom float64) Point {
	radius := max(right, bottom) / 2
	switch strings.ToLower(extent) {
	case "diagonal":
		radius = math.Sqrt(float64(right*right)+float64(bottom*bottom)) / 2
	case "ellipse":
		return Point{right / 2, bottom / 2}
	case "minimum":
		radius = min(right, bottom) / 2
	}
	return Point{radius, radius}
}

// scan reads numbers with commas or spaces between them. It stops at the first error, and does not change the other values.
//
// Parameters:
//   - text: the numbers.
//   - values: the destinations.
func scan(text string, values ...*float64) {
	for _, value := range values {
		v, length := number.Parse(text)
		if length == 0 {
			return
		}
		*value = v
		rest := strings.TrimLeft(text[length:], " ,")
		if len(rest) == len(text)-length {
			return
		}
		text = rest
	}
}

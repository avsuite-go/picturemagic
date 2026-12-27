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

// Changed: ported to Go from RenderMVGContent in MagickCore/draw.c in ImageMagick 7.1.2-39.

package draw

import (
	"math"
	"strings"

	"github.com/avsuite-go/picturemagic/composite"
)

// shapes has the commands that draw something.
var shapes map[string]func(i *interpreter) error

// init makes the table. The functions use the table, thus a simple variable is not possible.
func init() {
	shapes = map[string]func(i *interpreter) error{
		"point":     point,
		"line":      outline(2, 2, func(p []Point, _ string) (*shape, error) { return single(false, p...), nil }),
		"rectangle": outline(2, 2, func(p []Point, _ string) (*shape, error) { return rectangle(p[0], p[1]), nil }),
		"roundrectangle": outline(3, 3, func(p []Point, _ string) (*shape, error) {
			if p[2].X < 0 || p[2].Y < 0 || p[1].X < p[0].X || p[1].Y < p[0].Y {
				return nil, ErrSyntax
			}
			return roundRectangle(p[0], p[1], p[2])
		}),
		"arc": outline(3, 3, func(p []Point, _ string) (*shape, error) {
			center := Point{0.5 * (p[1].X + p[0].X), 0.5 * (p[1].Y + p[0].Y)}
			return arc(center, Point{math.Abs(center.X - p[0].X), math.Abs(center.Y - p[0].Y)}, p[2])
		}),
		"ellipse": outline(3, 3, func(p []Point, _ string) (*shape, error) {
			if p[1].X < 0 || p[1].Y < 0 {
				return nil, ErrSyntax
			}
			return arc(p[0], p[1], p[2])
		}),
		"circle": outline(2, 2, func(p []Point, _ string) (*shape, error) {
			radius := math.Hypot(p[1].X-p[0].X, p[1].Y-p[0].Y)
			return arc(p[0], Point{radius, radius}, Point{0, 360})
		}),
		"polyline": outline(1, maxPoints, func(p []Point, _ string) (*shape, error) {
			s := single(false, p...)
			s.flat = true
			return s, nil
		}),
		"polygon": outline(3, maxPoints, func(p []Point, _ string) (*shape, error) {
			s := single(true, append(p, p[0])...)
			s.filled = len(s.points)
			return s, nil
		}),
		"bezier": outline(3, maxPoints, func(p []Point, _ string) (*shape, error) {
			s := &shape{}
			err := s.bezier(p...)
			s.parts = []part{{points: len(s.points)}}
			return s, err
		}),
		"path":  outline(0, maxPoints, func(_ []Point, text string) (*shape, error) { return path(text) }),
		"color": func(i *interpreter) error { return pixels(i, false) },
		"alpha": func(i *interpreter) error { return pixels(i, true) },
		"image": image,
		"text":  text,
	}
}

// arc returns the shape of a part of an ellipse.
//
// Parameters:
//   - center, radii: the center and the two radii.
//   - angles: the angles of the start and of the end in degrees.
func arc(center, radii, angles Point) (*shape, error) {
	s := &shape{}
	err := s.ellipse(center, radii, angles.X, angles.Y)
	if n := len(s.points); n > 0 {
		s.parts = []part{{n, s.points[0].near(s.points[n-1])}}
	}
	return s, err
}

// points reads all positions of a shape.
//
// Parameters:
//   - low, high: the smallest and the largest permitted number of positions.
func (i *interpreter) points(low, high int) ([]Point, error) {
	var points []Point
	for i.IsNumber() {
		var p Point
		if err := i.amounts(&p.X, &p.Y); err != nil {
			return nil, err
		}
		points = append(points, p)
		if i.Peek() == "," {
			i.Next()
		}
	}
	if len(points) < low || len(points) > high {
		return nil, ErrSyntax
	}
	return points, nil
}

// outline returns the function for a command that draws a shape.
//
// Parameters:
//   - low, high: refer to interpreter.points.
//   - trace: makes the shape from the positions. For the command "path", it gets the text of the path.
func outline(low, high int, trace func(points []Point, text string) (*shape, error)) func(*interpreter) error {
	return func(i *interpreter) error {
		points, err := i.points(low, high)
		if err != nil {
			return err
		}
		text := ""
		if low == 0 {
			text = i.Next()
		}
		s, err := trace(points, text)
		if err != nil {
			return err
		}
		i.drawn = max(i.drawn, len(points), 1, s.filled)
		s.filled = i.drawn
		if len(s.points) == 0 {
			return nil
		}
		for j, p := range s.points {
			s.points[j] = i.Affine.Apply(p)
		}
		return i.draw(func() error { return i.drawShape(s, i.state) })
	}
}

// draw prepares the image, and then calls a function that draws something. It does nothing in a group with definitions.
func (i *interpreter) draw(f func() error) error {
	if i.hidden {
		return nil
	}
	n := len(i.stack)
	if _, found := i.macros[i.clipName]; found && n > 1 && !i.svg && !strings.EqualFold(i.clipName, i.stack[n-2].clipName) {
		if err := i.applyClip(); err != nil {
			return err
		}
	}
	if !i.fill.color.isGray() || !i.stroke.color.isGray() {
		if err := i.colored(); err != nil {
			return err
		}
	}
	if i.svg {
		i.setClip(i.state.clip)
		i.setMask(i.state.mask)
		defer i.setClip(nil)
	}
	return f()
}

// point draws one pixel.
func point(i *interpreter) error {
	p, err := i.points(1, 1)
	if err != nil {
		return err
	}
	return i.draw(func() error {
		i.drawPoint(i.Affine.Apply(p[0]), i.state)
		return nil
	})
}

// methods has the names of the values of [Method].
var methods = map[string]Method{
	"undefined": OnePixel, "point": OnePixel, "replace": SameColor, "floodfill": SameArea, "filltoborder": InsideBorder, "reset": AllPixels,
}

// pixels does the commands "color" and "alpha".
//
// Parameters:
//   - alpha: refer to canvas.drawPixels.
func pixels(i *interpreter, alpha bool) error {
	p, err := i.points(1, 1)
	if err != nil {
		return err
	}
	var method Method
	if err := choose(i, &method, methods); err != nil {
		return err
	}
	return i.draw(func() error { return i.drawPixels(i.Affine.Apply(p[0]), method, alpha, i.state) })
}

// image puts an image from a file on the canvas.
func image(i *interpreter) error {
	method, known := composite.ParseMethod(i.Next())
	if !known {
		return ErrSyntax
	}
	i.Compose = method
	p, err := i.points(2, 2)
	if err != nil {
		return err
	}
	name := i.Next()
	return i.draw(func() error { return i.drawImage(i.Affine.Apply(p[0]), p[1], name, i.state) })
}

// text draws a text.
func text(i *interpreter) error {
	points, err := i.points(1, 1)
	if err != nil {
		return err
	}
	words := i.Next()
	if i.Typesetter == nil {
		return ErrText
	}
	// A second text at the same position starts after the first one.
	at := points[0]
	if at.near(i.textAt) {
		at.X += i.cursor
	} else {
		i.cursor = 0
	}
	i.textAt = points[0]
	width, err := i.Typesetter.Width(words, i.settings())
	if err != nil {
		return err
	}
	if i.cursor += width; !i.svg {
		i.cursor = 0
	}
	return i.draw(func() error { return i.drawText(i.Affine.Apply(at), words, i.state) })
}

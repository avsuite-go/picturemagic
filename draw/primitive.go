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

// Changed: ported to Go from DrawPrimitive and DrawAffineImage in MagickCore/draw.c in ImageMagick 7.1.2-39.

package draw

import (
	"fmt"
	"math"
	"strings"

	"github.com/avsuite-go/picturemagic/composite"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// maxCanvas is the largest number of pixels of an image that the size in a command can make.
const maxCanvas = 1 << 26

// pixel returns the pixel that contains a position.
func (p Point) pixel() (x, y int) { return ceil(p.X - 0.5), ceil(p.Y - 0.5) }

// drawShape puts the area and the line of a shape on the canvas.
//
// Parameters:
//   - s: the shape. Its points are positions on the canvas.
//   - g: the settings.
func (c *canvas) drawShape(s *shape, g *state) error {
	scale := g.Affine.Scale()
	b := brush{fill: g.fill, stroke: g.stroke, width: scale * g.StrokeWidth, rule: g.Rule, jagged: g.Jagged}
	p := pen{width: b.width, cap: g.Cap, join: g.Join, miterLimit: g.MiterLimit}
	area := b
	area.width = 0
	area.stroke.color[raster.Alpha] = 0
	if len(g.Dashes) > 0 && g.Dashes[0] >= epsilon && b.width >= epsilon && b.stroke.color[raster.Alpha] != 0 {
		c.paint(s, &area)
		return c.strokeDashes(s, b, p, g.Dashes, g.DashOffset, scale)
	}
	if b.width/2 > 1 && !b.stroke.isClear() && len(s.parts) == 1 {
		line := s.points
		closed := s.parts[0].closed || line[len(line)-1].near(line[0])
		if p.join != RoundJoin || p.cap != RoundCap && !closed {
			c.paint(s, &area)
			return c.strokeLines(s, b, p)
		}
	}
	c.paint(s, &b)
	return nil
}

// drawPoint gives a color to one pixel.
//
// Parameters:
//   - at: the position.
//   - g: the settings.
func (c *canvas) drawPoint(at Point, g *state) {
	x, y := at.pixel()
	if x < 0 || x >= c.Width() || y < 0 || y >= c.Height() {
		return
	}
	c.change(y, x, x+1, func(p []float32) {
		t := g.fill.at(x, y)
		c.over(p, &t, t[raster.Alpha])
	})
}

// drawPixels does the commands "color" and "alpha". They replace colors without a mixture.
//
// Parameters:
//   - at: the position.
//   - method: the pixels that change.
//   - alpha: change only the alpha channel.
//   - g: the settings.
func (c *canvas) drawPixels(at Point, method Method, alpha bool, g *state) error {
	x, y := at.pixel()
	channels := raster.Selection(0)
	if alpha {
		channels = raster.Select(raster.Alpha)
	}
	inside := x >= 0 && x < c.Width() && y >= 0 && y < c.Height()
	switch method {
	case OnePixel:
		if inside {
			i := y*c.Width() + x
			c.recolor(func(pixel int, _ []float32) bool { return pixel == i }, &g.fill, c.Offsets(channels))
		}
	case AllPixels:
		c.recolor(func(int, []float32) bool { return true }, &g.fill, c.Offsets(channels))
	case SameColor:
		x, y = max(0, min(x, c.Width()-1)), max(0, min(y, c.Height()-1))
		matcher := raster.NewMatcher(c.Image, c.color(x, y), g.Fuzz, g.Fuzz)
		c.recolor(func(_ int, p []float32) bool { return matcher.Match(p) }, &g.fill, c.Offsets(channels))
	default:
		if !inside {
			return nil
		}
		target := c.color(x, y)
		o := FloodOptions{Border: method == InsideBorder, Fuzz: g.Fuzz, Channels: channels}
		if o.Border {
			target.Red, target.Green, target.Blue = g.BorderColor.Red, g.BorderColor.Green, g.BorderColor.Blue
		}
		return c.flood(x, y, target, g.Fuzz, &g.fill, o)
	}
	return nil
}

// color returns the color of a pixel.
func (c *canvas) color(x, y int) raster.Color {
	t := c.layout.read(c.Row(y)[x*c.n:])
	return t.color()
}

// drawImage puts another image on the canvas.
//
// Parameters:
//   - at: the position. It starts at the side of the gravity.
//   - size: the new size of the image. A width and a height of 0 keep the size.
//   - name: the name of the image.
//   - g: the settings.
func (c *canvas) drawImage(at, size Point, name string, g *state) error {
	if name == "" {
		return nil
	}
	if g.Read == nil || hasFormat(name) {
		return fmt.Errorf("%q: %w", name, ErrDenied)
	}
	m, err := g.Read(name)
	if err != nil {
		return err
	}
	if w, h := size.pixel(); w != 0 && w != m.Width() || h != 0 && h != m.Height() {
		area := math.Abs(size.X) * math.Abs(size.Y)
		if !(area <= max(float64(c.Width())*float64(c.Height()), maxCanvas)) {
			return fmt.Errorf("%q: %w", name, ErrLimit)
		}
		r, _, err := geometry.Region(number.Format(size.X, 6)+"x"+number.Format(size.Y, 6)+"!", m.Width(), m.Height())
		if err != nil {
			return err
		}
		if m, err = transform.Resize(m, r.Width, r.Height, g.Filter); err != nil {
			return err
		}
	}
	if m, err = m.Direct(true, false); err != nil {
		return err
	}
	x, y := at.pixel()
	place := g.Gravity.Place(c.Width(), c.Height(), geometry.Rect{Width: m.Width(), Height: m.Height(), X: x, Y: y})
	if g.Compose == composite.Over || g.Compose == composite.SrcOver {
		matrix := g.Affine
		matrix.TX, matrix.TY = float64(place.X), float64(place.Y)
		return c.drawAffine(m, matrix, g.Interpolation)
	}
	result, err := composite.Apply(c.Image, m, g.Compose, composite.Options{X: place.X, Y: place.Y, Filter: g.Filter, Interpolation: g.Interpolation})
	if err == nil {
		c.set(result)
	}
	return err
}

// hasFormat tells if a name selects a file format, such as "mvg:a.txt". A drawing can only select the formats for images in the text and in
// the memory. A single letter is the name of a drive.
func hasFormat(name string) bool {
	prefix, _, found := strings.Cut(name, ":")
	switch strings.ToLower(prefix) {
	case "data", "inline", "mpr", "mpri":
		return false
	}
	return found && len(prefix) > 1 && !strings.ContainsAny(prefix, `/\`)
}

// inverse returns the matrix with the opposite effect.
func (a Affine) inverse() Affine {
	factor := number.Reciprocal(float64(a.SX*a.SY) - float64(a.RX*a.RY))
	b := Affine{SX: factor * a.SY, RX: factor * -a.RX, RY: factor * -a.RY, SY: factor * a.SX}
	b.TX = float64(-a.TX*b.SX) - float64(a.TY*b.RY)
	b.TY = float64(-a.TX*b.RX) - float64(a.TY*b.SY)
	return b
}

// drawAffine moves, turns and scales an image, and puts it on the canvas.
//
// Parameters:
//   - m: the image. It has an alpha channel.
//   - matrix: the new positions of the pixels.
//   - method: the method for the positions between the pixels.
func (c *canvas) drawAffine(m *raster.Image, matrix Affine, method transform.Interpolation) error {
	w, h := float64(m.Width()), float64(m.Height())
	low, high := Point{math.Inf(1), math.Inf(1)}, Point{math.Inf(-1), math.Inf(-1)}
	for _, corner := range [...]Point{{0, 0}, {w, 0}, {w, h}, {0, h}} {
		p := matrix.Apply(corner)
		low, high = Point{min(low.X, p.X), min(low.Y, p.Y)}, Point{max(high.X, p.X), max(high.Y, p.Y)}
	}
	top, bottom := ceil(max(low.Y, 0)-0.5), floor(min(high.Y, float64(c.Height()-1))+0.5)
	if bottom < top {
		return nil
	}
	if _, err := transform.NewSampler(m, transform.VirtualUnknown, method); err != nil {
		return err
	}
	back := matrix.inverse()
	parallel.Rows(bottom-top+1, func(from, to int) {
		sampler, _ := transform.NewSampler(m, transform.VirtualUnknown, method)
		for y := top + from; y < top+to; y++ {
			left, right := back.columns(float64(y), low.X, high.X, w, h)
			if right < left {
				continue
			}
			first, last := ceil(max(left, 0)-0.5), floor(min(right, float64(c.Width()-1))+0.5)
			if last = min(last, c.Width()-1); last < first {
				continue
			}
			c.change(y, first, last+1, func(row []float32) {
				for x := first; x <= last; x++ {
					u := float64(float64(x)*back.SX) + float64(float64(y)*back.RY) + back.TX
					v := float64(float64(x)*back.RX) + float64(float64(y)*back.SY) + back.TY
					color, _ := sampler.At(u, v)
					t := tint(color)
					if c.isGray() { // As in the C program, a gray image gets the blue component.
						t[raster.Red] = t[raster.Blue]
					}
					c.over(row[(x-first)*c.n:][:c.n], &t, t[raster.Alpha])
				}
			})
		}
	})
	return nil
}

// columns finds the part of a row of the canvas that a turned image covers. If the end is before the start, it covers no pixel.
//
// Parameters:
//   - y: the row.
//   - left, right: the largest possible part.
//   - width, height: the size of the image.
func (a Affine) columns(y, left, right, width, height float64) (from, to float64) {
	from, to = left, right
	for i, axis := range [...]struct{ factor, offset, size float64 }{
		{a.SX, float64(a.RY*y) + a.TX, width},
		{a.RX, float64(a.SY*y) + a.TY, height},
	} {
		start, end := -axis.offset/axis.factor, (-axis.offset+axis.size)/axis.factor
		switch {
		case axis.factor >= epsilon:
			from, to = max(from, start), min(to, end)
		case axis.factor < -epsilon:
			from, to = max(from, end), min(to, start)
		case axis.offset >= 0 && math.Floor(axis.offset+0.5) < axis.size:
		case i == 0:
			return from, left
		default: // The C program repeats the first or the last row of the image here.
			return from, right
		}
	}
	return from, to
}

// drawText puts a text on the canvas.
//
// Parameters:
//   - at: the position.
//   - text: the text.
//   - g: the settings.
func (c *canvas) drawText(at Point, text string, g *state) error {
	if g.Typesetter == nil {
		return ErrText
	}
	m, err := g.Typesetter.Draw(c.Image, text, at, g.settings())
	if err == nil {
		c.set(m)
	}
	return err
}

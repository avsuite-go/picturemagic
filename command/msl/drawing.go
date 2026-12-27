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

// Changed: ported to Go from MSLStartElement in coders/msl.c in ImageMagick 7.1.2-39.

package msl

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/command"
	"github.com/avsuite-go/picturemagic/draw"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/raster"
)

// These are the positions of the numbers in the matrix of a drawing.
const (
	scaleX = iota
	rotateX
	rotateY
	scaleY
	moveX
	moveY
)

// drawings returns the elements that draw something.
func drawings() map[string]*element {
	area := table{"geometry": setPage, "x": integer(left), "y": integer(top), "fuzz": setFuzz, "bordercolor": setText}
	paint := &element{attributes: area.with(table{"fill": color("fill")}), run: func(c *call) error {
		fill := c.level.settings.Color("fill", "#000F")
		if text, found := c.settings["fill"]; found {
			fill, _ = colors.Parse(text) // The attribute is correct.
		}
		return c.flood(draw.FloodOptions{Color: fill.Color, Opaque: !fill.HasAlpha})
	}}
	alpha := &element{attributes: area.with(table{"opacity": real(rho)}), run: func(c *call) error {
		opacity := float32(min(max(c.numbers.Rho, 0), raster.Max))
		return c.flood(draw.FloodOptions{Color: raster.Color{Alpha: opacity}, Channels: raster.Select(raster.Alpha)})
	}}
	drawing := &element{
		attributes: table{
			"affine": ignore, "geometry": ignore, "x": ignore, "y": ignore, // As in ImageMagick, these have no effect.
			"align": ignore, "antialias": choice("antialias", "boolean"), "density": keep("density"), "encoding": keep("encoding"),
			"family": keep("family"), "fill": color("fill"), "font": keep("font"), "gravity": choice("gravity", "gravity"),
			"pointsize": keep("pointsize"), "stretch": choice("stretch", "stretch"), "stroke": color("stroke"),
			"strokewidth": keepInteger("strokewidth"), "style": choice("style", "style"), "undercolor": color("undercolor"), "weight": keep("weight"),
			"primitive": setText, "points": addPoints, "text": addText,
			"rotate": setAngle, "scale": setScale, "skewx": skew(rotateY), "skewy": skew(rotateX), "translate": setOffset,
		},
		begin: func(c *call) { c.matrix[scaleX], c.matrix[scaleY] = 1, 1 },
		run: func(c *call) error {
			if value, found := c.settings["antialias"]; found {
				c.settings["antialias"] = strings.ToLower(value)
			}
			c.settings["affine"] = strings.Trim(strings.ReplaceAll(fmt.Sprintf("%.17g", c.matrix), " ", ","), "[]")
			return c.first("-draw", c.text)
		},
	}
	return map[string]*element{"color-floodfill": paint, "matte-floodfill": alpha, "draw": drawing}
}

// flood gives a new color to an area of the first image.
//
// Parameters:
//   - o: the color and the channels.
func (c *call) flood(o draw.FloodOptions) error {
	p, x, y := c.images[0], c.area.X, c.area.Y
	if x < 0 || x >= p.Width() || y < 0 || y >= p.Height() {
		return nil
	}
	target := colors.At(p.Image, x, y).Color
	if o.Border = c.text != ""; o.Border {
		spec, err := colors.Parse(c.text)
		if err != nil {
			return err
		}
		target = spec.Color
	}
	o.Fuzz, _ = number.Parse(c.settings["fuzz"])
	m, err := draw.Floodfill(p.Image, x, y, target, o)
	if err != nil {
		return err
	}
	return c.replace(p.With(m), false, nil)
}

// ignore reads an attribute that has no effect.
func ignore(*call, string) error { return nil }

// keep returns the setter for a text, which is a setting for the option.
//
// Parameters:
//   - setting: the name of the setting.
func keep(setting string) setter {
	return func(c *call, text string) error {
		c.settings[setting] = text
		return nil
	}
}

// keepInteger returns the setter for a number that loses its decimal places, which is a setting for the option.
//
// Parameters:
//   - setting: the name of the setting.
func keepInteger(setting string) setter {
	return func(c *call, text string) error {
		c.settings[setting] = strconv.Itoa(command.ParseInteger(text))
		return nil
	}
}

// addPoints adds the positions to the shape.
func addPoints(c *call, text string) error {
	if strings.EqualFold(c.text, "path") {
		return addText(c, text)
	}
	c.text += " " + text
	return nil
}

// addText adds a text with quotation marks to the shape.
func addText(c *call, text string) error {
	c.text += " '" + text + "'"
	return nil
}

// setAngle reads the angle of the drawing in degrees.
func setAngle(c *call, text string) error {
	v, _ := number.Parse(text)
	sin, cos := math.Sincos(math.Mod(v, 360) * math.Pi / 180)
	c.matrix[scaleX], c.matrix[rotateX], c.matrix[rotateY], c.matrix[scaleY] = cos, sin, -sin, cos
	return nil
}

// setScale reads the horizontal and the vertical scale of the drawing.
func setScale(c *call, text string) error {
	c.matrix[scaleX], c.matrix[scaleY] = two(text)
	return nil
}

// setOffset reads the distance that the drawing moves.
func setOffset(c *call, text string) error {
	c.matrix[moveX], c.matrix[moveY] = two(text)
	return nil
}

// two reads two numbers. The usual value of the second one is 1.
func two(text string) (a, b float64) {
	v, flags := geometry.Parse(text)
	if !flags.Has(geometry.HasHeight) {
		v.Sigma = 1
	}
	return v.Rho, v.Sigma
}

// skew returns the setter for an angle that changes one number of the matrix. As in ImageMagick, the number is the cosine.
//
// Parameters:
//   - position: the position of the number in the matrix.
func skew(position int) setter {
	return func(c *call, text string) error {
		v, _ := number.Parse(text)
		c.matrix[position] = math.Cos(math.Mod(v, 360) * math.Pi / 180)
		return nil
	}
}

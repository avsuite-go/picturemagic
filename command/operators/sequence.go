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

package operators

import (
	"errors"
	"image"
	"slices"
	"strings"
	"unicode"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/command"
	"github.com/avsuite-go/picturemagic/effects"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/internal/random"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/statistics"
	"github.com/avsuite-go/picturemagic/transform"
)

// init registers the options that operate on a list of images, and those that make new pixels.
func init() {
	command.Register("poly", command.Handler{List: polynomial})
	command.Register("copy", command.Handler{List: copyPixels})
	command.Register("morph", command.Handler{List: morph})
	command.Register("shuffle", command.Handler{List: shuffle})
	register("sparse-color", sparseColor)
	register("magnify", func(c *command.Call, p *command.Picture) (*raster.Image, error) {
		name, _ := c.Setting(p, "magnify:method")
		return effects.Magnify(p.Image, effects.FindMagnifier(name), effectOptions(c, p))
	})
}

// polynomial adds all images. The argument has a factor and an exponent for each image.
func polynomial(c *command.Call, images []*command.Picture) ([]*command.Picture, error) {
	values, valid := numbers(c.Arg())
	if !valid {
		return nil, c.Invalid(c.Arg())
	}
	var terms []statistics.Term
	for ; len(values) > 1; values = values[2:] {
		terms = append(terms, statistics.Term{Factor: values[0], Exponent: values[1]})
	}
	m, base, err := statistics.Polynomial(filterLayers(c, images), terms)
	if err != nil {
		return nil, err
	}
	return []*command.Picture{images[base].With(m)}, nil
}

// copyPixels replaces a part of the first image with pixels of the second image. If there is only one image, the pixels are also from it. The
// first argument is the part, and the second one is its new position.
func copyPixels(c *command.Call, images []*command.Picture) ([]*command.Picture, error) {
	for _, text := range c.Args {
		if !geometry.IsValid(text) {
			return nil, c.Invalid(text)
		}
	}
	p, source := images[0], images[min(1, len(images)-1)]
	to, _, _ := geometry.Page(c.Args[1], p.Image)
	from, _, _ := geometry.Page(c.Args[0], source.Image)
	o := transform.CopyOptions{Channels: p.Selection, Virtual: effectOptions(c, source).Virtual}
	area := image.Rect(from.X, from.Y, from.X+from.Width, from.Y+from.Height)
	m, err := transform.Copy(p.Image, source.Image, area, image.Pt(to.X, to.Y), o)
	if err != nil {
		return images, err
	}
	return append([]*command.Picture{p.With(m)}, images[1:]...), nil
}

// morph puts new images between the images. If there is only one image, it makes copies.
func morph(c *command.Call, images []*command.Picture) ([]*command.Picture, error) {
	if !geometry.IsValid(c.Arg()) {
		return nil, c.Invalid(c.Arg())
	}
	count := max(command.ParseInteger(c.Arg()), 0)
	result := images[:1:1]
	if len(images) == 1 {
		for range count - 1 {
			result = append(result, images[0].Clone())
		}
		return result, nil
	}
	for i, next := range images[1:] {
		p := images[i]
		list, err := effects.Morph(effects.Frame{Image: p.Image, Options: effectOptions(c, p)},
			effects.Frame{Image: next.Image, Options: effectOptions(c, next)}, count)
		if err != nil {
			return nil, err
		}
		for _, m := range list {
			result = append(result, p.With(m))
		}
		result = append(result, next)
	}
	return result, nil
}

// shuffle changes the sequence of the images: in the order of the names of their files, or random.
func shuffle(c *command.Call, images []*command.Picture) ([]*command.Picture, error) {
	mode, known := command.MatchName("shuffle", c.Arg())
	if !known {
		return nil, c.Invalid(c.Arg())
	}
	images = slices.Clone(images)
	name := func(p *command.Picture) string { return strings.ToLower(p.File) }
	switch strings.ToLower(mode) {
	case "ascending":
		slices.SortStableFunc(images, func(a, b *command.Picture) int { return strings.Compare(name(a), name(b)) })
	case "descending":
		slices.SortStableFunc(images, func(a, b *command.Picture) int { return strings.Compare(name(b), name(a)) })
	case "random":
		numbers := random.New(c.Seed(images[0]))
		for i := len(images) - 1; i > 0; i-- {
			j := min(int(numbers.Next()*float64(i+1)), i)
			images[i], images[j] = images[j], images[i]
		}
	}
	return images, nil
}

// sparseColor makes a gradient between points. The second argument has the position and the color of each point.
func sparseColor(c *command.Call, p *command.Picture) (*raster.Image, error) {
	name, known := command.MatchName("sparsecolor", c.Args[0])
	method, _ := transform.ParseSparseMethod(name)
	if !known {
		return nil, c.Invalid(c.Args[0])
	}
	channels := transform.SparseChannels(p.Image, p.Selection)
	points, err := sparsePoints(c, c.Args[1], transform.SparseArguments(p.Image, p.Selection))
	if errors.Is(err, colors.ErrUnknown) {
		return p.Image, err // The program shows a warning and continues.
	}
	if err != nil {
		return nil, err
	}
	if len(channels) == 0 && p.Space.IsGray() {
		return p.Direct(false, true) // Only the color space changes.
	}
	for i := range points {
		points[i].Values = points[i].Values[:len(channels)]
	}
	o := transform.SparseOptions{Channels: p.Selection}
	if v := numeric(c, p, "shepards:power"); v != nil {
		if o.Power = *v; o.Power == 0 {
			return nil, c.Invalid("shepards:power")
		}
	}
	return transform.SparseColor(p.Image, method, points, o)
}

// sparsePoints reads the points for the option "-sparse-color", such as "10,20 red 30,40 0.1,0.2,0.3".
//
// Parameters:
//   - text: the positions and the colors. A color is a name or has one number for each channel.
//   - channels: the channels that change.
func sparsePoints(c *command.Call, text string, channels []raster.Channel) ([]transform.SparsePoint, error) {
	depth := 0
	tokens := strings.FieldsFunc(text, func(r rune) bool {
		switch r {
		case '(':
			depth++
		case ')':
			depth--
		}
		return depth <= 0 && (r == ',' || unicode.IsSpace(r))
	})
	parseNumber := func(token string) float64 {
		v, _ := number.Parse(token)
		return v
	}
	isColor := func(token string) bool { return token[0] == '#' || unicode.IsLetter(rune(token[0])) }
	var points []transform.SparsePoint
	for len(tokens) > 0 {
		if len(tokens) < 3 || isColor(tokens[0]) || isColor(tokens[1]) {
			return nil, c.Invalid(text)
		}
		point := transform.SparsePoint{X: parseNumber(tokens[0]), Y: parseNumber(tokens[1])}
		tokens = tokens[2:]
		if isColor(tokens[0]) {
			color, err := colors.Parse(tokens[0])
			if err != nil {
				return nil, err
			}
			samples := [...]float32{raster.Red: color.Red, raster.Green: color.Green, raster.Blue: color.Blue, raster.Black: color.Black,
				raster.Alpha: color.Alpha}
			for _, channel := range channels {
				point.Values = append(point.Values, float64(samples[channel])*(1.0/raster.Max))
			}
			tokens = tokens[1:]
		} else {
			if len(tokens) < len(channels) {
				return nil, c.Invalid(text)
			}
			for _, token := range tokens[:len(channels)] {
				if isColor(token) {
					return nil, c.Invalid(text)
				}
				point.Values = append(point.Values, parseNumber(token))
			}
			tokens = tokens[len(channels):]
		}
		points = append(points, point)
	}
	return points, nil
}

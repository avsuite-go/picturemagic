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

// Changed: ported to Go from MagickCore/attribute.c and MagickCore/property.c in ImageMagick 7.1.2-39.

package command

import (
	"fmt"
	"strings"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/statistics"
	"github.com/avsuite-go/picturemagic/transform"
)

// pointTexts returns positions as a text, such as "1,2 3,4 ".
func pointTexts(list []raster.Point) string {
	var b strings.Builder
	for _, p := range list {
		fmt.Fprintf(&b, "%s,%s ", short(p.X), short(p.Y))
	}
	return b.String()
}

// hullOf returns the corners of the shape without dents around the object in an image. The object has all pixels that are different from
// the background.
func hullOf(s *Session, p *Picture) []raster.Point {
	step := len(p.Channels())
	fuzz := ParseFuzz(attribute(p, "fuzz"))
	matcher := raster.NewMatcher(p.Image, edgeColor(s, p), fuzz, fuzz)
	return statistics.Hull(p.Width(), p.Height(), func(x, y int) bool { return !matcher.Match(p.Row(y)[x*step:]) })
}

// edgeColor returns the color of the background. This is a color from the settings, or the color of the corner that is most different
// from the edge of the image. This is also the rule of ImageMagick.
func edgeColor(s *Session, p *Picture) raster.Color {
	fuzz := ParseFuzz(attribute(p, "fuzz"))
	text, found := s.Setting(p, "convex-hull:background-color")
	if !found {
		text, found = s.Setting(p, "background")
	}
	right, bottom := p.Width()-1, p.Height()-1
	var result raster.Color
	most := -1
	for _, edge := range []struct{ cornerX, cornerY, x, y, width, height int }{
		{0, bottom, 0, 0, 1, 0}, {right, 0, right, 0, 1, 0}, {0, 0, 0, 0, 0, 1}, {right, bottom, 0, bottom, 0, 1},
	} {
		color := p.ColorAt(edge.cornerX, edge.cornerY)
		if found {
			if c, err := colors.Parse(text); err == nil {
				color = c.Color
			}
		}
		// The position is on the page, and thus the edge can be outside of the image. Then the line is one transparent pixel.
		line, _ := transform.Crop(p.Image, edge.width, edge.height, edge.x, edge.y)
		count := 0
		if line != nil {
			matcher, step := raster.NewMatcher(line, color, fuzz, fuzz), len(line.Channels())
			for i := 0; i < len(line.Pix); i += step {
				if !matcher.Match(line.Pix[i:]) {
					count++
				}
			}
		}
		if count > most {
			most, result = count, color
		}
	}
	return result
}

// extremePoints returns the highest corner of a shape, and then the last corners at the right, at the bottom and at the left.
//
// Parameters:
//   - hull: the corners of the shape.
func extremePoints(hull []raster.Point) []raster.Point {
	if len(hull) == 0 {
		return nil
	}
	var result []raster.Point
	// Each direction has its distance first, and then the distance that decides if the first ones are equal.
	for _, distances := range []func(raster.Point) (float64, float64){
		func(p raster.Point) (float64, float64) { return -p.Y, -p.X },
		func(p raster.Point) (float64, float64) { return p.X, -p.Y },
		func(p raster.Point) (float64, float64) { return p.Y, p.X },
		func(p raster.Point) (float64, float64) { return -p.X, p.Y },
	} {
		best := hull[0]
		first, second := distances(best)
		for _, p := range hull {
			if a, b := distances(p); a > first || a == first && b > second {
				best, first, second = p, a, b
			}
		}
		result = append(result, best)
	}
	return result
}

// smallestBox returns the corners of the smallest rectangle around the object in an image, or an empty text if there is none. It also
// writes the size and the angle into the properties of the image, as ImageMagick does.
func smallestBox(s *Session, p *Picture) string {
	box := statistics.SmallestBox(hullOf(s, p), 2*float64(p.Width())*float64(p.Height()))
	if box == nil {
		return ""
	}
	angle := box.Angle()
	if text, found := s.Setting(p, "minimum-bounding-box:orientation"); found {
		angle = box.Upright(strings.EqualFold(text, "landscape"), strings.EqualFold(text, "portrait"))
	}
	f := &facts{Session: s, Picture: p}
	for name, values := range map[string][]float64{"area": {box.Area}, "width": {box.Width}, "height": {box.Height},
		"_p": {box.From.X, box.From.Y}, "_q": {box.To.X, box.To.Y}, "_v": {box.Opposite.X, box.Opposite.Y},
		"angle": {angle}, "unrotate": {-angle}} {
		text := f.long(values[0])
		if len(values) > 1 {
			text += "," + f.long(values[1])
		}
		p.Properties.Set("minimum-bounding-box:"+name, text)
	}
	return pointTexts(box.Corners)
}

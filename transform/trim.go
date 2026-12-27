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

// Changed: ported to Go from MagickCore/attribute.c and MagickCore/transform.c in ImageMagick 7.1.2-39.

package transform

import (
	"math"
	"slices"

	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/metadata"
	"github.com/avsuite-go/picturemagic/raster"
)

// Edges is a set of the sides of an image.
type Edges uint8

// These are the sides.
const (
	North Edges = 1 << iota
	East
	South
	West
)

// TrimOptions has the settings of [Trim]. The value zero removes the pixels with exactly the same color as the corners.
type TrimOptions struct {
	Fuzz  float64 // The permitted difference between a pixel and the color of the corner, from 0 to [raster.Max].
	Edges Edges   // The sides to trim. The value 0 selects all sides.

	// The result has at least this size, if the image is not smaller. The gravity selects the sides that move out.
	MinWidth, MinHeight int
	Gravity             geometry.Gravity

	// Background selects a different method, if it is not nil. This method can remove edges that are not fully the same.
	Background *TrimBackground
}

// TrimBackground has the settings to trim an edge by the number of pixels that are equal to the background.
type TrimBackground struct {
	Percent float64       // The function removes a column or a row if more than this percentage of its pixels are background.
	Color   *raster.Color // The color of the background. The value nil selects the color of the corners.
}

// Trim removes the edges that have the same color as the corners.
//
// The page of the result has the size of the image, and the position of the result. If all pixels have the same color, the result is
// one transparent pixel together with the error [ErrOutside].
//
// Parameters:
//   - options: the settings.
func Trim(m *raster.Image, options TrimOptions) (*raster.Image, error) {
	box, _ := BoundingBox(m, options)
	if box.Width == 0 || box.Height == 0 {
		result, err := TransparentPixel(m, m.Width(), m.Height())
		if err != nil {
			return nil, err
		}
		return result, ErrOutside
	}
	box = grow(box, options, m.Width(), m.Height())
	box.X += m.Page.X
	box.Y += m.Page.Y
	result, err := Crop(m, box.Width, box.Height, box.X, box.Y)
	if result == nil {
		return nil, err
	}
	metadata.MovePaths(&result.Metadata, m.Width(), m.Height(), box)
	result.Page.Width, result.Page.Height = m.Width(), m.Height()
	if result.Page.X == 0 {
		result.Page.X = box.X
	}
	if result.Page.Y == 0 {
		result.Page.Y = box.Y
	}
	return result, err
}

// grow makes an area as large as the smallest permitted result of [Trim].
//
// Parameters:
//   - box: the area.
//   - options: the settings of [Trim].
//   - width, height: the size of the image. The area stays in the image.
func grow(box geometry.Rect, options TrimOptions, width, height int) geometry.Rect {
	addX, addY := max(options.MinWidth-box.Width, 0), max(options.MinHeight-box.Height, 0)
	if addX == 0 && addY == 0 {
		return box
	}
	switch options.Gravity { // The columns that come at the left.
	case geometry.NorthWest, geometry.West, geometry.SouthWest:
		box.X -= addX
	case geometry.North, geometry.Center, geometry.South:
		box.X -= addX / 2
	}
	switch options.Gravity { // The rows that come at the top.
	case geometry.NorthWest, geometry.North, geometry.NorthEast:
		box.Y -= addY
	case geometry.West, geometry.Center, geometry.East:
		box.Y -= addY / 2
	}
	box.Width, box.Height = min(box.Width+addX, width), min(box.Height+addY, height)
	box.X = min(max(box.X, 0), width-box.Width)
	box.Y = min(max(box.Y, 0), height-box.Height)
	return box
}

// BoundingBox finds the area without the edges that [Trim] removes. The position is in the image and not on its page.
//
// The function returns the error [ErrOutside] if all pixels have the same color.
//
// Parameters:
//   - options: the settings. The function ignores the smallest size and the gravity.
func BoundingBox(m *raster.Image, options TrimOptions) (geometry.Rect, error) {
	if options.Background != nil {
		return trimByCount(m, options)
	}
	box := cornerBox(m, options)
	right, bottom := box.Width, box.Height
	if right == 0 || bottom == 0 || box.X > right || box.Y > bottom {
		return box, ErrOutside
	}
	box.Width, box.Height = right-box.X+1, bottom-box.Y+1
	return box, nil
}

// cornerBox compares the pixels with the colors of the corners. In the result, Width and Height are the last column and the last row.
//
// Parameters:
//   - options: refer to [BoundingBox].
func cornerBox(m *raster.Image, options TrimOptions) geometry.Rect {
	width, height := m.Width(), m.Height()
	box := geometry.Rect{X: width, Y: height}
	if options.Edges == 0 {
		// An image with one column or one row has no color that is different from its corners.
		if width == 1 {
			box.Width = 1
		}
		if height == 1 {
			box.Height = 1
		}
	} else {
		if options.Edges&North == 0 {
			box.Y = 0
		}
		if options.Edges&East == 0 {
			box.Width = width
		}
		if options.Edges&South == 0 {
			box.Height = height
		}
		if options.Edges&West == 0 {
			box.X = 0
		}
	}
	corner := func(x, y int) raster.Matcher {
		return raster.NewMatcher(m, m.ColorAt(x, y), options.Fuzz, options.Fuzz)
	}
	topLeft, topRight := corner(0, 0), corner(width-1, 0)
	bottomLeft, bottomRight := corner(0, height-1), corner(width-1, height-1)

	n := len(m.Channels())
	for y := range height {
		row := box // The comparison with the last corner can make the area of this row smaller.
		for x, p := 0, m.Row(y); x < width; x, p = x+1, p[n:] {
			if x < row.X && !topLeft.Match(p) {
				row.X = x
			}
			if x > row.Width && !topRight.Match(p) {
				row.Width = x
			}
			if y < row.Y && !topLeft.Match(p) {
				row.Y = y
			}
			if y > row.Height && !bottomLeft.Match(p) {
				row.Height = y
			}
			if x < row.Width && y > row.Height && !bottomRight.Match(p) {
				row.Width, row.Height = x, y
			}
		}
		box.X, box.Y = min(box.X, row.X), min(box.Y, row.Y)
		box.Width, box.Height = max(box.Width, row.Width), max(box.Height, row.Height)
	}
	return box
}

// trimByCount removes the edge with the fewest pixels that are not background, until each edge has too many of them.
//
// Parameters:
//   - options: refer to [BoundingBox].
func trimByCount(m *raster.Image, options TrimOptions) (geometry.Rect, error) {
	width, height := m.Width(), m.Height()
	// census returns the part of an area that is not background. The color comes from one of the corners.
	census := func(cornerX, cornerY int, area geometry.Rect) float64 {
		color := m.ColorAt(cornerX, cornerY)
		if options.Background.Color != nil {
			color = *options.Background.Color
		}
		matcher, n, count := raster.NewMatcher(m, color, options.Fuzz, options.Fuzz), len(m.Channels()), 0
		for y := area.Y; y < area.Y+area.Height; y++ {
			for p := m.Row(y)[area.X*n : (area.X+area.Width)*n]; len(p) > 0; p = p[n:] {
				if !matcher.Match(p) {
					count++
				}
			}
		}
		return float64(count) / (float64(area.Width) * float64(area.Height))
	}
	box := geometry.Rect{Width: width, Height: height}
	counts := [...]func() float64{ // Opposite sides are adjacent in this list.
		func() float64 { return census(0, 0, geometry.Rect{X: box.X, Y: box.Y, Width: 1, Height: box.Height}) },
		func() float64 {
			return census(width-1, 0, geometry.Rect{X: box.X + box.Width - 1, Y: box.Y, Width: 1, Height: box.Height})
		},
		func() float64 { return census(0, 0, geometry.Rect{X: box.X, Y: box.Y, Width: box.Width, Height: 1}) },
		func() float64 {
			return census(0, height-1, geometry.Rect{X: box.X, Y: box.Y + box.Height - 1, Width: box.Width, Height: 1})
		},
	}
	remove := [...]func(){
		func() { box.X++; box.Width-- }, func() { box.Width-- },
		func() { box.Y++; box.Height-- }, func() { box.Height-- },
	}

	// The first counts of the left and the bottom side use other corners, as in ImageMagick.
	parts := [...]float64{
		census(0, height-1, geometry.Rect{Width: 1, Height: height}), counts[1](), counts[2](),
		census(width-1, height-1, geometry.Rect{Y: height - 1, Width: width, Height: 1}),
	}
	limit := min(max(1-options.Background.Percent/100, epsilon), 1)
	for {
		least := slices.Min(parts[:])
		if !(least < limit) {
			return box, nil
		}
		side := slices.IndexFunc(parts[:], func(part float64) bool { return math.Abs(part-least) < epsilon })
		remove[side]()
		if box.Width == 0 || box.Height == 0 {
			return box, ErrOutside
		}
		for i, count := range counts {
			if i != side^1 { // The pixels of the opposite side are fewer now, but ImageMagick keeps its count.
				parts[i] = count()
			}
		}
	}
}

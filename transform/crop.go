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

// Changed: ported to Go from MagickCore/transform.c in ImageMagick 7.1.2-39.

package transform

import (
	"math"

	"github.com/avsuite-go/picturemagic/raster"
)

// Crop cuts an area out of an image.
//
// The position is on the page of the image, so the offset of the image has an effect. The result keeps its position on the page.
// The function ignores the parts of the area that are outside of the image. If no part is in the image, the result is one
// transparent pixel together with the error [ErrOutside]. ImageMagick shows a warning in this case and continues with the pixel.
//
// Parameters:
//   - width, height: the size of the area. The value 0 selects the size of the page.
//   - x, y: the position of the area on the page.
func Crop(m *raster.Image, width, height, x, y int) (*raster.Image, error) {
	return m.Together(func(m *raster.Image) (*raster.Image, error) { return crop(m, width, height, x, y) })
}

// crop does the work of [Crop] for an image without separate masks.
func crop(m *raster.Image, width, height, x, y int) (*raster.Image, error) {
	page := pageOf(m)
	width, height, x, y = max(limit(width), 0), max(limit(height), 0), limit(x), limit(y)
	left, columns, insideX := cropSide(m.Width(), page.Width, page.X, width, x)
	top, rows, insideY := cropSide(m.Height(), page.Height, page.Y, height, y)
	if !insideX || !insideY {
		result, err := TransparentPixel(m, page.Width, page.Height)
		if err != nil {
			return nil, err
		}
		if result.Animation.Dispose == raster.DisposeBackground {
			result.Animation.Dispose = raster.DisposeNone
		}
		return result, ErrOutside
	}
	if columns <= 0 || rows <= 0 {
		return nil, ErrOutside
	}

	result, err := m.NewLike(columns, rows)
	if err != nil {
		return nil, err
	}
	page.X += left
	page.Y += top
	result.Page = page
	n := len(m.Channels())
	for row := range rows {
		copy(result.Row(row), m.Row(top + row)[left*n:])
	}
	return result, nil
}

// cropSide calculates one direction of [Crop].
//
// Parameters:
//   - size: the size of the image.
//   - page: the size of the page.
//   - offset: the position of the image on the page.
//   - length: the size of the area, or 0 for the size of the page.
//   - start: the position of the area on the page.
//
// It returns the first pixel and the number of pixels. The last result tells if the area touches the image.
func cropSide(size, page, offset, length, start int) (first, count int, inside bool) {
	count = length
	if length == 0 {
		count = page
	}
	if offset-start >= count || start-offset > size {
		return 0, 0, false
	}
	count += start - offset
	if start >= 0 || offset < 0 {
		first = max(start-offset, 0)
	}
	if first+count > size {
		count = size - first
	}
	if length != 0 {
		count = min(count, length)
	}
	return first, count, true
}

// Tiles cuts the page of an image into tiles of a fixed size. The tiles at the right and at the bottom can be smaller. A tile
// without pixels of the image is one transparent pixel, as in [Crop].
//
// Parameters:
//   - width, height: the size of a tile. The value 0 selects the size of the page.
func Tiles(m *raster.Image, width, height int) ([]*raster.Image, error) {
	if m.Width() <= width && m.Height() <= height {
		same, err := Quarter(m, 0)
		return []*raster.Image{same}, err
	}
	page := pageOf(m)
	if width <= 0 {
		width = page.Width
	}
	if height <= 0 {
		height = page.Height
	}
	var tiles []*raster.Image
	for y := 0; y < page.Height; y += height {
		for x := 0; x < page.Width; x += width {
			tile, err := Crop(m, width, height, x, y)
			if tile == nil {
				return tiles, err
			}
			tiles = append(tiles, tile)
		}
	}
	return tiles, nil
}

// Split cuts an image into a number of tiles with almost equal sizes.
//
// Parameters:
//   - columns, rows: the number of tiles in each direction. The value 0 is the same as 1.
//   - overlapX, overlapY: the number of pixels that adjacent tiles have in common. A negative number moves the tiles.
//   - outside: the tiles at the edges also have the overlap. It is outside of the image, so these tiles become smaller.
func Split(m *raster.Image, columns, rows, overlapX, overlapY int, outside bool) ([]*raster.Image, error) {
	var tiles []*raster.Image
	horizontal := splitSide(m.Width(), columns, limit(overlapX), outside)
	for _, y := range splitSide(m.Height(), rows, limit(overlapY), outside) {
		if outside && overlapY == -1 { // ImageMagick ignores this overlap at the end of a tile, but only in this direction.
			y[1]++
		}
		for _, x := range horizontal {
			// The size 0 selects the full page, as in ImageMagick.
			tile, err := Crop(m, x[1], y[1], x[0]+m.Page.X, y[0]+m.Page.Y)
			if tile != nil {
				tiles = append(tiles, tile)
			} else if err != ErrOutside {
				return nil, err
			}
		}
	}
	return tiles, nil
}

// splitSide calculates the positions and the sizes of the tiles for one direction of [Split].
//
// Parameters:
//   - size: the size of the image.
//   - count: the number of tiles.
//   - overlap: the overlap of the tiles.
//   - outside: refer to [Split].
func splitSide(size, count, overlap int, outside bool) [][2]int {
	distance := max(overlap, -overlap)
	before, after := min(overlap, 0), max(overlap, 0)
	if outside {
		distance = -distance
		before, after = max(overlap, 0), min(overlap, 0)
	}
	size -= distance
	step := max(float64(size)/float64(max(count, 1)), 1)
	var sides [][2]int
	for offset := 0.0; offset < float64(size); {
		start := roundHalfUp(offset - float64(before))
		offset += step
		sides = append(sides, [2]int{start, roundHalfUp(offset+float64(after)) - start})
	}
	return sides
}

// roundHalfUp returns the nearest integer. A number in the middle gives the higher integer.
func roundHalfUp(v float64) int {
	low, high := math.Floor(v), math.Ceil(v)
	if v-low < high-v {
		return int(low)
	}
	return int(high)
}

// Shave removes an edge on all sides.
//
// Parameters:
//   - width: the number of columns to remove at the left and at the right.
//   - height: the number of rows to remove at the top and at the bottom.
func Shave(m *raster.Image, width, height int) (*raster.Image, error) {
	if width < 0 || height < 0 || width > (m.Width()-1)/2 || height > (m.Height()-1)/2 {
		return nil, ErrOutside
	}
	result, err := Crop(m, m.Width()-2*width, m.Height()-2*height, width+m.Page.X, height+m.Page.Y)
	if err != nil {
		return nil, err
	}
	result.Page.Width -= 2 * width
	result.Page.Height -= 2 * height
	result.Page.X -= width
	result.Page.Y -= height
	return result, nil
}

// Chop removes columns and rows from the middle of an image, and moves the other parts together.
//
// Parameters:
//   - width, height: the number of columns and rows to remove.
//   - x, y: the first column and the first row to remove.
func Chop(m *raster.Image, width, height, x, y int) (*raster.Image, error) {
	return m.Together(func(m *raster.Image) (*raster.Image, error) { return chop(m, width, height, x, y) })
}

// chop does the work of [Chop] for an image without separate masks.
func chop(m *raster.Image, width, height, x, y int) (*raster.Image, error) {
	x, width, insideX := chopSide(m.Width(), limit(x), limit(width))
	y, height, insideY := chopSide(m.Height(), limit(y), limit(height))
	if !insideX || !insideY {
		return nil, ErrOutside
	}
	result, err := NewScaled(m, m.Width()-width, m.Height()-height)
	if err != nil {
		return nil, err
	}
	n := len(m.Channels())
	for row := range result.Height() {
		from := row
		if row >= y {
			from += height
		}
		source := m.Row(from)
		copy(result.Row(row), source[:x*n])
		copy(result.Row(row)[x*n:], source[(x+width)*n:])
	}
	return result, nil
}

// chopSide keeps one direction of the area for [Chop] in the image.
//
// Parameters:
//   - size: the size of the image.
//   - start: the first column or row to remove.
//   - length: the number of columns or rows to remove.
//
// The last result is false if the area is outside of the image, or if nothing stays.
func chopSide(size, start, length int) (first, count int, ok bool) {
	if start < 0 {
		if length <= -start {
			return 0, 0, false
		}
		length += start
		start = 0
	}
	length = min(max(length, 0), size-start)
	return start, length, start <= size && length < size
}

// Roll moves an image. The pixels that go out on one side come in on the opposite side.
//
// Parameters:
//   - x: the number of columns to the right.
//   - y: the number of rows down.
func Roll(m *raster.Image, x, y int) (*raster.Image, error) {
	return m.Together(func(m *raster.Image) (*raster.Image, error) { return roll(m, x, y) })
}

// roll does the work of [Roll] for an image without separate masks.
func roll(m *raster.Image, x, y int) (*raster.Image, error) {
	result, err := m.NewLike(m.Width(), m.Height())
	if err != nil {
		return nil, err
	}
	x, y = modulo(x, m.Width()), modulo(y, m.Height())
	split := (m.Width() - x) * len(m.Channels())
	for row := range m.Height() {
		target, source := result.Row((row+y)%m.Height()), m.Row(row)
		copy(target, source[split:])
		copy(target[len(source)-split:], source[:split])
	}
	return result, nil
}

// modulo returns the remainder of a division as a number from 0 to n-1.
func modulo(v, n int) int { return (v%n + n) % n }

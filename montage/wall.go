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

// Changed: ported to Go from coders/ashlar.c in ImageMagick 7.1.2-39.

package montage

import (
	"cmp"
	"errors"
	"math"
	"slices"

	"github.com/avsuite-go/picturemagic/composite"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// ErrNoSpace is the error for images that are too large for the page.
var ErrNoSpace = errors.New("there is not sufficient space on the page for the images")

// WallOptions has the settings for [Wall].
type WallOptions struct {
	Size    string // The size of the page and the space around each image. If it is empty, the sizes of the images select it.
	BestFit bool   // Look for the position with the smallest gap, and not for the first position.

	Method     composite.Method
	Filter     transform.FilterOptions
	Compose    composite.Options
	Background raster.Color

	// Finish changes the page after the function puts an image on it, for example to add a label. It can be nil.
	//
	// Parameters:
	//   - page: the page.
	//   - i: the number of the image.
	//   - small: the small image.
	//   - x, y: the position for the label.
	Finish func(page *raster.Image, i int, small *raster.Image, x, y float64) (*raster.Image, error)
}

// Wall puts all images on one page without a regular pattern, as the stones of a wall. The images become smaller until they fit.
//
// Parameters:
//   - images: the images. They do not change. There must be one or more.
//   - o: the settings.
func Wall(images []*raster.Image, o WallOptions) (*raster.Image, error) {
	page := wallSize(images)
	if o.Size != "" {
		page = geometry.Rect{}
		geometry.Absolute(o.Size, &page)
	}
	if page.Width <= 0 || page.Height <= 0 {
		return nil, geometry.ErrInvalid
	}
	stones := arrangeWall(images, page, o.BestFit)
	if stones == nil {
		return nil, ErrNoSpace
	}
	m, err := newPage(page.Width, page.Height, o.Background)
	if err != nil {
		return nil, err
	}
	width, height := 0, 0
	for i, r := range stones {
		small, err := transform.Resize(images[i], r.Width-2*page.X, r.Height-2*page.Y, o.Filter)
		if err != nil {
			return nil, err
		}
		c := o.Compose
		c.X, c.Y, c.Area = r.X+page.X, r.Y+page.Y, composite.SourceArea
		if m, err = composite.Draw(m, small, o.Method, c); err != nil {
			return nil, err
		}
		if o.Finish != nil {
			if m, err = o.Finish(m, i, small, float64(c.X), float64(r.Height+r.Y)-float64(page.Y)/2+4); err != nil {
				return nil, err
			}
		}
		width, height = max(width, r.X+r.Width), max(height, r.Y+r.Height+page.Y+2)
	}
	if o.Size != "" {
		return m, nil
	}
	m, err = transform.Extent(m, width, height, 0, 0, o.Background)
	if err == nil {
		m.Page = raster.Page{}
	}
	return m, err
}

// wallSize returns a size for the page, and the space around each image.
//
// Parameters:
//   - images: the images.
func wallSize(images []*raster.Image) geometry.Rect {
	r := geometry.Rect{}
	for _, m := range images {
		r.Width, r.Height = r.Width+m.Width(), r.Height+m.Height()
	}
	space := func(size int) int { return int(math.Pow(float64(size), 0.4)) }
	r.Width, r.Height = max(r.Width/7, 1), max(r.Height/7, 1)
	r.X, r.Y = space(r.Width), space(r.Height)
	return r
}

// arrangeWall returns the areas of the images on the page, together with the space around them. The result is nil if there is not sufficient
// space for very small images.
//
// Parameters:
//   - images: the images.
//   - page: the size of the page, and the space around each image.
//   - best: refer to WallOptions.BestFit.
func arrangeWall(images []*raster.Image, page geometry.Rect, best bool) []geometry.Rect {
	stones := make([]geometry.Rect, len(images))
	order := make([]int, len(images))
	const steps = 20
	for step := steps; step > 0; step-- {
		size := func(pixels, space int) int {
			return max(int(float64(0.05*float64(step)*float64(pixels))+float64(2*space)), 0)
		}
		for i, m := range images {
			stones[i] = geometry.Rect{Width: size(m.Width(), page.X), Height: size(m.Height(), page.Y)}
			if stones[i].Width <= 2*page.X || stones[i].Height <= 2*page.Y {
				return nil
			}
			order[i] = i
		}
		// The highest stones are the first ones.
		slices.SortStableFunc(order, func(a, b int) int {
			return cmp.Or(cmp.Compare(stones[b].Height, stones[a].Height), cmp.Compare(stones[b].Width, stones[a].Width))
		})
		if pack(stones, order, page, best) {
			return stones
		}
	}
	return nil
}

// pack finds the positions for areas. It tells if there is sufficient space for all of them.
//
// Parameters:
//   - stones: the areas. The function sets their positions.
//   - order: the sequence for the work.
//   - page: the size of the page.
//   - best: refer to WallOptions.BestFit.
func pack(stones []geometry.Rect, order []int, page geometry.Rect, best bool) bool {
	s := skyline{width: page.Width, height: page.Height, steps: []corner{{0, 0}, {page.Width, math.MaxInt}}}
	for _, i := range order {
		if !s.add(&stones[i], best) {
			return false
		}
	}
	return true
}

// corner is the position where a step of a [skyline] starts.
type corner struct{ x, y int }

// skyline is the line between the areas that are in use and the free space. It has a step for each change of its height. The last step
// is the end of the page.
type skyline struct {
	width, height int
	steps         []corner
}

// lowest returns the first position in the free space for an area, and the number of the pixels that then stay empty.
//
// Parameters:
//   - first: the step where the area starts.
//   - x, width: the area.
func (s *skyline) lowest(first, x, width int) (y, waste int) {
	done := 0
	for i := first; i+1 < len(s.steps) && s.steps[i].x < x+width; i++ {
		step, next := s.steps[i], s.steps[i+1]
		if step.y > y {
			waste += done * (step.y - y)
			y = step.y
			done += next.x - max(step.x, x)
			continue
		}
		part := min(next.x-step.x, width-done)
		waste += part * (y - step.y)
		done += part
	}
	return y, waste
}

// find returns a position for an area and the step where it starts. The step is negative if there is no position.
//
// Parameters:
//   - width, height: the size of the area.
//   - best: refer to WallOptions.BestFit.
func (s *skyline) find(width, height int, best bool) (x, y, step int) {
	step = -1
	if width > s.width || height > s.height {
		return 0, 0, step
	}
	y = math.MaxInt
	least := math.MaxInt
	for i := 0; i < len(s.steps) && s.steps[i].x+width <= s.width; i++ { // The left side of the area is at a step.
		top, waste := s.lowest(i, s.steps[i].x, width)
		if top < y && !best || best && top+height <= s.height && (top < y || top == y && waste < least) {
			x, y, step, least = s.steps[i].x, top, i, waste
		}
	}
	if !best {
		return x, y, step
	}
	first := 0
	for _, end := range s.steps { // The right side of the area is at a step.
		if end.x < width {
			continue
		}
		left := end.x - width
		for first+1 < len(s.steps) && s.steps[first+1].x <= left {
			first++
		}
		top, waste := s.lowest(first, left, width)
		if top+height > s.height || top > y {
			continue
		}
		if top < y || waste < least || waste == least && left < x {
			x, y, step, least = left, top, first, waste
		}
	}
	return x, y, step
}

// add puts an area on the page. It tells if there is sufficient space.
//
// Parameters:
//   - r: the area. The function sets its position.
//   - best: refer to WallOptions.BestFit.
func (s *skyline) add(r *geometry.Rect, best bool) bool {
	x, y, step := s.find(r.Width, r.Height, best)
	if step < 0 || y+r.Height > s.height {
		return false
	}
	r.X, r.Y = x, y
	if s.steps[step].x < x {
		step++
	}
	end := step // The steps below the area are not necessary.
	for end+1 < len(s.steps) && s.steps[end+1].x <= x+r.Width {
		end++
	}
	s.steps[end].x = max(s.steps[end].x, x+r.Width)
	s.steps = slices.Replace(s.steps, step, end, corner{x, y + r.Height})
	return true
}

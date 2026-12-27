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

// Changed: ported to Go from MagickCore/layer.c in ImageMagick 7.1.2-39.

package layers

import (
	"slices"

	"github.com/avsuite-go/picturemagic/composite"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// Bounds tells how [Merge] calculates the size of the result.
type Bounds uint8

// These are the values of [Bounds].
const (
	AllLayers Bounds = iota // The smallest area with all images.
	FirstPage               // The page of the first image.
	WidePage                // The page of the first image, but larger if an image is outside of it at the right or below.
)

// Layer is an image in a list.
type Layer struct {
	*raster.Image
	Method  composite.Method // The method that puts the image on the images below it in [Merge].
	Gravity geometry.Gravity // The position of a small image in [Append] and [Smush].
}

// Merge puts all images on a canvas with the background color of the first image. The page of an image gives its position.
//
// Parameters:
//   - list: the images, from the bottom to the top. They do not change.
//   - bounds: the size of the canvas.
//   - o: the settings for the methods. The function sets the position and the area.
func Merge(list []Layer, bounds Bounds, o composite.Options) (*raster.Image, error) {
	page, width, height := area(list, bounds)
	first := list[0]
	canvas, err := transform.NewCanvas(first.Image, width, height, first.Background)
	if err != nil {
		return nil, err
	}
	if canvas, err = canvas.Direct(true, false); err != nil { // The result always has an alpha channel.
		return nil, err
	}
	canvas.Page, canvas.Animation.Dispose, canvas.AlphaMode = page, raster.DisposeUnknown, raster.AlphaBlend
	o.Area = composite.SourceArea
	for _, layer := range list {
		o.X, o.Y = layer.Page.X-page.X, layer.Page.Y-page.Y
		if canvas, err = composite.Draw(canvas, layer.Image, layer.Method, o); err != nil {
			return nil, err
		}
	}
	return canvas, nil
}

// TrimBounds returns the pages for a list of images. The new page is the smallest area with all images, and the positions are
// relative to it.
//
// Parameters:
//   - list: the images. They do not change.
func TrimBounds(list []Layer) []raster.Page {
	page, width, height := area(list, AllLayers)
	pages := make([]raster.Page, len(list))
	for i, layer := range list {
		pages[i] = raster.Page{Width: width, Height: height, X: layer.Page.X - page.X, Y: layer.Page.Y - page.Y}
	}
	return pages
}

// area calculates the size of the canvas and its page.
//
// Parameters:
//   - list, bounds: refer to [Merge].
func area(list []Layer, bounds Bounds) (page raster.Page, width, height int) {
	page, width, height = list[0].Page, list[0].Width(), list[0].Height()
	if bounds != AllLayers {
		if page.Width > 0 {
			width = page.Width
		}
		if page.Height > 0 {
			height = page.Height
		}
		page.X, page.Y = 0, 0
	}
	if bounds != FirstPage {
		for _, layer := range list {
			x, y := layer.Page.X, layer.Page.Y
			if bounds == AllLayers {
				width, height = width+max(page.X-x, 0), height+max(page.Y-y, 0)
				page.X, page.Y = min(page.X, x), min(page.Y, y)
			}
			width, height = max(width, x+layer.Width()-page.X), max(height, y+layer.Height()-page.Y)
		}
	}
	if bounds == WidePage {
		page.Width, page.Height = width, height
	}
	if page.Width == 0 {
		page.Width = width + max(page.X, 0)
	}
	if page.Height == 0 {
		page.Height = height + max(page.Y, 0)
	}
	return page, width, height
}

// Compose puts one list of images on another list. If one of the lists has only one image, the function uses it for all images of the
// other list. If a list is shorter than the other one, the images without a partner do not change.
//
// Parameters:
//   - canvases: the images below. They do not change.
//   - sources: the images on top. They do not change.
//   - x, y: the position of the page of the sources on the page of the canvases.
//   - draw: puts a source on a canvas at a position and returns a new image. The first two arguments are the numbers of the images.
func Compose(canvases, sources []*raster.Image, x, y int, draw func(canvas, source, x, y int) (*raster.Image, error)) ([]*raster.Image, error) {
	results := slices.Clone(canvases)
	repeated := len(canvases) == 1 && len(sources) > 1
	if repeated {
		results = make([]*raster.Image, len(sources))
	}
	for i := range results {
		below, above := min(i, len(canvases)-1), i
		if len(sources) == 1 {
			above = 0
		} else if above >= len(sources) {
			break
		}
		canvas, source := canvases[below], sources[above]
		m, err := draw(below, above, x+source.Page.X-canvas.Page.X, y+source.Page.Y-canvas.Page.Y)
		if err != nil {
			return nil, err
		}
		if repeated { // The canvas gets the times of the animation.
			m = m.Clone()
			m.Animation.Delay, m.Animation.Iterations = source.Animation.Delay, source.Animation.Iterations
		}
		results[i] = m
	}
	return results, nil
}

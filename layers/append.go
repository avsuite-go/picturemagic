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

// Changed: ported to Go from MagickCore/image.c in ImageMagick 7.1.2-39.

package layers

import (
	"github.com/avsuite-go/picturemagic/composite"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// Direction is the direction of a list of images in [Append] and [Smush].
type Direction bool

// These are the values of [Direction].
const (
	Down  Direction = false // From the top to the bottom.
	Right Direction = true  // From the left to the right.
)

// Append puts images side by side on a canvas with the background color of the first image.
//
// Parameters:
//   - list: the images. They do not change. The gravity of a layer gives its position across the direction.
//   - d: the direction.
func Append(list []Layer, d Direction) (*raster.Image, error) {
	base, err := common(list)
	if err != nil {
		return nil, err
	}
	canvas, err := newRow(list, d, base, 0)
	if err != nil {
		return nil, err
	}
	canvas.Page = list[0].Page
	for _, layer := range list {
		canvas.Depth = max(canvas.Depth, layer.Depth)
	}
	at := 0
	for _, layer := range list {
		x, y := d.position(canvas, layer, at)
		if canvas, err = composite.Draw(canvas, layer.SetMasks(nil, nil), composite.Copy, composite.Options{X: x, Y: y}); err != nil {
			return nil, err
		}
		at += d.length(layer.Image)
	}
	return canvas, nil
}

// Smush is the same as [Append], but it moves each image toward the image before it, until pixels that are not transparent touch.
//
// Parameters:
//   - list, d: refer to [Append].
//   - space: the distance between the images. It can be negative.
//   - virtual: the method for the positions outside of an image, if the images have different sizes.
//   - o: the settings for [composite.Over]. The function sets the position and the area.
func Smush(list []Layer, d Direction, space int, virtual transform.VirtualPixel, o composite.Options) (*raster.Image, error) {
	canvas, err := newRow(list, d, list[0].Image, space)
	if err != nil {
		return nil, err
	}
	o.Area = composite.SourceArea
	at := 0
	for i, layer := range list {
		if i > 0 {
			free, err := d.gap(canvas, list[i-1], layer, virtual)
			if err != nil {
				return nil, err
			}
			at -= free - space
		}
		o.X, o.Y = d.position(canvas, layer, at)
		if canvas, err = composite.Draw(canvas, layer.Image, composite.Over, o); err != nil {
			return nil, err
		}
		at += d.length(layer.Image)
	}

	// Remove the part of the canvas that is not necessary.
	width, height := d.size(at, d.breadth(canvas))
	if width <= 0 || height <= 0 {
		return nil, raster.ErrSize
	}
	result, err := canvas.NewLike(width, height)
	if err != nil {
		return nil, err
	}
	for y := range min(height, canvas.Height()) {
		copy(result.Row(y), canvas.Row(y))
	}
	return result, nil
}

// common returns an image with the color space and the metadata for a list of images. If the images have different color spaces, it is
// SRGB. The samples and the size are not important.
func common(list []Layer) (*raster.Image, error) {
	first := list[0].Image
	for _, layer := range list[1:] {
		if layer.Space != first.Space {
			small, err := first.NewLike(1, 1)
			if err != nil {
				return nil, err
			}
			return small.Arrange(raster.SRGB)
		}
	}
	return first, nil
}

// newRow makes the canvas for a list of images.
//
// Parameters:
//   - list, d: refer to [Append].
//   - base: the image that gives the color space and the metadata.
//   - space: the distance between the images.
func newRow(list []Layer, d Direction, base *raster.Image, space int) (*raster.Image, error) {
	first := list[0].Image
	along, across, alpha, mode := d.length(first), d.breadth(first), first.Has(raster.Alpha), first.AlphaMode
	for _, layer := range list[1:] {
		along = max(along+d.length(layer.Image)+space, 0)
		across = max(across, d.breadth(layer.Image))
		if layer.Has(raster.Alpha) {
			alpha, mode = true, raster.AlphaBlend
		}
	}
	width, height := d.size(along, across)
	canvas, err := transform.NewCanvas(base, width, height, first.Background)
	if err != nil {
		return nil, err
	}
	if canvas, err = canvas.Direct(alpha, false); err != nil {
		return nil, err
	}
	canvas.AlphaMode = mode
	return canvas, nil
}

// length returns the size of an image in the direction.
func (d Direction) length(m *raster.Image) int {
	if d == Right {
		return m.Width()
	}
	return m.Height()
}

// breadth returns the size of an image across the direction.
func (d Direction) breadth(m *raster.Image) int { return (!d).length(m) }

// size changes two numbers in the direction and across it to a number of columns and a number of rows. It also operates for
// positions.
func (d Direction) size(along, across int) (x, y int) {
	if d == Right {
		return along, across
	}
	return across, along
}

// position returns the position of an image on the canvas.
//
// Parameters:
//   - canvas: the canvas.
//   - layer: the image with its gravity.
//   - along: the position in the direction.
func (d Direction) position(canvas *raster.Image, layer Layer, along int) (x, y int) {
	// ImageMagick puts the canvas on the image, and uses the opposite position. This has an effect on the rounding.
	r := layer.Gravity.Place(layer.Width(), layer.Height(), geometry.Rect{Width: canvas.Width(), Height: canvas.Height()})
	if d == Right {
		return along, -r.Y
	}
	return -r.X, along
}

// gap returns the largest distance that an image can move toward the image before it.
//
// Parameters:
//   - canvas: the canvas.
//   - before, after: the two images.
//   - virtual: the method for the positions outside of an image.
func (d Direction) gap(canvas *raster.Image, before, after Layer, virtual transform.VirtualPixel) (int, error) {
	// clear returns a function that tells if a pixel is transparent. Its parameters are positions on the image along the direction and
	// on the canvas across it.
	clear := func(layer Layer) (func(along, across int) bool, error) {
		sampler, err := transform.NewSampler(layer.Image, virtual, transform.InterpolateInteger)
		if err != nil {
			return nil, err
		}
		x, y := d.position(canvas, layer, 0)
		return func(along, across int) bool {
			column, row := d.size(along, across)
			color, _ := sampler.At(float64(column-x), float64(row-y))
			return color[raster.Alpha] == 0
		}, nil
	}
	clearBefore, err := clear(before)
	if err != nil {
		return 0, err
	}
	clearAfter, err := clear(after)
	if err != nil {
		return 0, err
	}
	last, count := d.length(before.Image)-1, d.length(after.Image)
	free := count
	for across := range d.breadth(canvas) {
		n := 0 // The transparent pixels between the two images.
		for n < last && n < free && clearBefore(last-n, across) {
			n++
		}
		for i := 0; i < count && n < free && clearAfter(i, across); i++ {
			n++
		}
		free = min(free, n)
	}
	return free, nil
}

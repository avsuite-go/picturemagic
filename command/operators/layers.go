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
	"fmt"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/command"
	"github.com/avsuite-go/picturemagic/composite"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/layers"
	"github.com/avsuite-go/picturemagic/raster"
)

// listFunc is the type of the function [command.Handler.List].
type listFunc = func(*command.Call, []*command.Picture) ([]*command.Picture, error)

// layerMethods has the methods of the option -layers. The keys are the names from ImageMagick.
var layerMethods = map[string]listFunc{
	"Coalesce":             redraw(layers.Coalesce),
	"CompareAny":           compareLayers(layers.AnyChange),
	"CompareClear":         compareLayers(layers.ClearChange),
	"CompareOverlay":       compareLayers(layers.OverlayChange),
	"Composite":            composeLayers,
	"Dispose":              redraw(layers.Dispose),
	"Flatten":              merge(layers.FirstPage),
	"Merge":                merge(layers.AllLayers),
	"Mosaic":               merge(layers.WidePage),
	"Optimize":             optimize,
	"OptimizeFrame":        optimizeFrames(false),
	"OptimizePlus":         optimizeFrames(true),
	"OptimizeTransparency": hideUnchanged,
	"RemoveDups":           removeDuplicates,
	"RemoveZero":           removeZeroDelay,
	"TrimBounds":           trimBounds,
}

// init registers the options for lists of images that belong together.
func init() {
	command.Register("coalesce", command.Handler{List: redraw(layers.Coalesce)})
	command.Register("deconstruct", command.Handler{List: func(c *command.Call, pictures []*command.Picture) ([]*command.Picture, error) {
		c.Warn(errors.New("option has been replaced '-deconstruct', use \"-layers CompareAny\""))
		return compareLayers(layers.AnyChange)(c, pictures)
	}})
	command.Register("layers", command.Handler{List: func(c *command.Call, pictures []*command.Picture) ([]*command.Picture, error) {
		name, known := command.MatchName("layers", c.Arg())
		if !known {
			return nil, c.Invalid(c.Arg())
		}
		method := layerMethods[name]
		if method == nil {
			return nil, fmt.Errorf("-layers %s: %w", name, format.ErrUnsupported)
		}
		return method(c, pictures)
	}})
}

// redraw is the same as [sequence], for an operation that puts the images on a copy of the first image. The results thus have the
// selection of channels of the first image.
func redraw(change func([]*raster.Image) ([]*raster.Image, error)) listFunc {
	return func(c *command.Call, pictures []*command.Picture) ([]*command.Picture, error) {
		results, err := sequence(change)(c, pictures)
		for _, p := range results {
			p.Selection = pictures[0].Selection
		}
		return results, err
	}
}

// parts returns the pictures for results that do not have the same number of images as the input.
//
// Parameters:
//   - pictures: the input.
//   - results: the images with their positions in the input.
//   - err: the error of the operation, or nil.
func parts(pictures []*command.Picture, results []layers.Part, err error) ([]*command.Picture, error) {
	if err != nil {
		return nil, err
	}
	list := make([]*command.Picture, len(results))
	for i, part := range results {
		list[i] = pictures[part.Source].With(part.Image)
	}
	return list, nil
}

// compareLayers makes the function that cuts each image to the area that is different from the image before it.
//
// Parameters:
//   - kind: the pixels that are important.
func compareLayers(kind layers.Change) listFunc {
	return func(c *command.Call, pictures []*command.Picture) ([]*command.Picture, error) {
		results, err := layers.Compare(images(pictures), kind, composition(c, pictures[0]).Fuzz)
		return parts(pictures, results, err)
	}
}

// optimizeFrames makes the function that cuts the images of an animation to the areas that change.
//
// Parameters:
//   - add: the function can add and remove images.
func optimizeFrames(add bool) listFunc {
	return func(c *command.Call, pictures []*command.Picture) ([]*command.Picture, error) {
		results, err := layers.Optimize(images(pictures), composition(c, pictures[0]).Fuzz, add)
		return parts(pictures, results, err)
	}
}

// hideUnchanged makes the pixels transparent that are the same as the pixels behind them.
func hideUnchanged(c *command.Call, pictures []*command.Picture) ([]*command.Picture, error) {
	return sequence(func(list []*raster.Image) ([]*raster.Image, error) {
		return layers.HideUnchanged(list, func(i int) composite.Options { return composition(c, pictures[i]) })
	})(c, pictures)
}

// optimize does all steps that make the file of an animation small. The results have one palette.
func optimize(c *command.Call, pictures []*command.Picture) ([]*command.Picture, error) {
	reduceAll := sequence(func(list []*raster.Image) ([]*raster.Image, error) {
		return colors.ReduceAll(list, reduction(c, pictures[0]))
	})
	var err error
	for _, change := range []listFunc{redraw(layers.Coalesce), optimizeFrames(false), hideUnchanged, reduceAll} {
		if pictures, err = change(c, pictures); err != nil {
			return nil, err
		}
	}
	return pictures, nil
}

// removeDuplicates removes each image that is the same as the image after it.
func removeDuplicates(c *command.Call, pictures []*command.Picture) ([]*command.Picture, error) {
	return parts(pictures, layers.RemoveDuplicates(images(pictures), composition(c, pictures[0]).Fuzz), nil)
}

// removeZeroDelay removes the images without a time. It changes nothing if no image has a time.
func removeZeroDelay(c *command.Call, pictures []*command.Picture) ([]*command.Picture, error) {
	results := layers.RemoveZeroDelay(images(pictures))
	if len(results) == 0 {
		c.Warn(fmt.Errorf("zero time animation '%s'", pictures[0].File))
		return pictures, nil
	}
	return parts(pictures, results, nil)
}

// sequence makes the function [command.Handler.List] for an operation that gives one image for each image.
//
// Parameters:
//   - change: the operation. It must not change its input.
func sequence(change func([]*raster.Image) ([]*raster.Image, error)) listFunc {
	return func(_ *command.Call, pictures []*command.Picture) ([]*command.Picture, error) {
		changed, err := change(images(pictures))
		if err != nil {
			return nil, err
		}
		results := make([]*command.Picture, len(changed))
		for i, m := range changed {
			results[i] = pictures[i].With(m)
		}
		return results, nil
	}
}

// images returns the images without the other information.
func images(pictures []*command.Picture) []*raster.Image {
	list := make([]*raster.Image, len(pictures))
	for i, p := range pictures {
		list[i] = p.Image
	}
	return list
}

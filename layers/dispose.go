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
	"github.com/avsuite-go/picturemagic/composite"
	"github.com/avsuite-go/picturemagic/raster"
)

// screen has the pixels of an animation between two images.
type screen struct{ *raster.Image }

// newScreen returns a transparent screen for an animation.
//
// Parameters:
//   - first: the first image. Its page gives the size.
func newScreen(first *raster.Image) (*screen, error) {
	canvas, err := newCanvas(first, true)
	return &screen{canvas}, err
}

// show puts an image on the screen, and then does its [raster.Dispose].
//
// Parameters:
//   - m: the image. It does not change.
func (s *screen) show(m *raster.Image) error {
	if m.Animation.Dispose == raster.DisposePrevious {
		return nil
	}
	next, err := covered(s.Image, m, true)
	if err == nil && m.Animation.Dispose == raster.DisposeBackground {
		next, err = cleared(next, visible(next, m))
	}
	if err == nil {
		s.Image = next
	}
	return err
}

// Dispose returns the pixels that stay after each image of an animation, when its time ends. Each result has the size of the page.
//
// Parameters:
//   - images: the images in their order. They do not change.
func Dispose(images []*raster.Image) ([]*raster.Image, error) {
	if len(images) == 0 {
		return nil, nil
	}
	s, err := newScreen(images[0])
	if err != nil {
		return nil, err
	}
	results := make([]*raster.Image, len(images))
	for i, m := range images {
		if err := s.show(m); err != nil {
			return nil, err
		}
		result := *s.Image // The results can have the same samples, because the screen makes a new image for each change.
		result.Metadata, result.Depth = m.Metadata.Clone(), m.Depth
		result.Page.X, result.Page.Y = 0, 0
		results[i] = &result
	}
	return results, nil
}

// HideUnchanged makes the pixels transparent that are the same as the pixels behind them. The files of some formats are then smaller.
// The first image does not change.
//
// Parameters:
//   - images: the images in their order. They do not change.
//   - options: returns the settings for an image: the channels, and the distance between two colors that are the same.
func HideUnchanged(images []*raster.Image, options func(i int) composite.Options) ([]*raster.Image, error) {
	if len(images) == 0 {
		return nil, nil
	}
	s, err := newScreen(images[0])
	if err != nil {
		return nil, err
	}
	results := make([]*raster.Image, len(images))
	for i, m := range images {
		if i > 0 {
			o := options(i)
			o.X, o.Y, o.Area = -m.Page.X, -m.Page.Y, composite.SourceArea
			if m, err = composite.Apply(m, s.Image, composite.ChangeMask, o); err != nil {
				return nil, err
			}
		}
		if err := s.show(m); err != nil {
			return nil, err
		}
		results[i] = m
	}
	return results, nil
}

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
	"github.com/avsuite-go/picturemagic/command"
	"github.com/avsuite-go/picturemagic/layers"
	"github.com/avsuite-go/picturemagic/raster"
)

// init registers the options for lists of images that belong together.
func init() {
	command.Register("coalesce", command.Handler{List: sequence(layers.Coalesce)})
}

// sequence makes the function [command.Handler.List] for an operation that gives one image for each image.
//
// Parameters:
//   - change: the operation. It must not change its input.
func sequence(change func([]*raster.Image) ([]*raster.Image, error)) func(*command.Call, []*command.Picture) ([]*command.Picture, error) {
	return func(_ *command.Call, pictures []*command.Picture) ([]*command.Picture, error) {
		images := make([]*raster.Image, len(pictures))
		for i, p := range pictures {
			images[i] = p.Image
		}
		images, err := change(images)
		if err != nil {
			return nil, err
		}
		results := make([]*command.Picture, len(images))
		for i, m := range images {
			results[i] = pictures[i].With(m)
		}
		return results, nil
	}
}

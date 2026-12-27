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

// Changed: ported to Go from CLISimpleOperatorImage and CLIListOperatorImages in MagickWand/operation.c in ImageMagick 7.1.2-39.

package operators

import (
	"fmt"

	"github.com/avsuite-go/picturemagic/channels"
	"github.com/avsuite-go/picturemagic/command"
	"github.com/avsuite-go/picturemagic/raster"
)

// init registers the options that divide images into channels, and that make images from channels.
func init() {
	command.Register("separate", command.Handler{Image: func(c *command.Call, p *command.Picture) ([]*command.Picture, error) {
		images, err := channels.Separate(p.Image, p.Selection)
		results := derived(p, images)
		for _, result := range results {
			result.Selection = 0
		}
		return results, err
	}})
	command.Register("combine", command.Handler{List: combine})
	command.Register("channel-fx", command.Handler{List: func(c *command.Call, list []*command.Picture) ([]*command.Picture, error) {
		images, err := channels.Mix(pixels(list), c.Arg())
		return derived(list[0], images), err
	}})
}

// derived returns pictures for new images, with the settings of the picture that they come from.
func derived(p *command.Picture, images []*raster.Image) []*command.Picture {
	results := make([]*command.Picture, len(images))
	for i, m := range images {
		results[i] = p.With(m)
	}
	return results
}

// pixels returns the images of a list of pictures.
func pixels(list []*command.Picture) []*raster.Image {
	images := make([]*raster.Image, len(list))
	for i, p := range list {
		images[i] = p.Image
	}
	return images
}

// combine makes one image from the brightness of all images. The argument of the option "+combine" is the color space.
func combine(c *command.Call, list []*command.Picture) ([]*command.Picture, error) {
	images := pixels(list)
	space := channels.CombinedSpace(images)
	if c.Plus() {
		name, _ := command.MatchName("colorspace", c.Arg())
		var known bool
		if space, known = raster.ParseColorspace(name); !known {
			return nil, fmt.Errorf("unrecognized colorspace '%s' '%s'", c.Option.Name, c.Arg())
		}
	}
	m, err := channels.Combine(images, space)
	if err != nil {
		return nil, err
	}
	return []*command.Picture{list[0].With(m)}, nil
}

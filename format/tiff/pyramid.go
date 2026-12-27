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

// Changed: ported to Go from coders/tiff.c in ImageMagick 7.1.2-39.

package tiff

import (
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// smallestLevel is the usual limit for the width and the height. An image with this size gets no smaller version.
const smallestLevel = 64

// pyramid returns a list with the images and smaller versions of them. Each version has half the size of the previous one.
//
// Parameters:
//   - images: the images.
//   - o: the options. The setting "ptif:pyramid" has the limit for the size, the letter x and the limit for the number of versions.
func pyramid(images []*raster.Image, o *format.EncodeOptions) ([]*raster.Image, error) {
	limits := geometry.Rect{Width: smallestLevel, Height: -1}
	if text, found := o.Defines.Get("ptif:pyramid"); found {
		geometry.Absolute(text, &limits)
	}
	name, _ := o.Defines.Get("filter")
	filter, _ := transform.ParseFilter(name)
	var result []*raster.Image
	for _, m := range images {
		full := *m
		full.Metadata = m.Metadata.Clone()
		full.Properties.Set("tiff:subfiletype", "none")
		result = append(result, &full)
		width, height, resolution := m.Width(), m.Height(), m.Resolution
		for i := 0; width > limits.Width && height > limits.Width && (limits.Height < 0 || i <= limits.Height); i++ {
			width, height = width/2, height/2
			if width == 0 || height == 0 {
				break
			}
			resolution.X, resolution.Y = resolution.X/2, resolution.Y/2
			small, err := transform.Resize(m, width, height, transform.FilterOptions{Filter: filter})
			if err != nil {
				return nil, err
			}
			small.Resolution = resolution
			small.Properties.Set("tiff:subfiletype", subfileNames[subfileReduced])
			result = append(result, small)
		}
	}
	return result, nil
}

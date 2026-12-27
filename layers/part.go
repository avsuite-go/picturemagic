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
	"math"

	"github.com/avsuite-go/picturemagic/raster"
)

// Part is a result of a function that can give a different number of images than it got.
type Part struct {
	*raster.Image
	Source int // The position in the input of the image that this one comes from.
}

// RemoveDuplicates removes each image that is the same as the image after it. The image that stays gets the time of the two images.
//
// Parameters:
//   - images: the images. They do not change.
//   - fuzz: the distance between two colors that are the same, from 0 to [raster.Max].
func RemoveDuplicates(images []*raster.Image, fuzz float64) []Part {
	var results []Part
	var time raster.Animation // The time of the image before, with the time of the images that are not in the results.
	for i, m := range images {
		if i > 0 && same(images[i-1], m, fuzz) {
			merged := *m
			merged.Metadata = m.Metadata.Clone()
			merged.Animation.Delay, merged.Animation.Ticks = ticks(milliseconds(time) + milliseconds(m.Animation))
			merged.Animation.Iterations = time.Iterations
			results, m = results[:len(results)-1], &merged
		}
		time = m.Animation
		results = append(results, Part{m, i})
	}
	return results
}

// same tells if two images have the same position, size and colors.
//
// Parameters:
//   - m, next: the images.
//   - fuzz: refer to [RemoveDuplicates].
func same(m, next *raster.Image, fuzz float64) bool {
	return m.Width() == next.Width() && m.Height() == next.Height() && m.Page.X == next.Page.X && m.Page.Y == next.Page.Y &&
		changes(m, next, AnyChange, fuzz) == nowhere
}

// RemoveZeroDelay removes the images that an animation shows for no time. If this is all of them, the result is empty.
//
// Parameters:
//   - images: the images. They do not change.
func RemoveZeroDelay(images []*raster.Image) []Part {
	var results []Part
	for i, m := range images {
		if m.Animation.Delay != 0 {
			results = append(results, Part{m, i})
		}
	}
	return results
}

// milliseconds returns the time of an image.
func milliseconds(a raster.Animation) int {
	rate := 1 / math.Max(float64(a.Ticks), 1e-12)
	return int(1000 * float64(a.Delay) * rate)
}

// ticks returns the values of [raster.Animation] for a time in milliseconds.
func ticks(milliseconds int) (delay, rate int) { return milliseconds * 100 / 1000, 100 }

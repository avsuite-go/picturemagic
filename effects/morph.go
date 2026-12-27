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

// Changed: ported to Go from MorphImages in MagickCore/visual-effects.c in ImageMagick 7.1.2-39.

package effects

import (
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// Frame is an image and the settings that belong to it.
type Frame struct {
	Image   *raster.Image
	Options Options
}

// Morph calculates images between two images. The colors and the size change in small steps from the first image to the second one.
//
// Parameters:
//   - from, to: the two images. They do not change.
//   - count: the number of new images.
func Morph(from, to Frame, count int) ([]*raster.Image, error) {
	list := make([]*raster.Image, 0, count)
	from.Options.Filter.Channels, to.Options.Filter.Channels = from.Options.Channels, to.Options.Channels
	for i := range count {
		second := float64(i+1) / float64(count+1)
		first := 1 - second
		mix := func(a, b int) int { return int(float64(first*float64(a)) + float64(second*float64(b)) + 0.5) }
		width, height := mix(from.Image.Width(), to.Image.Width()), mix(from.Image.Height(), to.Image.Height())
		a, err := transform.Resize(from.Image, width, height, from.Options.Filter)
		if err != nil {
			return nil, err
		}
		b, err := transform.Resize(to.Image, width, height, to.Options.Filter)
		if err != nil {
			return nil, err
		}
		if a, err = a.Direct(false, false); err != nil {
			return nil, err
		}
		result, n, step := a.Clone(), len(a.Channels()), len(b.Channels())
		for offset, c := range a.Channels() {
			other := b.Offset(c)
			if other < 0 && b.Space.IsGray() && c < raster.Black {
				other = 0
			}
			if other < 0 {
				continue
			}
			// The second image replaces the channels that are not selected.
			share := first
			weight := second
			if !a.Changes(from.Options.Channels, c) {
				share, weight = 0, 1
			}
			for x, z := offset, other; x < len(result.Pix); x, z = x+n, z+step {
				result.Pix[x] = raster.Sample(float64(share*float64(a.Pix[x])) + float64(weight*float64(b.Pix[z])))
			}
		}
		if result, err = result.Protect(a, 0); err != nil {
			return nil, err
		}
		list = append(list, result)
	}
	return list, nil
}

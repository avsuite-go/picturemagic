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
	"sync"

	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// Change selects the pixels that [Compare] looks for.
type Change uint8

// These are the values of [Change].
const (
	AnyChange     Change = iota // The two pixels are different.
	ClearChange                 // The pixel becomes transparent.
	OverlayChange               // The two pixels are different, and the second pixel is not transparent.
)

// Compare cuts each image to the area that is different from the image before it. The first image does not change. An image without a
// difference is not in the results.
//
// Parameters:
//   - images: the images. They do not change.
//   - kind: the pixels that are important.
//   - fuzz: the distance between two colors that are the same, from 0 to [raster.Max].
func Compare(images []*raster.Image, kind Change, fuzz float64) ([]Part, error) {
	if len(images) == 0 {
		return nil, nil
	}
	canvas, err := newCanvas(images[0], true)
	if err != nil {
		return nil, err
	}
	overlay(canvas, images[0], false)
	results := []Part{{images[0], 0}}
	for i, m := range images[1:] {
		next, err := covered(canvas, m, false)
		if err != nil {
			return nil, err
		}
		area := changes(canvas, next, kind, fuzz)
		if canvas = next; area == nowhere {
			continue
		}
		part, err := cut(m, area)
		if err != nil {
			return nil, err
		}
		results = append(results, Part{part, i + 1})
	}
	return results, nil
}

// cut returns the part of an image in an area of the page. If the image has no pixel there, the result is one transparent pixel.
//
// Parameters:
//   - m: the image. It does not change.
//   - area: the area.
func cut(m *raster.Image, area box) (*raster.Image, error) {
	part, err := transform.Crop(m, area.width(), area.height(), area.left, area.top)
	if part == nil {
		return nil, err
	}
	return part, nil
}

// changes returns the smallest area with all pixels that change, or [nowhere].
//
// Parameters:
//   - before, after: the images. They have the same size.
//   - kind: the pixels that are important.
//   - fuzz: the distance between two colors that are the same.
func changes(before, after *raster.Image, kind Change, fuzz float64) box {
	var lock sync.Mutex
	result := nowhere
	alike := slices.Equal(before.Channels(), after.Channels())
	width := before.Width()
	parallel.Rows(before.Height(), func(y, end int) {
		area := nowhere
		for ; y < end; y++ {
			if alike && slices.Equal(before.Row(y), after.Row(y)) {
				continue
			}
			left := 0
			for left < width && !differs(before, after, left, y, kind, fuzz) {
				left++
			}
			if left == width {
				continue
			}
			// The pixels that are already in the area are not important.
			right := width
			for right > max(area.right, left+1) && !differs(before, after, right-1, y, kind, fuzz) {
				right--
			}
			area = area.union(box{left, y, right, y + 1})
		}
		lock.Lock()
		defer lock.Unlock()
		result = result.union(area)
	})
	return result
}

// differs tells if a pixel changes.
//
// Parameters:
//   - before, after: the images.
//   - x, y: the position of the pixel.
//   - kind, fuzz: refer to [changes].
func differs(before, after *raster.Image, x, y int, kind Change, fuzz float64) bool {
	const half = raster.Max / 2.0
	old, now := before.ColorAt(x, y), after.ColorAt(x, y)
	if old == now {
		return false
	}
	switch {
	case kind == ClearChange:
		return old.Alpha >= half && now.Alpha < half
	case kind == OverlayChange && now.Alpha < half:
		return false
	}
	k := raster.NewMatcher(before, now, fuzz, fuzz)
	return !k.Match(before.Row(y)[x*len(before.Channels()):])
}

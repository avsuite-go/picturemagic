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

// Changed: ported to Go from MagickCore/image.c, quantum.c and coders/rgb.c in ImageMagick 7.1.2-39.

package raw

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/internal/names"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/raster"
)

// errSize is the error if the caller does not give the size of the image.
var errSize = errors.New("must specify image size")

// reader has the settings that all readers use.
type reader struct {
	*format.Source
	options *format.DecodeOptions
	// width and height are the size of the image.
	width, height int
	// file is the size of the image in the file, and the position of the wanted image in it.
	file geometry.Rect
	// offset is the number after the size. It is usually the number of bytes to skip.
	offset int
	// depth is the number of bits of a sample. The value 0 tells that the caller did not give it.
	depth int
}

// newReader reads the settings "size", "extract" and "depth". It does not skip the bytes at the start.
//
// Parameters:
//   - s: the file.
//   - o: the options with the settings.
func newReader(s *format.Source, o *format.DecodeOptions) (*reader, error) {
	r := &reader{Source: s, options: o}
	if text, found := o.Defines.Get("size"); found {
		geometry.Absolute(text, &r.file)
	}
	r.width, r.height, r.offset = r.file.Width, r.file.Height, r.file.X
	r.file.X, r.file.Y = 0, 0
	if text, found := o.Defines.Get("extract"); found {
		var area geometry.Rect
		if geometry.Absolute(text, &area).Has(geometry.HasX | geometry.HasY) {
			r.width, r.height = area.Width, area.Height
			r.file.X, r.file.Y = area.X, area.Y
		}
	}
	if r.width <= 0 || r.height <= 0 || r.file.Width <= 0 || r.file.Height <= 0 {
		return nil, errSize
	}
	if r.file.Width > math.MaxInt32 || r.file.Height > math.MaxInt32 { // The size of a file must fit into the address range.
		return nil, fmt.Errorf("%d×%d pixels: %w", r.file.Width, r.file.Height, format.ErrLimit)
	}
	if text, found := o.Defines.Get("depth"); found {
		depth, _ := number.Parse(text)
		r.depth = min(max(int(min(depth, 64)), 0), 64)
	}
	return r, nil
}

// skip goes to the first sample.
func (r *reader) skip() error {
	if r.Next(r.offset); r.Short() {
		return r.short()
	}
	return nil
}

// short returns the error for a file that ends too early.
func (r *reader) short() error {
	return fmt.Errorf("the file ends too early: %w", format.ErrCorrupt)
}

// rows returns the bytes of some rows, or an error if the file is too short.
//
// Parameters:
//   - count: the number of rows.
//   - size: the number of bytes of a row.
func (r *reader) rows(count, size int) ([]byte, error) {
	if size <= 0 || count > r.Left()/size {
		return nil, r.short()
	}
	return r.Next(count * size), nil
}

// image makes an image with the wanted size and with a depth.
//
// Parameters:
//   - space: the color space.
//   - depth: the number of bits of a sample.
//   - more: the channels after the color channels.
func (r *reader) image(space raster.Colorspace, depth int, more ...raster.Channel) (*raster.Image, error) {
	m, err := r.options.NewImage(r.width, r.height, space, more...)
	if err == nil {
		m.Depth = depth
	}
	return m, err
}

// all reads images until the file ends. A file that has less than one unit after an image has no more images.
//
// Parameters:
//   - unit: the number of bytes that show that there is one more image.
//   - read: the function that reads one image.
func (r *reader) all(unit int, read func() (*raster.Image, error)) ([]*raster.Image, error) {
	var images []*raster.Image
	for len(images) == 0 || r.Left() >= unit {
		m, err := read()
		if err != nil {
			return nil, err
		}
		images = append(images, m)
	}
	return images, nil
}

// usualDepth is the number of bits of a sample if the caller does not give it.
const usualDepth = 16

// sampleDepth returns the depth of the samples.
func (r *reader) sampleDepth() int {
	if r.depth == 0 {
		return usualDepth
	}
	return r.depth
}

// interlace returns the order of the samples that the caller selected.
func interlace(defines *raster.Properties) raster.Interlace {
	text, _ := defines.Get("interlace")
	order, _ := names.Find[raster.Interlace](text)
	return order
}

// errPartition is the error for the setting that puts each component in its own file.
var errPartition = fmt.Errorf("a file for each component: %w", format.ErrUnsupported)

// dither returns the method for the reduction of the colors.
func dither(defines *raster.Properties) colors.Dither {
	text, found := defines.Get("dither")
	switch {
	case !found, strings.EqualFold(text, "Riemersma"):
		return colors.Riemersma
	case strings.EqualFold(text, "FloydSteinberg"):
		return colors.FloydSteinberg
	}
	return colors.NoDither
}

// sampling returns the numbers of pixels that use the same color sample, from the setting "sampling-factor".
func sampling(defines *raster.Properties) (horizontal, vertical int, err error) {
	horizontal, vertical = 2, 2
	if text, found := defines.Get("sampling-factor"); found {
		v, flags := geometry.Parse(text)
		if flags.Has(geometry.HasWidth) {
			horizontal = int(v.Rho)
		}
		if vertical = horizontal; flags.Has(geometry.HasHeight) {
			vertical = int(v.Sigma)
		}
	}
	if horizontal < 1 || horizontal > 2 || vertical < 1 || vertical > 2 {
		return 0, 0, errSampling(horizontal, vertical)
	}
	return horizontal, vertical, nil
}

// These are the errors for an image that does not have the wanted component.
var (
	errInks  = errors.New("color separated image required")
	errAlpha = errors.New("image does not have an alpha channel")
)

// errSampling returns the error for a sampling factor that is not possible.
func errSampling(horizontal, vertical int) error {
	return errors.New("unexpected sampling factor " + strconv.Itoa(horizontal) + "x" + strconv.Itoa(vertical))
}

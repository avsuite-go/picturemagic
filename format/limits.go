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

package format

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/raster"
)

// Limits has the highest size of the images that a reader accepts. The value zero of a field selects no limit.
type Limits struct {
	Width, Height int   // The size of one image, in pixels.
	Memory        int64 // The number of bytes for the samples of all images in a file.
}

// DefaultLimits is for files from sources that are not known.
var DefaultLimits = Limits{Width: 1 << 20, Height: 1 << 20, Memory: 8 << 30}

// NewImage makes an image, or returns [ErrLimit]. A reader must use this function, and not [raster.New]. It must first make sure
// that the size of the file is sufficient for the pixels, because a small damaged file can give a large size.
//
// Parameters:
//   - width, height: the size in pixels.
//   - space: the color space.
//   - more: the channels after the color channels.
func (o *DecodeOptions) NewImage(width, height int, space raster.Colorspace, more ...raster.Channel) (*raster.Image, error) {
	if err := o.Reserve(1, width, height, len(space.Channels())+len(more)); err != nil {
		return nil, err
	}
	return raster.New(width, height, space, more...)
}

// Reserve counts the memory of images that the reader makes without [DecodeOptions.NewImage]. It returns [ErrLimit] if the images
// are too large.
//
// Parameters:
//   - count: the number of images.
//   - width, height: the size of each image in pixels.
//   - channels: the number of samples of a pixel.
func (o *DecodeOptions) Reserve(count, width, height, channels int) error {
	if width <= 0 || height <= 0 {
		return raster.ErrSize
	}
	l := o.Limits
	if width > math.MaxInt32 || l.Width > 0 && width > l.Width || l.Height > 0 && height > l.Height {
		return fmt.Errorf("%d×%d pixels: %w", width, height, ErrLimit)
	}
	row := 4 * int64(width) * int64(channels)
	if l.Memory > 0 && int64(count) > (l.Memory-o.used)/row/int64(height) {
		return fmt.Errorf("%d×%d pixels: %w", width, height, ErrLimit)
	}
	o.used += row * int64(height) * int64(count)
	return nil
}

// FirstScene returns the first number in the list of images that the user selected. It is for the formats that have the same image in
// several sizes. The second result is false if the user selected nothing.
func (o *DecodeOptions) FirstScene() (int, bool) {
	digits := strings.IndexFunc(o.Scenes+" ", func(c rune) bool { return c < '0' || c > '9' })
	if digits == 0 {
		return 0, false
	}
	number, err := strconv.Atoi(o.Scenes[:digits])
	if err != nil {
		number = math.MaxInt
	}
	return number, true
}

// TargetSize returns the size from the setting "size". A value that the user did not give is 0.
func (o *DecodeOptions) TargetSize() geometry.Rect {
	text, _ := o.Defines.Get("size")
	var size geometry.Rect
	geometry.Absolute(text, &size)
	return size
}

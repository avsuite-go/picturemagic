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

// Changed: ported to Go from coders/histogram.c in ImageMagick 7.1.2-39.

// Package histogram makes a picture with the number of the samples for each intensity. The name is HISTOGRAM.
//
// The picture has a column for each of the 256 intensities. The part of red, green and blue in a column agrees with the number of the
// samples in that channel. The largest number has the full height.
package histogram

import (
	"io"
	"math"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/statistics"
	"github.com/avsuite-go/picturemagic/transform"
)

// Name is the name of the format.
const Name = "HISTOGRAM"

// These are the usual size of the picture, and the number of digits in the comment.
const (
	Width     = 256
	Height    = 200
	precision = 6
)

// levels is the number of the intensities.
const levels = 256

// init registers the name. The command line uses the functions of this package, because the name of the file selects the format. The
// writer here is for other programs. It makes a MIFF file.
func init() {
	format.Register(&format.Format{Name: Name, PrefixOnly: true, Description: "Histogram of the image", Single: true,
		Encode: func(w io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
			m, err := New(images[0], Width, Height, 0)
			if err != nil {
				return err
			}
			if Few(images[0]) {
				m.Properties.Set("comment", Comment(images[0], precision))
			}
			return format.Encode(w, []*raster.Image{m}, "MIFF", o)
		}})
}

// New makes the picture.
//
// Parameters:
//   - m: the image. It does not change.
//   - width, height: the size of the picture. If the width is not 256, there are missing or empty columns at the right.
//   - selection: the channels.
func New(m *raster.Image, width, height int, selection raster.Selection) (*raster.Image, error) {
	black := raster.Color{Alpha: raster.Max}
	result, err := transform.NewFilled(m, width, height, black)
	if err != nil {
		return nil, err
	}
	result.Page = raster.Page{}
	var offsets []int
	for i, c := range m.Channels() {
		if c <= raster.Blue && selection.Has(c) {
			offsets = append(offsets, i)
		}
	}
	counts := count(m, offsets)
	columns := min(width, levels)
	highest := 0
	for _, list := range counts {
		for _, n := range list[:columns] {
			highest = max(highest, n)
		}
	}
	scale := 0.0
	if highest > 0 {
		scale = float64(height) / float64(highest)
	}
	step := len(result.Channels())
	for i, list := range counts {
		for x, n := range list[:columns] {
			top := int(math.Ceil(float64(height) - float64(scale*float64(n)) - 0.5))
			for y := min(max(top, 0), height); y < height; y++ {
				result.Row(y)[x*step+offsets[i]] = raster.Max
			}
		}
	}
	return result, nil
}

// count returns the number of the samples for each intensity in some channels.
//
// Parameters:
//   - m: the image.
//   - offsets: the positions of the channels in a pixel.
func count(m *raster.Image, offsets []int) [][levels]int {
	counts := make([][levels]int, len(offsets))
	step := len(m.Channels())
	parallel.Tasks(len(offsets), func(task int) {
		var list [levels]int // Tasks that write to the same part of the memory are slow.
		for i := offsets[task]; i < len(m.Pix); i += step {
			list[raster.To8(m.Pix[i])]++
		}
		counts[task] = list
	})
	return counts
}

// Few tells if the image has so few colors that ImageMagick puts a list of them into the comment of the picture.
func Few(m *raster.Image) bool {
	if m.Has(raster.Index) {
		return len(m.Palette) <= statistics.ListLimit
	}
	_, few := statistics.Histogram(m, statistics.ListLimit)
	return few
}

// Comment returns the list of all colors of an image.
//
// Parameters:
//   - m: the image.
//   - precision: the number of digits in a number.
func Comment(m *raster.Image, precision int) string {
	entries, _ := statistics.Histogram(m, math.MaxInt)
	return statistics.List(m, entries, precision)
}

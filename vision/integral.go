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

// Changed: ported to Go from IntegralImage in MagickCore/vision.c in ImageMagick 7.1.2-39.

package vision

import "github.com/avsuite-go/picturemagic/raster"

// Integral replaces each sample with the sum of all samples above it and to the left of it.
//
// Parameters:
//   - m: the image. It does not change.
//   - channels: the channels that change.
func Integral(m *raster.Image, channels raster.Selection) *raster.Image {
	result, n := m.Clone(), len(m.Channels())
	for i := range m.Channels() {
		// The C program uses the position in the pixel as the channel. Thus it ignores alpha if the image is not in CMYK.
		// A gray image has red, green and blue. Thus its alpha channel obeys the rules for green.
		if c := raster.Channel(i); !m.Changes(channels, c) || !m.Has(c) && !(m.Space.IsGray() && c < raster.Black) {
			continue
		}
		var above []float32
		for y := range m.Height() {
			row := result.Row(y)
			for x := i; x < len(row); x += n {
				sum := float64(row[x])
				if x >= n {
					sum += float64(row[x-n])
				}
				if above != nil {
					sum += float64(above[x])
					if x >= n {
						sum -= float64(above[x-n])
					}
				}
				row[x] = raster.Sample(sum)
			}
			above = row
		}
	}
	return result
}

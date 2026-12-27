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

// Changed: ported to Go from AdaptiveThresholdImage in MagickCore/threshold.c in ImageMagick 7.1.2-39.

package adaptive

import (
	"math"

	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// ThresholdOptions has the settings of [Threshold].
type ThresholdOptions struct {
	Width, Height int     // The size of the area. If one of them is 0, the image does not change.
	Offset        float64 // The function adds this to the average.
	Channels      raster.Selection
	Virtual       transform.VirtualPixel
}

// Threshold makes each sample black or white. A sample becomes white if it is larger than the average of the area around it. This gives
// good results for text if the light is not the same everywhere.
//
// Parameters:
//   - m: the image. It does not change.
//   - o: the settings.
func Threshold(m *raster.Image, o ThresholdOptions) (*raster.Image, error) {
	if o.Width == 0 || o.Height == 0 {
		return m, nil
	}
	if o.Width > math.MaxInt16 || o.Height > math.MaxInt16 {
		return nil, raster.ErrSize
	}
	view, err := transform.NewView(m, o.Virtual)
	if err != nil {
		return nil, err
	}
	m = view.Image()
	result, n := m.Clone(), len(m.Channels())
	offsets, count := result.Offsets(o.Channels), float64(o.Width*o.Height)
	left, top := o.Width/2, o.Height/2
	parallel.Rows(m.Height(), func(y, end int) {
		window := view.Window(-left, m.Width()+o.Width, o.Height)
		for ; y < end; y++ {
			rows, out := window.Rows(y-top), result.Row(y)
			for _, i := range offsets {
				// The sum moves along the row. The sequence of the calculations is the same as in the C program, because the rounding
				// has an effect in areas with one color.
				sum, old := 0.0, 0.0
				for _, row := range rows {
					for u := range o.Width {
						v := float64(row[u*n+i])
						if sum += v; u == o.Width-1 {
							old += v
						}
					}
				}
				for x := range m.Width() {
					sum -= old
					old = 0
					for _, row := range rows {
						old += float64(row[x*n+i])
						sum += float64(row[(x+o.Width-1)*n+i])
					}
					p := &out[x*n+i]
					if float64(*p) <= sum/count+o.Offset {
						*p = 0
					} else {
						*p = raster.Max
					}
				}
			}
		}
	})
	return result, nil
}

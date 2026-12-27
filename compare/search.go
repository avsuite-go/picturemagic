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

// Changed: ported to Go from SimilarityImage and GetSimilarityMetric in MagickCore/compare.c in ImageMagick 7.1.2-39.

package compare

import (
	"errors"
	"math"
	"sync/atomic"

	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// UsualOverlap is the usual value for [SearchOptions].Overlap.
const UsualOverlap = 0.5

// ErrSmall tells that the image for a search is smaller than the image to find.
var ErrSmall = errors.New("geometry does not contain image")

// SearchOptions are the settings of [Search].
type SearchOptions struct {
	Options // Extend has no effect. Refer to InsideOnly.

	Overlap    float64  // The part of the small image, from 0 to 1, that must be in the large image at a permitted position.
	Threshold  *float64 // Stop after the row in which a result is as good as this value. The value nil prevents this.
	InsideOnly bool     // Compare only the part of the small image that is in the large image, and not the virtual pixels.
}

// Found is the result of [Search].
type Found struct {
	X, Y  int     // The best position of the small image.
	Value float64 // The value of the metric at this position. Refer to [Metric.Likeness].

	// Map has the size of the large image. Its samples show how equal the images are at each position. The value [raster.Max] is for equal
	// images.
	Map *raster.Image
}

// Likeness tells if the values of [Search] for a metric become larger when the images become more equal. The values of the other metrics
// become smaller.
func (m Metric) Likeness() bool { return metrics[m].likeness }

// Search finds the position in a large image at which a small image is most equal to it. It examines each position, and thus the time
// increases with the product of the two areas.
//
// Parameters:
//   - large, small: the images. They do not change.
//   - metric: the method to compare the images.
//   - o: the settings.
func Search(large, small Side, metric Metric, o SearchOptions) (Found, error) {
	if large.Width() < small.Width() || large.Height() < small.Height() {
		return Found{}, ErrSmall
	}
	s := &search{large: large, small: small, metric: metric, SearchOptions: o, worst: math.MaxFloat64}
	if metric.Likeness() {
		s.worst = -math.MaxFloat64
	}
	if err := s.prepare(); err != nil {
		return Found{}, err
	}
	start, err := s.value(0, 0)
	if err != nil {
		return Found{}, err
	}
	rows, err := s.rows(start)
	if err != nil {
		return Found{}, err
	}
	found := Found{Value: start}
	for y, row := range rows {
		for x, v := range row {
			if s.better(v, found.Value) {
				found.X, found.Y, found.Value = x, y, v
			}
		}
	}
	if math.Abs(found.Value) < epsilon {
		found.Value = 0
	}
	found.Map, err = s.draw(rows)
	return found, err
}

// search is the data of one call of [Search].
type search struct {
	SearchOptions
	large, small Side
	metric       Metric
	worst        float64 // The value for a position that is not permitted.

	// For a metric that uses only the differences of samples, the search reads each image one time. These are the rows of the samples.
	limit         float64
	channels      int
	first, second [][]float64
}

// prepare reads the images for [search.simple].
func (s *search) prepare() error {
	if metrics[s.metric].simple == nil || s.large.Page.X != 0 || s.large.Page.Y != 0 ||
		s.large.ReadMask != nil || s.small.ReadMask != nil {
		return nil
	}
	p, err := newPair(s.large, s.small, s.Options)
	if err != nil {
		return err
	}
	s.limit, s.channels = p.limit, len(p.channels)
	s.first, s.second = p.first.rows(), p.second.rows()
	return nil
}

// rows returns the samples of all rows of an image.
func (s *reader) rows() [][]float64 {
	m := s.Image()
	rows := make([][]float64, m.Height())
	parallel.Rows(len(rows), func(y, end int) {
		var pixels []float32
		for ; y < end; y++ {
			rows[y], pixels = s.read(nil, pixels, 0, y, m.Width())
		}
	})
	return rows
}

// simple does the work of [search.value] for a position at which the large image contains all of the small image. The metric must use only
// the differences of samples.
//
// Parameters:
//   - x, y: the position of the small image.
func (s *search) simple(x, y int) float64 {
	n, width := s.channels, s.small.Width()
	// The two groups of sums keep the order of the calculations that Measure has.
	total, one := errorSums{channels: make([]errorSum, n)}, errorSums{channels: make([]errorSum, n)}
	for i, b := range s.second {
		clear(one.channels)
		one.farPixels = 0
		one.addRow(&row{a: s.first[y+i][x*n : (x+width)*n], b: b}, s.limit)
		total.add(&one)
	}
	return total.overall(metrics[s.metric].simple, float64(width)*float64(len(s.second)))
}

// better tells if a value is better than a different one.
//
// Parameters:
//   - v, than: the values.
func (s *search) better(v, than float64) bool {
	if s.metric.Likeness() {
		return v > than
	}
	return v < than
}

// sufficient tells if the search can stop because of a value.
func (s *search) sufficient(v float64) bool {
	return s.Threshold != nil && (s.better(v, *s.Threshold) || s.metric.Likeness() && v == *s.Threshold)
}

// rows returns the values for all positions. The rows after the threshold are not there.
//
// Parameters:
//   - start: the value at the first position.
func (s *search) rows(start float64) ([][]float64, error) {
	rows, problems := make([][]float64, s.large.Height()), make([]error, s.large.Height())
	var last atomic.Int64 // The first row that stops the search. The rows before it are always complete.
	last.Store(int64(len(rows) - 1))
	if s.sufficient(start) {
		last.Store(0)
	}
	parallel.Tasks(len(rows), func(y int) {
		if int64(y) > last.Load() {
			return
		}
		row, stop := make([]float64, s.large.Width()), false
		for x := range row {
			row[x] = s.worst
			if s.permitted(x, y) {
				if row[x], problems[y] = s.value(x, y); problems[y] != nil {
					return
				}
			}
			stop = stop || s.sufficient(row[x])
		}
		rows[y] = row
		for old := last.Load(); stop && int64(y) < old; old = last.Load() {
			last.CompareAndSwap(old, int64(y))
		}
	})
	return rows[:last.Load()+1], errors.Join(problems...)
}

// permitted tells if a sufficient part of the small image is in the large image.
//
// Parameters:
//   - x, y: the position of the small image.
func (s *search) permitted(x, y int) bool {
	width, height := min(s.small.Width(), s.large.Width()-x), min(s.small.Height(), s.large.Height()-y)
	return float64(width)*float64(height) >= float64(s.Overlap*float64(s.small.Width()))*float64(s.small.Height())
}

// value compares the images at one position.
//
// Parameters:
//   - x, y: the position of the small image.
func (s *search) value(x, y int) (float64, error) {
	if s.first != nil && x+s.small.Width() <= s.large.Width() && y+s.small.Height() <= s.large.Height() {
		return s.simple(x, y), nil
	}
	first, second, err := Part(s.large, s.small, s.metric, x, y)
	if err != nil {
		return 0, err
	}
	o := s.Options
	o.Extend = !s.InsideOnly
	p, err := newPair(first, second, o)
	if err != nil {
		return 0, err
	}
	r, err := s.metric.measure(p, &o)
	if err != nil || r.Overall != r.Overall {
		return s.worst, err
	}
	return r.Overall, nil
}

// Part cuts the area of a small image out of a large image. The result is the area and the image to compare with it. [PerceptualHash]
// uses the full images. Thus, for this metric, the function also removes the pixels of the small image that are not in the large image.
//
// Parameters:
//   - large, small: the images. They do not change.
//   - metric: the method to compare the images.
//   - x, y: the position of the small image.
func Part(large, small Side, metric Metric, x, y int) (first, second Side, err error) {
	if large.Image, err = cut(large.Image, small.Width(), small.Height(), x, y); err != nil {
		return large, small, err
	}
	if metric == PerceptualHash && (large.Width() < small.Width() || large.Height() < small.Height()) {
		small.Image, err = cut(small.Image, large.Width(), large.Height(), 0, 0)
	}
	return large, small, err
}

// cut is [transform.Crop], but an area outside of the image gives a transparent pixel and not an error.
//
// Parameters: refer to [transform.Crop].
func cut(m *raster.Image, width, height, x, y int) (*raster.Image, error) {
	result, err := transform.Crop(m, width, height, x, y)
	if result != nil && errors.Is(err, transform.ErrOutside) {
		return result, nil
	}
	return result, err
}

// draw makes the image of the values.
//
// Parameters:
//   - rows: the values. A row that is not there becomes black.
func (s *search) draw(rows [][]float64) (*raster.Image, error) {
	m, err := raster.New(s.large.Width(), s.large.Height(), raster.GRAY)
	if err != nil {
		return nil, err
	}
	m.Depth, m.Metadata = 32, s.large.Metadata.Clone()
	if !s.large.Channels.Has(raster.Red) && !s.large.Channels.Has(raster.Green) && !s.large.Channels.Has(raster.Blue) {
		return m, nil
	}
	for y, row := range rows {
		target := m.Row(y)
		for x, v := range row {
			if !s.metric.Likeness() {
				v = 1 - v
			}
			target[x] = float32(min(max(raster.Max*v, -math.MaxFloat32), math.MaxFloat32))
		}
	}
	return m, nil
}

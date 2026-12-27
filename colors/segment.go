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

// Changed: ported to Go from MagickCore/segment.c in ImageMagick 7.1.2-39.

package colors

import (
	"errors"
	"fmt"
	"io"
	"math"

	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/raster"
)

// ErrClusters tells that [Segment] found more than 256 groups of colors.
var ErrClusters = errors.New("the image has too many groups of colors")

// SegmentOptions has the settings of [Segment].
type SegmentOptions struct {
	Smallest float64   // The smallest group in percent of the pixels. The function ignores groups that are smaller.
	Smooth   float64   // Changes of the histogram that are smaller than this are noise. The value 0 is the same as 1.
	Report   io.Writer // The function writes a list of the groups here. The value nil selects no list.
}

// Segment finds groups of similar colors and gives one color to each group. The result has a palette.
//
// The peaks in the histograms of red, green and blue give the limits of the groups.
//
// Parameters:
//   - m: the image. It does not change.
//   - o: the settings.
func Segment(m *raster.Image, o SegmentOptions) (*raster.Image, error) {
	more := []raster.Channel{raster.Index}
	if m.Has(raster.Alpha) {
		more = append(more, raster.Alpha)
	}
	result, err := m.Arrange(m.Space, more...)
	if err != nil {
		return nil, err
	}
	r, g, b := result.ColorOffsets()
	color := func(p []float32) [3]int {
		return [3]int{int(raster.To8(p[r])), int(raster.To8(p[g])), int(raster.To8(p[b]))}
	}

	n, index := len(result.Channels()), result.Offset(raster.Index)
	var histograms [3][256]float64
	for p := result.Pix; len(p) >= n; p = p[n:] {
		for i, v := range color(p) {
			histograms[i][v]++
		}
	}
	if o.Smooth == 0 {
		o.Smooth = 1
	}
	s := newSegments(&histograms, o.Smooth)
	for p := result.Pix; len(p) >= n; p = p[n:] {
		c := color(p)
		if t := s.find(c); t != nil {
			t.count++
			for i, v := range c {
				t.center[i] += float64(v)
			}
		}
	}
	s.reduce(o.Smallest)
	if o.Report != nil {
		if err := s.report(o); err != nil {
			return nil, err
		}
	}
	if len(s.used) > 256 {
		return nil, ErrClusters
	}
	result.Palette = make([]raster.Color, len(s.used))
	bytes := make([][3]int, len(s.used))
	for i, t := range s.used {
		for j, v := range t.center {
			bytes[i][j] = int(uint8(v + 0.5))
		}
		c := bytes[i]
		result.Palette[i] = raster.Color{Red: raster.From8(uint8(c[0])), Green: raster.From8(uint8(c[1])), Blue: raster.From8(uint8(c[2])), Alpha: raster.Max}
	}
	eachPixel(result, func(p []float32) {
		c := color(p)
		if t := s.find(c); t != nil {
			p[index] = float32(t.id)
		} else {
			p[index] = float32(nearestBytes(bytes, c))
		}
	})
	applyPalette(result)
	return result, nil
}

// nearestBytes returns the position of the color with the smallest distance. The C program calculates the membership of each group with
// the method "fuzzy c-means". The largest membership always belongs to the nearest color, thus the result is the same.
//
// Parameters:
//   - list: the colors.
//   - c: the color to find.
func nearestBytes(list [][3]int, c [3]int) int {
	best, least := 0, math.MaxInt
	for i, v := range list {
		x, y, z := c[0]-v[0], c[1]-v[1], c[2]-v[2]
		if d := x*x + y*y + z*z; d < least {
			best, least = i, d
		}
	}
	return best
}

// span is a part of a histogram with one peak, from the first value to the last value.
type span struct{ first, last int }

// segment is a group of colors. It has one [span] for each channel.
type segment struct {
	id     int // The position in the palette, or a negative number if the program does not use the group.
	spans  [3]span
	center [3]float64 // The sum of the colors, and then the average color.
	count  int
}

// segments has all groups of an image.
type segments struct {
	spans [3][]span
	near  [3][256][]int // The positions of the spans that contain a value. They can overlap.
	all   []segment     // One group for each combination of the spans. The last channel changes first.
	used  []*segment
}

// newSegments finds the groups.
//
// Parameters:
//   - histograms: the number of pixels for each value of red, green and blue.
//   - smooth: refer to [SegmentOptions].
func newSegments(histograms *[3][256]float64, smooth float64) *segments {
	s, all := &segments{}, 1
	for i := range histograms {
		s.spans[i] = findSpans(&histograms[i], smooth)
		all *= len(s.spans[i])
	}
	if all == 0 {
		// One group gets all colors. The values after the first channel without peaks are not known.
		found := true
		for i := range s.spans {
			last := 0
			if found {
				last = 255
			}
			found = found && len(s.spans[i]) > 0
			s.spans[i] = []span{{0, last}}
		}
	}
	for _, red := range s.spans[0] {
		for _, green := range s.spans[1] {
			for _, blue := range s.spans[2] {
				s.all = append(s.all, segment{spans: [3]span{red, green, blue}})
			}
		}
	}
	for i, list := range s.spans {
		s.index(i, list)
	}
	return s
}

// index prepares the search in a channel.
//
// Parameters:
//   - channel: the number of the channel.
//   - list: the spans.
func (s *segments) index(channel int, list []span) {
	const margin = 3
	for v := range 256 {
		s.near[channel][v] = nil
		for i, a := range list {
			if v >= a.first-margin && v <= a.last+margin {
				s.near[channel][v] = append(s.near[channel][v], i)
			}
		}
	}
}

// find returns the first group for a color, or nil if there is none.
func (s *segments) find(c [3]int) *segment {
	for _, i := range s.near[0][c[0]] {
		for _, j := range s.near[1][c[1]] {
			for _, k := range s.near[2][c[2]] {
				if t := &s.all[(i*len(s.spans[1])+j)*len(s.spans[2])+k]; t.id >= 0 {
					return t
				}
			}
		}
	}
	return nil
}

// reduce removes the small groups and calculates the average colors of the others.
//
// Parameters:
//   - smallest: refer to [SegmentOptions].
func (s *segments) reduce(smallest float64) {
	total := 0
	for i := range s.all {
		total += s.all[i].count
	}
	limit := float64(total) * smallest / 100
	for i := range s.all {
		t := &s.all[i]
		if t.count == 0 || float64(t.count) < limit {
			t.id = -1
			continue
		}
		t.id = len(s.used)
		for j := range t.center {
			t.center[j] /= float64(t.count)
		}
		s.used = append(s.used, t)
	}
	if len(s.used) == 0 { // A group for black is necessary, because the palette must have one color.
		s.all = []segment{{}}
		s.used = []*segment{&s.all[0]}
		for i := range s.spans {
			s.spans[i] = []span{{}}
			s.index(i, s.spans[i])
		}
	}
}

// report writes the list of the groups with the same text as the C program.
func (s *segments) report(o SegmentOptions) error {
	var text []byte
	add := func(format string, args ...any) { text = fmt.Appendf(text, format, args...) }
	short := func(v float64) string { return number.Format(v, 6) }
	add("Fuzzy C-means Statistics\n===================\n\n\tCluster Threshold = %s\n\tWeighting Exponent = 2.5\n", short(o.Smallest))
	add("\tTotal Number of Clusters = %d\n\n\n\nNumber of Vectors Per Cluster\n=============================\n\n", len(s.used))
	for _, t := range s.used {
		add("Cluster #%d = %d\n", t.id, t.count)
	}
	add("\n\n\nCluster Extents:        (Vector Size: 3)\n================")
	for _, t := range s.used {
		a := &t.spans
		add("\n\nCluster #%d\n\n%d-%d  %d-%d  %d-%d\n", t.id, a[0].first, a[0].last, a[1].first, a[1].last, a[2].first, a[2].last)
	}
	add("\n\n\nCluster Center Values:        (Vector Size: 3)\n=====================")
	for _, t := range s.used {
		add("\n\nCluster #%d\n\n%s  %s  %s\n", t.id, short(t.center[0]), short(t.center[1]), short(t.center[2]))
	}
	add("\n")
	_, err := o.Report.Write(text)
	return err
}

// blurred is a histogram after a blur.
type blurred struct {
	tau       float64 // The standard deviation of the blur.
	values    [256]float64
	crossings [256]int8 // The positions where the second derivative changes its sign: 1, -1, or 0 for no change.
}

// newBlurred calculates a [blurred].
//
// Parameters:
//   - histogram: the histogram without a blur.
//   - tau: the standard deviation of the blur, or 0 for no blur.
//   - smooth: refer to [SegmentOptions].
func newBlurred(histogram *[256]float64, tau, smooth float64) *blurred {
	s := &blurred{tau: tau, values: *histogram}
	if tau > 0 {
		factor, exponent := number.Reciprocal(tau*math.Sqrt(2*math.Pi)), -number.Reciprocal(2*tau*tau)
		var weights [256]float64
		for x := range weights {
			weights[x] = number.Exp(exponent * float64(x) * float64(x))
			if weights[x] < epsilon {
				break
			}
		}
		for x := range s.values {
			sum := 0.0
			for u, v := range histogram {
				sum += float64(v * weights[max(x-u, u-x)])
			}
			s.values[x] = factor * sum
		}
	}
	second := derive(derive(s.values))
	sign := 0
	for i, v := range second {
		switch {
		case v < smooth && v >= -smooth: // This is noise.
		case v < 0:
			if sign > 0 {
				s.crossings[i] = -1
			}
			sign = 1
		case v > 0:
			if sign < 0 {
				s.crossings[i] = 1
			}
			sign = -1
		}
	}
	return s
}

// derive calculates the derivative of a list. The two ends use a polynomial.
func derive(v [256]float64) (d [256]float64) {
	const n = 255
	d[0] = float64(-1.5*v[0]) + float64(2*v[1]) - float64(0.5*v[2])
	d[n] = float64(0.5*v[n-2]) - float64(2*v[n-1]) + float64(1.5*v[n])
	for i := 1; i < n; i++ {
		d[i] = (v[i+1] - v[i-1]) / 2
	}
	return d
}

// align moves the crossings to the nearest crossings of the next scale, which has a smaller blur. Thus the crossings of all levels make
// lines and not loops.
func (s *blurred) align(next *blurred) {
	for j := range 256 {
		if s.crossings[j] == 0 {
			continue
		}
		left := j - 1
		for left > 0 && next.crossings[left] == 0 {
			left--
		}
		right := j + 1
		for right < 255 && next.crossings[right] == 0 {
			right++
		}
		previous := j - 1
		for previous >= 0 && s.crossings[previous] == 0 {
			previous--
		}
		previous = max(previous, 0)
		// The number of crossings between the two positions must be even.
		even := func(to int) bool {
			count := 0
			for l := previous + 1; l < to; l++ {
				if next.crossings[l] != 0 {
					count++
				}
			}
			return count%2 == 0 && to != previous
		}
		value := s.crossings[j]
		s.crossings[j] = 0
		left, right = max(left, 0), min(right, 255)
		switch {
		case next.crossings[j] != 0 && even(j):
			s.crossings[j] = value
		case even(left):
			s.crossings[left] = value
		case even(right):
			s.crossings[right] = value
		}
	}
}

// interval is a node in a tree. Its children divide the range of the node at the crossings of a scale with a smaller blur.
type interval struct {
	span
	scale          *blurred
	child, sibling *interval

	stability float64 // The range of the blur that keeps the interval.
	mean      float64 // The average stability of the children.
}

// maxIntervals is the largest number of nodes in a list. The C program ignores the others.
const maxIntervals = 600

// leaves adds the nodes without children to a list.
func (n *interval) leaves(list []*interval) []*interval {
	if n == nil {
		return list
	}
	if n.child == nil && len(list) < maxIntervals {
		list = append(list, n)
	}
	return n.child.leaves(n.sibling.leaves(list))
}

// divide adds children to a node.
//
// Parameters:
//   - s: the scale with the crossings.
func (n *interval) divide(s *blurred) {
	next, left := &n.child, n.first
	add := func(right int) {
		*next = &interval{span: span{left, right}, scale: s}
		next, left = &(*next).sibling, right
	}
	for k := n.first + 1; k < n.last; k++ {
		if s.crossings[k] != 0 {
			add(k)
		}
	}
	if left != n.first {
		add(n.last)
	}
}

// measure calculates the stability of a node, its siblings and their children.
func (n *interval) measure() {
	for ; n != nil; n = n.sibling {
		if n.child == nil {
			continue
		}
		n.stability = n.scale.tau - n.child.scale.tau
		n.child.measure()
		sum, count := 0.0, 0.0
		for c := n.child; c != nil; c = c.sibling {
			sum += c.stability
			count++
		}
		n.mean = sum / count
	}
}

// stable adds the nodes to a list that are not less stable than their children.
func (n *interval) stable(list []*interval) []*interval {
	if n == nil {
		return list
	}
	if n.stability >= n.mean {
		if len(list) < maxIntervals {
			list = append(list, n)
		}
		return n.sibling.stable(list)
	}
	return n.child.stable(n.sibling.stable(list))
}

// findSpans finds the peaks in a histogram.
//
// Parameters:
//   - histogram: the number of pixels for each value.
//   - smooth: refer to [SegmentOptions].
func findSpans(histogram *[256]float64, smooth float64) []span {
	const largest, step = float64(float32(5.2)), 0.5
	var levels []*blurred
	for tau := largest; tau >= 0.2; tau -= step {
		levels = append(levels, newBlurred(histogram, tau, smooth))
	}
	levels = append(levels, newBlurred(histogram, 0, smooth))
	for i := len(levels) - 2; i >= 0; i-- {
		levels[i].align(levels[i+1])
	}
	root := &interval{span: span{0, 255}, scale: &blurred{}}
	for _, s := range levels {
		// The two ends are always crossings.
		first, last := 0, 255
		for first < 255 && s.crossings[first] == 0 {
			first++
		}
		s.crossings[0] = -s.crossings[first]
		for last > 0 && s.crossings[last] == 0 {
			last--
		}
		s.crossings[255] = -s.crossings[last]
	}
	for _, s := range levels {
		for _, n := range root.leaves(nil) {
			n.divide(s)
		}
	}
	root.child.measure()

	// Each value gets the position of its peak, or the negative position of its valley.
	var extrema [256]int
	for _, n := range root.child.stable(nil) {
		values, peak := &n.scale.values, n.scale.crossings[n.last] == -1
		best := n.first
		for x := n.first; x <= n.last; x++ {
			if peak && values[x] > values[best] || !peak && values[x] < values[best] {
				best = x
			}
		}
		if best == 0 {
			best = 256
		}
		if !peak {
			best = -best
		}
		for x := n.first; x <= n.last; x++ {
			extrema[x] = best
		}
	}
	var spans []span
	for i := 0; ; {
		for i < 256 && extrema[i] <= 0 {
			i++
		}
		if i == 256 {
			return spans
		}
		first := i
		for i < 256 && extrema[i] >= 0 {
			i++
		}
		spans = append(spans, span{first, i - 1})
	}
}

// SetIndexes sets the pixels of an image with a palette.
//
// Parameters:
//   - m: the image. It has the channel [raster.Index].
//   - list: the number of the color for each pixel.
func SetIndexes(m *raster.Image, list []int) {
	n, index := len(m.Channels()), m.Offset(raster.Index)
	for i, v := range list {
		m.Pix[i*n+index] = float32(v)
	}
	applyPalette(m)
}

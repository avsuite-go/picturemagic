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

// Changed: ported to Go from ConnectedComponentsImage in MagickCore/vision.c in ImageMagick 7.1.2-39.

package vision

import (
	"errors"
	"math"
	"slices"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/raster"
)

const maxObjects = 1 << 16

// ErrObjects tells that [Components] found more than 65536 areas.
var ErrObjects = errors.New("the image has too many areas with different colors")

// Object is an area of pixels that touch each other and have almost the same color.
type Object struct {
	ID      int           // The number of the area. The first pixel of the area gives its position in the sequence.
	Bounds  geometry.Rect // The smallest rectangle that contains the area.
	X, Y    float64       // The average position of the pixels.
	Area    int           // The number of pixels.
	Color   colors.Spec   // The average color.
	Metrics []float64     // The values for [ComponentOptions.Limits], in the same sequence.
}

// Metric is a property of the shape of an [Object].
type Metric uint8

// These are the properties.
const (
	Perimeter    Metric = iota // The length of the edge.
	Circularity                // The value is 1 for a circle, and smaller for all other shapes.
	Diameter                   // The diameter of a circle with the same area.
	MajorAxis                  // The length of the ellipse that is similar to the shape.
	MinorAxis                  // The width of this ellipse.
	Eccentricity               // The value is 0 for a circle, and near 1 for a long ellipse.
	Angle                      // The direction of the ellipse in degrees.
)

// metricNames has the names of all properties.
var metricNames = [...]string{"perimeter", "circularity", "diameter", "major-axis", "minor-axis", "eccentricity", "angle"}

// String returns the name of the property.
func (m Metric) String() string { return metricNames[m] }

// Metrics returns all properties.
func Metrics() []Metric {
	list := make([]Metric, len(metricNames))
	for i := range list {
		list[i] = Metric(i)
	}
	return list
}

// Limits is a range of values. The smallest value is in the range, and the largest value is not.
type Limits struct{ Low, High float64 }

// contains tells if a value is in the range.
func (l Limits) contains(v float64) bool { return v >= l.Low && !(v >= l.High) }

// MetricLimits is the range for a property.
type MetricLimits struct {
	Metric Metric
	Limits
}

// IDRange is a group of areas. A negative number counts from the last area.
type IDRange struct{ First, Last int }

// ComponentOptions has the settings of [Components].
//
// The function removes the areas that do not obey a rule: each area gets the number of the adjacent area with the longest common edge.
// It uses the rules in the sequence of the fields. A rule to keep areas removes all other areas, and replaces the rules before it.
type ComponentOptions struct {
	Diagonal   bool    // Pixels also touch each other at their corners.
	Fuzz       float64 // The permitted difference between adjacent pixels of the same area.
	Background *int    // The number of the background, which the function never removes. The value nil selects the largest area.
	MeanColor  bool    // The result has the average colors of the areas, and not their numbers.

	Area         *Limits        // The permitted number of pixels.
	KeepColors   []raster.Color // The function keeps only the areas with these colors, if there is one or more.
	KeepIDs      []IDRange      // The function keeps only these areas, if there is one or more.
	KeepTop      *int           // The function keeps only the background and this number of the largest areas.
	RemoveColors []raster.Color
	RemoveIDs    []IDRange
	Limits       []MetricLimits // The permitted values for the shape.
}

// component is an [Object] while the function examines the image.
type component struct {
	Object
	sums    [5]float64 // The sums of the samples: red, green, blue, black, alpha.
	remove  bool
	touches int // The length of the common edge with the area that the function removes.
}

// labels has the number of the area for each pixel.
type labels struct {
	width, height int
	ids           []int
	list          []component
}

// Components finds the areas with almost the same color. The result has a palette, and the number of an area is the number of its color.
//
// Parameters:
//   - m: the image. It does not change.
//   - o: the settings.
//
// The function also returns the areas that are in the result.
func Components(m *raster.Image, o ComponentOptions) (*raster.Image, []Object, error) {
	l := newLabels(m, o)
	if err := l.collect(m); err != nil {
		return nil, nil, err
	}
	background := l.choose(m, o)
	l.merge(o.Diagonal, background)

	more := []raster.Channel{raster.Index}
	if m.Has(raster.Alpha) {
		more = append(more, raster.Alpha)
	}
	result, err := raster.New(m.Width(), m.Height(), m.Space, more...)
	if err != nil {
		return nil, nil, err
	}
	result.Metadata = m.Metadata.Clone()
	result.Type, result.Depth = raster.TypeUnknown, 16
	result.Palette = make([]raster.Color, len(l.list))
	for i := range l.list {
		v := float32(i)
		result.Palette[i] = raster.Color{Red: v, Green: v, Blue: v, Alpha: raster.Max}
		if o.MeanColor {
			result.Palette[i] = l.list[i].Color.Color
		}
	}
	colors.SetIndexes(result, l.ids)
	return result, l.objects(), nil
}

// newLabels finds the pixels that touch each other. The number of each pixel is the position of the first pixel of its area.
func newLabels(m *raster.Image, o ComponentOptions) *labels {
	l := &labels{width: m.Width(), height: m.Height(), ids: make([]int, m.Width()*m.Height())}
	for i := range l.ids {
		l.ids[i] = i
	}
	root := func(i int) int {
		for l.ids[i] != i {
			l.ids[i] = l.ids[l.ids[i]]
			i = l.ids[i]
		}
		return i
	}
	n := len(m.Channels())
	for y := range l.height {
		for x := range l.width {
			i := y*l.width + x
			p := m.Pix[i*n : (i+1)*n]
			for _, d := range neighbors(o.Diagonal) {
				if x+d.x < 0 || x+d.x >= l.width || y+d.y < 0 {
					continue
				}
				j := i + d.y*l.width + d.x
				if !slices.Equal(p, m.Pix[j*n:(j+1)*n]) {
					k := raster.NewMatcher(m, m.ColorAt(x+d.x, y+d.y), o.Fuzz, o.Fuzz)
					if !k.Match(p) {
						continue
					}
				}
				if a, b := root(i), root(j); a < b {
					l.ids[b] = a
				} else {
					l.ids[a] = b
				}
			}
		}
	}
	return l
}

// offset is the position of an adjacent pixel.
type offset struct{ x, y int }

// neighbors returns the adjacent pixels above and to the left. Each pair of pixels has one such position.
func neighbors(diagonal bool) []offset {
	if diagonal {
		return []offset{{-1, -1}, {0, -1}, {1, -1}, {-1, 0}}
	}
	return []offset{{0, -1}, {-1, 0}}
}

// collect gives each area a number and calculates its properties.
func (l *labels) collect(m *raster.Image) error {
	n := len(m.Channels())
	r, g, b := m.ColorOffsets()
	offsets := [5]int{r, g, b, m.Offset(raster.Black), m.Offset(raster.Alpha)}
	for i, id := range l.ids {
		if id == i {
			if len(l.list) == maxObjects {
				return ErrObjects
			}
			id = len(l.list)
			// The sum of the alpha values starts with the wrong number in the C program. Thus the average alpha is always too large.
			l.list = append(l.list, component{Object: Object{ID: id}, sums: [5]float64{4: raster.Max}})
		} else {
			id = l.ids[id]
		}
		l.ids[i] = id
		p := m.Pix[i*n : (i+1)*n]
		for j, offset := range offsets {
			if offset >= 0 {
				l.list[id].sums[j] += unit * float64(p[offset])
			}
		}
	}
	l.measure()
	for i := range l.list {
		c := &l.list[i]
		mean := func(j int) float32 { return float32(c.sums[j] / (unit * float64(c.Area))) }
		c.Color = colors.Spec{Color: raster.Color{Red: mean(0), Green: mean(1), Blue: mean(2), Black: mean(3), Alpha: raster.Max},
			Space: m.Space, Depth: m.Depth, HasAlpha: m.Has(raster.Alpha)}
		if c.Color.HasAlpha {
			c.Color.Alpha = mean(4)
		}
	}
	return nil
}

// measure calculates the size and the position of each area.
func (l *labels) measure() {
	for i := range l.list {
		c := &l.list[i]
		c.Area, c.X, c.Y, c.Bounds = 0, 0, 0, geometry.Rect{X: l.width, Y: l.height}
	}
	for i, id := range l.ids {
		c, x, y := &l.list[id], i%l.width, i/l.width
		c.Area++
		c.X += float64(x)
		c.Y += float64(y)
		b := &c.Bounds
		b.X, b.Y, b.Width, b.Height = min(b.X, x), min(b.Y, y), max(b.Width, x), max(b.Height, y)
	}
	for i := range l.list {
		if c := &l.list[i]; c.Area > 0 {
			c.X, c.Y = c.X/float64(c.Area), c.Y/float64(c.Area)
			c.Bounds.Width -= c.Bounds.X - 1
			c.Bounds.Height -= c.Bounds.Y - 1
		}
	}
}

// choose selects the areas to remove. It returns the number of the background.
//
// Parameters:
//   - m: the image.
//   - o: the settings.
func (l *labels) choose(m *raster.Image, o ComponentOptions) int {
	background := 0
	for i := range l.list {
		if l.list[i].Area > l.list[background].Area {
			background = i
		}
	}
	if o.Background != nil {
		background = *o.Background
	}
	if o.Area != nil {
		for i := range l.list {
			if !o.Area.contains(float64(l.list[i].Area)) && i != background {
				l.list[i].remove = true
			}
		}
	}
	if o.KeepColors != nil {
		l.removeAll()
		l.markColors(m, o.KeepColors, o.Fuzz, false)
	}
	if o.KeepIDs != nil {
		l.removeAll()
		l.markIDs(o.KeepIDs, false)
	}
	if o.KeepTop != nil {
		order := make([]*component, len(l.list))
		for i := range order {
			order[i] = &l.list[i]
		}
		slices.SortStableFunc(order, func(a, b *component) int { return b.Area - a.Area })
		for _, c := range order[min(max(*o.KeepTop, 0)+1, len(order)):] {
			c.remove = true
		}
	}
	l.markColors(m, o.RemoveColors, o.Fuzz, true)
	l.markIDs(o.RemoveIDs, true)
	for _, limits := range o.Limits {
		for i := range l.list {
			c, value := &l.list[i], 0.0
			if !c.remove {
				value = l.metric(limits.Metric, i)
			} else if limits.Metric == Diameter {
				value = diameter(c.Area)
			}
			c.Metrics = append(c.Metrics, value)
			if !limits.contains(value) && i != background {
				c.remove = true
			}
		}
	}
	return background
}

// removeAll marks all areas.
func (l *labels) removeAll() {
	for i := range l.list {
		l.list[i].remove = true
	}
}

// markColors marks the areas with some colors.
//
// Parameters:
//   - m: the image. It gives the color space.
//   - list: the colors.
//   - fuzz: the permitted difference.
//   - remove: the new value of the mark.
func (l *labels) markColors(m *raster.Image, list []raster.Color, fuzz float64, remove bool) {
	for _, color := range list {
		k, p := raster.NewMatcher(m, color, fuzz, 0), make([]float32, len(m.Channels()))
		for i := range l.list {
			c := &l.list[i].Color
			for j, channel := range m.Channels() {
				switch channel {
				case raster.Red:
					p[j] = c.Red
				case raster.Green:
					p[j] = c.Green
				case raster.Blue:
					p[j] = c.Blue
				case raster.Black:
					p[j] = c.Black
				case raster.Alpha:
					p[j] = c.Alpha
				}
			}
			if k.Match(p) {
				l.list[i].remove = remove
			}
		}
	}
}

// markIDs marks the areas with some numbers.
//
// Parameters:
//   - list: the numbers.
//   - remove: the new value of the mark.
func (l *labels) markIDs(list []IDRange, remove bool) {
	for _, r := range list {
		if r.First < 0 {
			r.First += len(l.list)
		}
		if r.Last < 0 {
			r.Last += len(l.list)
		}
		first, last := min(r.First, r.Last), max(r.First, r.Last)
		for i := max(first, 0); i <= min(last, len(l.list)-1); i++ {
			l.list[i].remove = remove
		}
	}
}

// merge gives each area to remove the number of an adjacent area.
//
// Parameters:
//   - diagonal: pixels also touch each other at their corners.
//   - background: the area that the function does not remove.
func (l *labels) merge(diagonal bool, background int) {
	for i := range l.list {
		c := &l.list[i]
		if !c.remove || i == background {
			continue
		}
		var near []int
		l.eachPixel(i, func(x, y int) {
			for _, d := range neighbors(diagonal) {
				// The pixels to the left of the image are those at its right side.
				other := l.ids[(y+d.y+l.height)%l.height*l.width+(x+d.x+l.width)%l.width]
				if other != i {
					if l.list[other].touches == 0 {
						near = append(near, other)
					}
					l.list[other].touches++
				}
			}
		})
		best := 0
		for _, j := range near {
			if a, b := l.list[j].touches, l.list[best].touches; a > b || a == b && j < best {
				best = j
			}
		}
		for _, j := range near {
			l.list[j].touches = 0
		}
		l.eachPixel(i, func(x, y int) { l.ids[y*l.width+x] = best })
	}
}

// eachPixel calls a function for each pixel of an area. As in the C program, it examines only the rectangle around the first shape of the
// area, without the areas that the program added later.
func (l *labels) eachPixel(id int, f func(x, y int)) {
	b := l.list[id].Bounds
	for y := b.Y; y < b.Y+b.Height; y++ {
		for x := b.X; x < b.X+b.Width; x++ {
			if l.ids[y*l.width+x] == id {
				f(x, y)
			}
		}
	}
}

// objects returns the areas that have one or more pixels.
func (l *labels) objects() []Object {
	l.measure()
	var list []Object
	for i := range l.list {
		if l.list[i].Area > 0 {
			list = append(list, l.list[i].Object)
		}
	}
	return list
}

// diameter returns the diameter of a circle.
func diameter(area int) float64 { return math.Ceil(math.Sqrt(4*float64(area)/math.Pi) - 0.5) }

// metric calculates a property of the shape of an area.
//
// Parameters:
//   - kind: the property.
//   - id: the number of the area.
func (l *labels) metric(kind Metric, id int) float64 {
	area := l.list[id].Area
	switch kind {
	case Perimeter:
		return l.perimeter(id)
	case Circularity:
		length := l.perimeter(id)
		return 4 * math.Pi * float64(area) * number.Reciprocal(length*length)
	case Diameter:
		return diameter(area)
	}

	// The others use the second moments of the shape.
	var count, sumX, sumY, xx, xy, yy float64
	b := l.list[id].Bounds
	l.eachPixel(id, func(x, y int) {
		count++
		sumX += float64(x - b.X)
		sumY += float64(y - b.Y)
	})
	centerX, centerY := sumX*number.Reciprocal(count), sumY*number.Reciprocal(count)
	l.eachPixel(id, func(x, y int) {
		dx, dy := float64(x-b.X)-centerX, float64(y-b.Y)-centerY
		xy += float64(dx * dy)
		xx += float64(dx * dx)
		yy += float64(dy * dy)
	})
	if kind == Angle {
		angle := 180 * (0.5 * math.Atan2(2*xy, xx-yy)) / math.Pi
		if angle < 0 {
			angle += 180
		}
		return angle
	}
	root, scale := math.Sqrt(float64(4*xy*xy)+float64((xx-yy)*(xx-yy))), 2*number.Reciprocal(count)
	major, minor := math.Sqrt(scale*(xx+yy+root)), math.Sqrt(scale*max(0, xx+yy-root))
	switch kind {
	case MajorAxis:
		return major
	case MinorAxis:
		return minor
	}
	return math.Sqrt(max(0, 1-float64(minor*minor*number.Reciprocal(major*major))))
}

// perimeter calculates the length of the edge of an area. The method examines each square of 2×2 pixels.
//
// Parameters:
//   - id: the number of the area.
func (l *labels) perimeter(id int) float64 {
	var diagonal, one, two, three int
	b := l.list[id].Bounds
	at := func(x, y int) bool {
		return l.ids[min(max(y, 0), l.height-1)*l.width+min(max(x, 0), l.width-1)] == id
	}
	for y := b.Y - 1; y < b.Y+b.Height; y++ {
		for x := b.X - 1; x < b.X+b.Width; x++ {
			count, square := 0, [4]bool{at(x, y), at(x+1, y), at(x, y+1), at(x+1, y+1)}
			for _, inside := range square {
				if inside {
					count++
				}
			}
			switch {
			case count == 1:
				one++
			case count == 2 && square[0] == square[3]:
				diagonal++
			case count == 2:
				two++
			case count == 3:
				three++
			}
		}
	}
	return math.Ceil(float64(math.Sqrt2/2*float64(one)) + float64(two) + float64(math.Sqrt2/2*float64(three)) + float64(math.Sqrt2*float64(diagonal)) - 0.5)
}

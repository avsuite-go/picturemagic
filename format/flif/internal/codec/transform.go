// Copyright 2010-2016 Jon Sneyers and Pieter Wuille
// Copyright 2026 The PictureMagic authors
//
// Licensed under the Apache License, Version 2.0 (the "License"); you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software distributed under the License is distributed on an
// "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied. See the License for the specific
// language governing permissions and limitations under the License.

// Changed: ported to Go from the files transform/*.hpp in FLIF 0.3. The functions of the writer are new.

package codec

import (
	"fmt"

	"github.com/avsuite-go/picturemagic/format"
)

// transform changes the values of the planes, so that they need less space.
type transform interface {
	// code codes the parameters, and returns the new ranges. It returns an error if the transform is not possible.
	//
	// Parameters:
	//   - c: the coder.
	//   - m: the contents of the file, with the ranges before this transform.
	code(c *coder, m *Movie) (colors, error)
	// undo changes the values of a complete picture back.
	undo(m *Movie)
}

// preparer is a transform that a writer can use.
type preparer interface {
	transform
	// prepare finds the parameters. The result is false if the transform is not useful.
	prepare(m *Movie) bool
	// apply changes the values.
	apply(m *Movie)
}

// These are the numbers of the transforms in a file. A file has them in this order. The numbers between them have no meaning in FLIF 0.3.
const (
	compactNumber      = 0
	yCoCgNumber        = 1
	permuteNumber      = 3
	boundsNumber       = 4
	alphaPaletteNumber = 5
	paletteNumber      = 6
	bucketsNumber      = 7
	repeatNumber       = 10
	shapeNumber        = 11
	lookbackNumber     = 12
	largestNumber      = 13
)

// newTransform returns an empty transform, or nil.
//
// Parameters:
//   - number: the number in the file.
func newTransform(number int32) transform {
	switch number {
	case compactNumber:
		return &compact{}
	case yCoCgNumber:
		return &toYCoCg{}
	case permuteNumber:
		return &permute{}
	case boundsNumber:
		return &bounds{}
	case alphaPaletteNumber:
		return &palette{withAlpha: true}
	case paletteNumber:
		return &palette{}
	case bucketsNumber:
		return &buckets{}
	case repeatNumber:
		return &repeat{}
	case shapeNumber:
		return &shape{}
	case lookbackNumber:
		return &goBack{}
	}
	return nil
}

// readTransforms reads all transforms.
//
// Parameters:
//   - c: the coder.
func (m *Movie) readTransforms(c *coder) error {
	for last := int32(-1); c.bit(false); {
		number := c.uniform(0, largestNumber, 0)
		if number <= last || c.short() {
			return invalid("order of the transforms")
		}
		last = number
		t := newTransform(number)
		if t == nil {
			return fmt.Errorf("transform %d: %w", number, format.ErrUnsupported)
		}
		next, err := t.code(c, m)
		if err != nil {
			return fmt.Errorf("transform %d: %w", number, err)
		}
		m.use(t, next)
	}
	return nil
}

// used is a transform of a file, with the ranges before it.
type used struct {
	transform
	before colors
}

// use adds a transform.
//
// Parameters:
//   - t: the transform.
//   - next: the ranges after it.
func (m *Movie) use(t transform, next colors) {
	m.transforms = append(m.transforms, used{t, m.colors})
	m.colors = next
}

// undoLast changes the values back to those before the last transform.
func (m *Movie) undoLast() {
	last := m.transforms[len(m.transforms)-1]
	last.undo(m)
	m.colors, m.transforms = last.before, m.transforms[:len(m.transforms)-1]
}

// change calls a function for each pixel of all frames.
//
// Parameters:
//   - work: gets the planes and the position in them.
func (m *Movie) change(work func(planes [][]int32, i int)) {
	for _, f := range m.Frames {
		for i := range f.Planes[0] {
			work(f.Planes, i)
		}
	}
}

// changed marks the first planes as planes with more than one value. This has an effect on the checksum.
//
// Parameters:
//   - planes: the number of planes.
func (m *Movie) changed(planes int) {
	for _, f := range m.Frames {
		for p := range planes {
			f.constant[p] = false
		}
	}
}

// hasColors tells if the first three planes have the values of red, green and blue.
func (m *Movie) hasColors() bool {
	return m.planes() > 2 && m.all(0).low >= 0 && m.all(1).low >= 0 && m.all(2).low >= 0
}

// single tells if a plane has only one value.
//
// Parameters:
//   - p: the number of the plane.
func (m *Movie) single(p int) bool { return m.all(p).low == m.all(p).high }

// compact replaces the values of a plane by their numbers in a list.
type compact struct{ lists [][]int32 }

func (t *compact) code(c *coder, m *Movie) (colors, error) {
	if m.planes() > lookback {
		return nil, invalid("number of planes")
	}
	if !c.writes {
		t.lists = make([][]int32, m.planes())
	}
	n, next := c.numbers(), make(fixed, m.planes())
	for p := range next {
		r := m.all(p)
		size := n.code(0, r.high-r.low, int32(len(t.lists[p])-1)) + 1
		if !c.writes {
			t.lists[p] = make([]int32, size)
		}
		low := r.low
		for i := range t.lists[p] {
			v := &t.lists[p][i]
			*v = low + n.code(0, r.high-low-(size-1-int32(i)), *v-low)
			low = *v + 1
		}
		next[p].high = size - 1
	}
	return next, nil
}

func (t *compact) undo(m *Movie) {
	m.changed(len(t.lists))
	for _, f := range m.Frames {
		for p, list := range t.lists {
			for i, v := range f.Planes[p] {
				f.Planes[p][i] = at(list, v)
			}
		}
	}
}

// at returns a value from a list. If the number is not possible, it returns the first value. This occurs in hidden pixels.
//
// Parameters:
//   - list: the list.
//   - i: the number.
func at[T any](list []T, i int32) T {
	if i < 0 || int(i) >= len(list) {
		i = 0
	}
	return list[i]
}

// toYCoCg replaces red, green and blue by a brightness and two differences.
type toYCoCg struct{ top [3]int32 }

func (t *toYCoCg) code(_ *coder, m *Movie) (colors, error) {
	if !m.hasColors() || m.single(0) || m.single(1) || m.single(2) {
		return nil, invalid("range of the colors")
	}
	for p := range t.top {
		t.top[p] = m.all(p).high
	}
	return &yCoCg{m.colors, max(t.top[0], t.top[1], t.top[2])/4 + 1}, nil
}

func (t *toYCoCg) undo(m *Movie) {
	m.changed(3)
	m.change(func(planes [][]int32, i int) {
		y, orange, green := planes[0][i], planes[1][i], planes[2][i]
		blue := y + (1-green)>>1 - orange>>1
		planes[0][i] = span{0, t.top[0]}.clip(orange + blue)
		planes[1][i] = span{0, t.top[1]}.clip(y - (-green)>>1)
		planes[2][i] = span{0, t.top[2]}.clip(blue)
	})
}

// permute changes the order of the planes. It can also subtract the first plane from the next two.
type permute struct {
	subtracts bool
	order     []int32
	ranges    []span // The ranges before the transform.
}

func (t *permute) code(c *coder, m *Movie) (colors, error) {
	if !m.hasColors() || m.planes() > lookback {
		return nil, invalid("range of the colors")
	}
	n, planes := c.numbers(), m.planes()
	t.subtracts = n.code(0, 1, number(t.subtracts)) == 1
	if !c.writes {
		t.order = make([]int32, planes)
	}
	used, next := make([]bool, planes), make(fixed, planes)
	for p := range t.order {
		from := n.code(0, int32(planes-1), t.order[p])
		if used[from] {
			return nil, invalid("order of the planes")
		}
		used[from] = true
		t.order[p], next[p] = from, m.all(int(from))
		t.ranges = append(t.ranges, m.all(p))
	}
	if t.subtracts {
		return &differences{m.colors, t.order}, nil
	}
	return next, nil
}

func (t *permute) undo(m *Movie) {
	m.changed(len(t.order))
	m.change(func(planes [][]int32, i int) {
		var pixel [maxPlanes]int32
		for p := range t.order {
			pixel[p] = planes[p][i]
		}
		for p, to := range t.order {
			v := pixel[p]
			if t.subtracts && (p == 1 || p == 2) {
				v = t.ranges[to].clip(v + pixel[0])
			}
			planes[to][i] = v
		}
	})
}

// bounds gives the smallest and the largest value of each plane.
type bounds struct{ spans fixed }

func (t *bounds) code(c *coder, m *Movie) (colors, error) {
	if m.planes() > lookback {
		return nil, invalid("number of planes")
	}
	if !c.writes {
		t.spans = make(fixed, m.planes())
	}
	n := c.numbers()
	for p := range t.spans {
		r, s := m.all(p), &t.spans[p]
		s.low = n.code(r.low, r.high, s.low)
		s.high = n.code(s.low, r.high, s.high)
	}
	if _, simple := m.colors.(fixed); simple {
		return t.spans, nil
	}
	return &bounded{m.colors, t.spans}, nil
}

func (t *bounds) undo(*Movie) {}

const maxPalette = 30000 // The largest number of colors in a list.

// entry is a color in a list. The alpha channel is the first value, because the list has this order.
type entry [4]int32

// palette replaces the colors by their numbers in a list. The second plane has the numbers.
type palette struct {
	withAlpha bool // The list also has the alpha channel.
	hidden    bool // The colors of transparent pixels are not in the list.
	sorted    bool // The colors are in ascending order.
	list      []entry
}

func (t *palette) code(c *coder, m *Movie) (colors, error) {
	if m.planes() < 3 || m.planes() > lookback || t.withAlpha && (m.planes() <= alpha || m.single(alpha)) ||
		!t.withAlpha && m.single(1) && m.single(2) {
		return nil, invalid("range of the colors")
	}
	t.hidden = m.hidden
	n := [4]*numbers{c.numbers(), c.numbers(), c.numbers(), c.numbers()}
	count := c.numbers()
	size := count.code(1, maxPalette, int32(len(t.list)))
	t.sorted = count.code(0, 1, number(t.sorted)) == 1
	if !c.writes {
		t.list = make([]entry, size)
	}
	m.paletted = true
	t.codeList(n, m)
	next := fixed{{}, {0, size - 1}, {}}
	switch {
	case t.withAlpha:
		m.hidden = false
		next = append(next, span{1, 1})
	case m.planes() > alpha:
		next = append(next, m.all(alpha))
	}
	return next, nil
}

// codeList codes the colors.
//
// Parameters:
//   - n: the chances for alpha and the three planes.
//   - m: the contents of the file, with the ranges of the colors.
func (t *palette) codeList(n [4]*numbers, m *Movie) {
	last := entry{-1, -1, -1, -1}
	least := [2]int32{m.all(alpha).low, m.all(0).low} // The smallest alpha and the smallest value of the first plane.
	for i := range t.list {
		e, before := &t.list[i], properties{}
		if t.withAlpha {
			if e[0] = n[0].code(least[0], m.all(alpha).high, e[0]); e[0] == 0 && t.hidden {
				*e = entry{}
				continue
			}
		}
		for p := range 3 {
			r := m.limits(p, &before)
			if t.sorted {
				switch {
				case p == 0 && !t.withAlpha:
					r.low = least[1]
				case p == 0 && last[0] == e[0], p == 1 && !t.withAlpha && last[1] == e[1]:
					r.low = last[p+1]
				}
			}
			e[p+1] = n[p+1].code(r.low, r.high, e[p+1])
			before[p] = e[p+1]
		}
		if t.sorted {
			last, least = *e, [2]int32{e[0], e[1]}
		}
	}
}

func (t *palette) undo(m *Movie) {
	m.paletted = false
	if t.withAlpha {
		m.changed(4)
	} else {
		m.changed(3)
	}
	m.change(func(planes [][]int32, i int) {
		e := at(t.list, planes[1][i])
		planes[0][i], planes[1][i], planes[2][i] = e[1], e[2], e[3]
		if t.withAlpha {
			planes[alpha][i] = e[0]
		}
	})
}

// repeat marks the frames that are equal to a frame before them.
type repeat struct{}

func (t *repeat) code(c *coder, m *Movie) (colors, error) {
	if len(m.Frames) < 2 {
		return nil, invalid("number of frames")
	}
	n := c.numbers()
	for i, f := range m.Frames[1:] {
		f.same = int(n.code(-1, int32(i), int32(f.same)))
	}
	return m.colors, nil
}

func (t *repeat) undo(*Movie) {}

// shape gives the part of each row that is different from the previous frame.
type shape struct{}

func (t *shape) code(c *coder, m *Movie) (colors, error) {
	n, width, unique := c.numbers(), int32(m.Width), 0
	for _, f := range m.Frames[1:] {
		if f.same >= 0 {
			continue
		}
		unique++
		for y := range f.begin {
			f.begin[y] = n.code(0, width, f.begin[y])
		}
	}
	for _, f := range m.Frames[1:] {
		if f.same >= 0 {
			continue
		}
		for y, begin := range f.begin {
			if f.end[y] = width - n.code(0, width-begin, width-f.end[y]); f.end[y] <= 0 {
				return nil, invalid("end of a row")
			}
		}
	}
	if unique == 0 {
		return nil, invalid("number of frames")
	}
	return m.colors, nil
}

func (t *shape) undo(*Movie) {}

// goBack adds a plane with the number of frames to go back to an equal pixel.
type goBack struct {
	most     int32 // The largest number.
	channels int   // The number of planes before the transform.
}

func (t *goBack) code(c *coder, m *Movie) (colors, error) {
	if m.planes() > lookback || len(m.Frames) < 2 {
		return nil, invalid("number of frames")
	}
	t.channels = m.planes()
	t.most = c.numbers().code(1, int32(len(m.Frames)-1), t.most)
	if !c.writes {
		t.addPlanes(m)
	}
	opacity := span{1, 1}
	if t.channels > alpha {
		opacity = m.all(alpha)
	}
	return &withLookback{m.colors, opacity, t.most}, nil
}

// addPlanes gives five planes to all frames.
func (t *goBack) addPlanes(m *Movie) {
	for _, f := range m.Frames {
		for len(f.Planes) < maxPlanes {
			f.Planes = append(f.Planes, make([]int32, m.Width*m.Height))
		}
		if t.channels <= alpha {
			m.fill(f, alpha, 1)
		}
	}
}

func (t *goBack) undo(m *Movie) {
	for _, f := range m.Frames {
		f.Planes = f.Planes[:t.channels]
	}
}

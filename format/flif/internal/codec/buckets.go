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

// Changed: ported to Go from transform/colorbuckets.hpp in FLIF 0.3.

package codec

import "slices"

const (
	bucketWidth = 4    // The number of values of the second plane that share a bucket for the third plane.
	maxBuckets  = 1024 // The largest number of values of a plane with buckets.
)

// bucketSizes has the largest number of values in the list of a bucket, for each plane.
var bucketSizes = [4]int32{255, 510, 5, 255}

// bucket has the values that a plane has together with some values of the planes before it.
type bucket struct {
	span
	values []int32 // The possible values in ascending order. If it is nil, all values in the range are possible.
	snaps  []int32 // The nearest possible value for each value from the start of the range.
}

// emptyBucket is a bucket without values.
var emptyBucket = bucket{span: span{1, 0}}

// empty tells if the bucket has no values.
func (b *bucket) empty() bool { return b.low > b.high }

// snap returns the nearest possible value. The bucket must not be empty.
//
// Parameters:
//   - v: the value.
func (b *bucket) snap(v int32) int32 {
	if v = b.clip(v); b.snaps != nil {
		return b.snaps[v-b.low]
	}
	return v
}

// has tells if a value is possible.
//
// Parameters:
//   - v: the value.
func (b *bucket) has(v int32) bool {
	if b.values != nil {
		_, found := slices.BinarySearch(b.values, v)
		return found
	}
	return v >= b.low && v <= b.high
}

// keep deletes the values for which a function returns false.
//
// Parameters:
//   - test: the function.
func (b *bucket) keep(test func(v int32) bool) {
	list := b.values
	if list == nil {
		for v := b.low; v <= b.high; v++ {
			list = append(list, v)
		}
	}
	list = slices.DeleteFunc(list, func(v int32) bool { return !test(v) })
	if len(list) == 0 {
		*b = emptyBucket
		return
	}
	b.span, b.values = span{list[0], list[len(list)-1]}, list
}

// makeSnaps finds the nearest possible values. If two values have the same distance, the smaller one wins.
func (b *bucket) makeSnaps() {
	if b.values == nil {
		return
	}
	b.snaps = make([]int32, 0, b.high-b.low+1)
	i := 0
	for v := b.low; v <= b.high; v++ {
		for i+1 < len(b.values) && b.values[i+1]-v < v-b.values[i] {
			i++
		}
		b.snaps = append(b.snaps, b.values[i])
	}
}

// buckets gives the colors that a picture can have. It does not change the pixels.
type buckets struct {
	colors                // The ranges before the transform.
	first, opacity bucket // For the first plane and for alpha.
	second         []bucket
	third          [][]bucket
	coders         [6]*numbers // For the existence, the minimum, the maximum, the list, its size and its values.
}

// find returns the bucket for a sample.
//
// Parameters:
//   - p: the number of the plane.
//   - before: the samples of the planes before it.
func (t *buckets) find(p int, before *properties) *bucket {
	i, j := before[0]-t.all(0).low, before[1]-t.all(1).low
	switch {
	case p == 0:
		return &t.first
	case p == alpha:
		return &t.opacity
	case i < 0 || int(i) >= len(t.second):
	case p == 1:
		return &t.second[i]
	case j >= 0 && int(j/bucketWidth) < len(t.third[i]):
		return &t.third[i][j/bucketWidth]
	}
	return &emptyBucket
}

func (t *buckets) limits(p int, before *properties) span {
	if p > alpha {
		return t.colors.limits(p, before)
	}
	if b := t.find(p, before); !b.empty() {
		return b.span
	}
	return t.all(p)
}

func (t *buckets) snap(p int, before *properties, v int32) (span, int32) {
	if p > alpha {
		return t.colors.snap(p, before, v)
	}
	if b := t.find(p, before); !b.empty() {
		return b.span, b.snap(v)
	}
	return t.all(p), t.all(p).low
}

// exists tells if one of some colors is possible, for the planes up to a plane.
//
// Parameters:
//   - p: the number of the plane.
//   - y: the value of the first plane.
//   - second: the values of the second plane.
func (t *buckets) exists(p int, y int32, second span) bool {
	at := properties{y}
	test := func(v int32) bool {
		s, near := t.colors.snap(p, &at, v)
		b := t.find(p, &at)
		return s.low <= s.high && near == v && b.has(v)
	}
	if p == 0 {
		return test(y)
	}
	for v := second.low; v <= second.high; v++ {
		if at[1] = v; test(v) {
			return true
		}
	}
	return false
}

// codeBucket codes one bucket.
//
// Parameters:
//   - p: the number of the plane.
//   - b: the bucket.
//   - y: the value of the first plane.
//   - second: the values of the second plane.
func (t *buckets) codeBucket(p int, b *bucket, y int32, second span) {
	n := &t.coders
	if !n[0].writes {
		*b = emptyBucket
	}
	if p == 1 && !t.exists(0, y, second) || p == 2 && !(t.exists(0, y, second) && t.exists(1, y, second)) {
		return
	}
	at := properties{y, second.low}
	whole := t.colors.limits(p, &at)
	for at[1]++; p == 2 && at[1] <= second.high; at[1]++ {
		s := t.colors.limits(p, &at)
		whole = span{min(whole.low, s.low), max(whole.high, s.high)}
	}
	if n[0].code(0, 1, number(!b.empty())) == 0 {
		return
	}
	b.low = n[1].code(whole.low, whole.high, b.low)
	b.high = n[2].code(b.low, whole.high, b.high)
	if b.high-b.low < 2 || n[3].code(0, 1, number(b.values != nil)) == 0 {
		return
	}
	size := n[4].code(2, min(bucketSizes[p], b.high-b.low), int32(len(b.values)))
	if !n[0].writes {
		b.values = make([]int32, size)
		b.values[0], b.values[size-1] = b.low, b.high
	}
	for i := int32(1); i < size-1; i++ {
		b.values[i] = n[5].code(b.values[i-1]+1, b.high+1-size+i, b.values[i])
	}
}

func (t *buckets) code(c *coder, m *Movie) (colors, error) {
	if m.planes() < 3 || m.planes() > lookback || m.single(1) {
		return nil, invalid("range of the colors")
	}
	for p := range 3 {
		if r := m.all(p); r.high-r.low >= maxBuckets {
			return nil, invalid("range of the colors")
		}
	}
	for i := range t.coders {
		t.coders[i] = c.numbers()
	}
	if t.second == nil {
		t.make(m)
	}
	first, middle := m.all(0).low, m.all(1).low
	t.codeBucket(0, &t.first, 0, span{})
	for i := range t.second {
		t.codeBucket(1, &t.second[i], first+int32(i), span{})
	}
	if !m.single(2) {
		for i, list := range t.third {
			for j := range list {
				low := middle + int32(j)*bucketWidth
				t.codeBucket(2, &list[j], first+int32(i), span{low, low + bucketWidth - 1})
			}
		}
	}
	if m.planes() > alpha {
		t.codeBucket(alpha, &t.opacity, 0, span{})
	}
	t.finish(!m.single(2))
	return t, nil
}

// make makes empty buckets.
//
// Parameters:
//   - m: the contents of the file, with the ranges of the colors.
func (t *buckets) make(m *Movie) {
	t.colors, t.first, t.opacity = m.colors, emptyBucket, emptyBucket
	r, s := m.all(0), m.all(1)
	t.second, t.third = make([]bucket, r.high-r.low+1), make([][]bucket, r.high-r.low+1)
	for i := range t.second {
		t.second[i], t.third[i] = emptyBucket, make([]bucket, (s.high-s.low)/bucketWidth+1)
		for j := range t.third[i] {
			t.third[i][j] = emptyBucket
		}
	}
}

// finish prepares the buckets for the pixels.
//
// Parameters:
//   - full: the third plane has more than one value. Then some values of the second plane are not possible.
func (t *buckets) finish(full bool) {
	least := t.all(1).low
	t.first.makeSnaps()
	t.opacity.makeSnaps()
	for i := range t.second {
		for j := range t.third[i] {
			t.third[i][j].makeSnaps()
		}
		if full {
			t.second[i].keep(func(v int32) bool { return !t.third[i][(v-least)/bucketWidth].empty() })
		}
		t.second[i].makeSnaps()
	}
}

func (t *buckets) undo(*Movie) {}

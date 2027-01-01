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

package codec

import (
	"slices"

	"github.com/avsuite-go/picturemagic/format"
)

// Options has the settings of a writer.
type Options struct {
	Interlaced bool // A part of the file is sufficient for a preview.
	Loss       int  // The largest error of a sample. The value 0 is without loss.
}

// Encode writes a file. It changes the frames.
//
// Parameters:
//   - m: the contents of the file.
//   - o: the settings.
func Encode(m *Movie, o *Options) ([]byte, error) {
	if len(m.Frames) > maxFrames {
		return nil, format.ErrLimit
	}
	kind, depth := byte(' '+16), byte('1')
	if o.Interlaced {
		kind += 16
	}
	if len(m.Frames) > 1 {
		kind += 32
	}
	if m.bigDepth() {
		depth = '2'
	}
	data := append([]byte(mark), kind+byte(m.channels()), depth)
	data = appendNumber(appendNumber(data, m.Width-1), m.Height-1)
	if len(m.Frames) > 1 {
		data = appendNumber(data, len(m.Frames)-2)
	}
	for _, name := range []string{"iCCP", "eXif", "eXmp"} {
		if chunk := m.Chunks[name]; chunk != nil {
			data = append(appendNumber(append(data, name...), len(chunk)), chunk...)
		}
	}
	c := newWriter(append(data, 0))
	settings := &options{interlaced: o.Interlaced, quality: 100}
	if o.Loss > 0 {
		settings.loss = []int32{int32(o.Loss), 2 * int32(o.Loss), 2 * int32(o.Loss), 0, 0}
	}
	if err := m.encode(c, settings); err != nil {
		return nil, err
	}
	return c.finish(), nil
}

// appendNumber writes a number with 7 bits in each byte.
//
// Parameters:
//   - data: the bytes before the number.
//   - v: the number.
func appendNumber(data []byte, v int) []byte {
	first := len(data)
	for last := byte(0); ; last = 128 {
		data = slices.Insert(data, first, byte(v&127)|last)
		if v >>= 7; v == 0 {
			return data
		}
	}
}

// encode writes the data after the header.
//
// Parameters:
//   - c: the coder.
//   - o: the options.
func (m *Movie) encode(c *coder, o *options) error {
	m.setRanges(m.channels())
	for _, f := range m.Frames {
		m.reset(f)
	}
	if m.channels() > alpha {
		m.hidden = c.flag(m.blacken())
	}
	hidden := m.hidden
	if (&palette{withAlpha: true}).prepare(m) || (&palette{}).prepare(m) {
		o.loss = nil // A list of colors is smaller than a picture with errors.
	}
	if err := m.codeSettings(c, o); err != nil {
		return err
	}
	if err := m.writeTransforms(c, o.loss != nil); err != nil {
		return err
	}
	if err := m.codePixels(c, o); err != nil {
		return err
	}
	return m.finish(c, hidden)
}

// blacken gives the color black to all transparent pixels. It tells if there are transparent pixels.
func (m *Movie) blacken() bool {
	found := false
	m.change(func(planes [][]int32, i int) {
		if planes[alpha][i] == 0 {
			planes[0][i], planes[1][i], planes[2][i], found = 0, 0, 0, true
		}
	})
	return found
}

// writeTransforms selects the transforms, writes them, and changes the pixels.
//
// Parameters:
//   - c: the coder.
//   - loses: the pixels do not have to be exact.
func (m *Movie) writeTransforms(c *coder, loses bool) error {
	exact := []int32{compactNumber, alphaPaletteNumber, paletteNumber, bucketsNumber}
	for number := range int32(largestNumber) {
		t, usable := newTransform(number).(preparer)
		if !usable || loses && slices.Contains(exact, number) || !t.prepare(m) {
			continue
		}
		c.bit(true)
		c.uniform(0, largestNumber, number)
		next, err := t.code(c, m)
		if err != nil {
			return err
		}
		t.apply(m)
		m.use(t, next)
	}
	c.bit(false)
	return nil
}

// nearest returns a sample with a small error that needs fewer bits.
//
// Parameters:
//   - p: the number of the plane.
//   - r: the prediction.
//   - v: the correct value.
func (w *walker) nearest(p int, r prediction, v int32) int32 {
	loss := w.loss[p]
	step, difference := 2*loss+1, v-r.guess
	if difference < 0 {
		return r.clip(r.guess - (loss-difference)/step*step)
	}
	return r.clip(r.guess + (loss+difference)/step*step)
}

// values returns the values of a plane in ascending order. The result is nil if there are more than a number of values.
//
// Parameters:
//   - p: the number of the plane.
//   - most: the largest number of values.
func (m *Movie) values(p, most int) []int32 {
	r := m.all(p)
	found, count := make([]bool, r.high-r.low+1), 0
	for _, f := range m.Frames {
		for _, v := range f.Planes[p] {
			if !found[v-r.low] {
				if count++; count > most {
					return nil
				}
				found[v-r.low] = true
			}
		}
	}
	list := make([]int32, 0, count)
	for i, use := range found {
		if use {
			list = append(list, r.low+int32(i))
		}
	}
	return list
}

func (t *compact) prepare(m *Movie) bool {
	t.lists = make([][]int32, m.planes())
	for p := range t.lists {
		if t.lists[p] = m.values(p, int(m.Max)/4); t.lists[p] == nil {
			return false
		}
	}
	return true
}

func (t *compact) apply(m *Movie) {
	for _, f := range m.Frames {
		for p, list := range t.lists {
			numbers := make([]int32, m.Max+1)
			for i, v := range list {
				numbers[v] = int32(i)
			}
			for i, v := range f.Planes[p] {
				f.Planes[p][i] = numbers[v]
			}
		}
	}
}

func (t *toYCoCg) prepare(m *Movie) bool {
	return m.hasColors() && !m.single(0) && !m.single(1) && !m.single(2)
}

func (t *toYCoCg) apply(m *Movie) {
	m.change(func(planes [][]int32, i int) {
		red, green, blue := planes[0][i], planes[1][i], planes[2][i]
		orange := red - blue
		purple := blue + orange>>1
		planes[0][i], planes[1][i], planes[2][i] = purple+(green-purple)>>1, orange, green-purple
	})
}

func (t *bounds) prepare(m *Movie) bool {
	useful := false
	for p := range m.planes() {
		s := span{m.Frames[0].Planes[p][0], m.Frames[0].Planes[p][0]}
		for _, f := range m.Frames {
			s = span{min(s.low, slices.Min(f.Planes[p])), max(s.high, slices.Max(f.Planes[p]))}
		}
		t.spans = append(t.spans, s)
		useful = useful || s != m.all(p)
	}
	return useful
}

func (t *bounds) apply(*Movie) {}

// usefulPalette is the largest number of colors for a list. With more colors, the numbers have no similarity to those near them.
const usefulPalette = 512

func (t *palette) prepare(m *Movie) bool {
	if m.paletted || m.planes() < 3 || t.withAlpha == (m.planes() <= alpha || m.single(alpha)) || !t.withAlpha && m.single(1) && m.single(2) {
		return false
	}
	t.hidden = m.hidden
	found := map[entry]bool{}
	most := min(usefulPalette, 1+m.Width*m.Height*len(m.Frames)/8)
	for _, f := range m.Frames {
		last := entry{-1}
		for i := range f.Planes[0] {
			if e := t.entry(f.Planes, i); e != last {
				if last, found[e] = e, true; len(found) > most {
					return false
				}
			}
		}
	}
	t.list = nil
	for e := range found {
		t.list = append(t.list, e)
	}
	slices.SortFunc(t.list, func(a, b entry) int { return slices.Compare(a[:], b[:]) })
	t.sorted = true
	return true
}

// entry returns the color of a pixel. The first value is 0 if the list has no alpha channel.
//
// Parameters:
//   - planes: the planes of the frame.
//   - i: the position of the pixel.
func (t *palette) entry(planes [][]int32, i int) entry {
	e := entry{0, planes[0][i], planes[1][i], planes[2][i]}
	if t.withAlpha {
		if e[0] = planes[alpha][i]; e[0] == 0 && t.hidden {
			return entry{}
		}
	}
	return e
}

func (t *palette) apply(m *Movie) {
	numbers := map[entry]int32{}
	for i, e := range t.list {
		numbers[e] = int32(i)
	}
	last, now := entry{-1}, int32(0)
	m.change(func(planes [][]int32, i int) {
		if e := t.entry(planes, i); e != last {
			last, now = e, numbers[e]
		}
		planes[0][i], planes[1][i], planes[2][i] = 0, now, 0
		if t.withAlpha {
			planes[alpha][i] = 1
		}
	})
}

func (t *repeat) prepare(m *Movie) bool {
	found := false
	for i, f := range m.Frames {
		for before := 0; before < i && f.same < 0; before++ {
			if m.Frames[before].same < 0 && slices.EqualFunc(f.Planes, m.Frames[before].Planes, slices.Equal[[]int32]) {
				f.same, found = before, true
			}
		}
	}
	return found
}

func (t *repeat) apply(*Movie) {}

func (t *shape) prepare(m *Movie) bool {
	unique := false
	for i, f := range m.Frames {
		if i == 0 || f.same >= 0 {
			continue
		}
		unique = true
		before := m.Frames[i-1].Planes
		for y := range m.Height {
			begin, end := m.Width, 0
			for p, plane := range f.Planes {
				now, old := plane[y*m.Width:(y+1)*m.Width], before[p][y*m.Width:(y+1)*m.Width]
				x := 0
				for x < begin && now[x] == old[x] {
					x++
				}
				begin = x
				for x = m.Width; x > max(end, begin) && now[x-1] == old[x-1]; x-- {
				}
				end = max(end, x)
			}
			if begin == m.Width {
				end = m.Width
			}
			f.begin[y], f.end[y] = int32(begin), int32(end)
		}
	}
	return unique
}

func (t *shape) apply(*Movie) {}

const (
	mostFrames     = 8  // The largest number of frames to go back.
	usefulLookback = 95 // The transform is useful if at least this percentage of the pixels is equal to earlier ones.
)

func (t *goBack) prepare(m *Movie) bool {
	if len(m.Frames) < 3 {
		return false // The previous frame alone gives no more than the shape.
	}
	t.channels, t.most = m.planes(), int32(min(mostFrames, len(m.Frames)-1))
	found, all := 0, 1
	backs := make([][]int32, len(m.Frames))
	for i, f := range m.Frames {
		backs[i] = make([]int32, m.Width*m.Height)
		if i == 0 || f.same >= 0 {
			continue
		}
		for y := range m.Height {
			for o := y*m.Width + int(f.begin[y]); o < y*m.Width+int(f.end[y]); o++ {
				all++
				for back := 1; back <= min(i, int(t.most)); back++ {
					if f.equals(m.Frames[i-back], o) {
						backs[i][o] = int32(back)
						found++
						break
					}
				}
			}
		}
	}
	if 100*found < usefulLookback*all {
		return false
	}
	t.addPlanes(m)
	for i, f := range m.Frames {
		f.Planes[lookback] = backs[i]
	}
	return true
}

// equals tells if a pixel of two frames is equal.
//
// Parameters:
//   - other: the second frame.
//   - i: the position of the pixel.
func (f *Frame) equals(other *Frame, i int) bool {
	for p, plane := range f.Planes {
		if plane[i] != other.Planes[p][i] {
			return false
		}
	}
	return true
}

func (t *goBack) apply(*Movie) {}

// usefulBuckets is the number of pixels for each possible color that makes the buckets useful.
const usefulBuckets = 64

func (t *buckets) prepare(m *Movie) bool {
	if m.paletted || m.planes() < 3 || m.single(1) {
		return false
	}
	for p := range 3 {
		if r := m.all(p); r.high-r.low >= maxBuckets {
			return false
		}
	}
	t.make(m)
	third := map[[3]int32]bool{}
	most := m.Width * m.Height * len(m.Frames) / usefulBuckets
	for _, f := range m.Frames {
		last := [3]int32{-1}
		for i := range f.Planes[0] {
			if m.planes() > alpha {
				t.opacity.add(alpha, f.Planes[alpha][i])
				if m.hidden && f.Planes[alpha][i] == 0 {
					continue
				}
			}
			pixel := [3]int32{f.Planes[0][i], f.Planes[1][i], f.Planes[2][i]}
			if pixel == last {
				continue
			}
			if last = pixel; third[pixel] {
				continue
			}
			if third[pixel] = true; len(third) > most {
				return false
			}
			at := properties{pixel[0], pixel[1]}
			for p, v := range pixel {
				t.find(p, &at).add(p, v)
			}
		}
	}
	t.first.simplify()
	t.opacity.simplify()
	for i := range t.second {
		t.second[i].simplify()
		for j := range t.third[i] {
			t.third[i][j].simplify()
		}
	}
	return true
}

func (t *buckets) apply(*Movie) {}

// add adds a value to a bucket. If there are too many values, the bucket gets all values of its range.
//
// Parameters:
//   - p: the number of the plane.
//   - v: the value.
func (b *bucket) add(p int, v int32) {
	if b.empty() {
		b.span, b.values = span{v, v}, []int32{v}
		return
	}
	listed := b.values != nil
	b.low, b.high = min(b.low, v), max(b.high, v)
	if !listed {
		return
	}
	i, found := slices.BinarySearch(b.values, v)
	if found {
		return
	}
	if len(b.values) >= int(bucketSizes[p]) {
		b.values = nil
		return
	}
	b.values = slices.Insert(b.values, i, v)
}

// simplify removes a list that has all values of the range.
func (b *bucket) simplify() {
	if int32(len(b.values)) == b.high-b.low+1 {
		b.values = nil
	}
}

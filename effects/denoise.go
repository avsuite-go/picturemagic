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

// Changed: ported to Go from DespeckleImage in MagickCore/effect.c and WaveletDenoiseImage in MagickCore/visual-effects.c in ImageMagick
// 7.1.2-39.

package effects

import (
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
)

// Despeckle removes small spots.
//
// Parameters:
//   - m: the image. It does not change.
//   - o: the settings.
func Despeckle(m *raster.Image, o Options) (*raster.Image, error) {
	m, err := m.Direct(false, false)
	if err != nil {
		return nil, err
	}
	result, n := m.Clone(), len(m.Channels())
	// The channel has a border of one black pixel.
	h := &hull{width: m.Width() + 2, height: m.Height()}
	h.from, h.to = make([]float32, h.width*(h.height+2)), make([]float32, h.width*(h.height+2))
	for _, channel := range m.Offsets(o.Channels) {
		clear(h.to)
		eachRow(m, func(y int, row []float32) {
			line := h.from[(y+1)*h.width+1:]
			for x := range m.Width() {
				line[x] = row[x*n+channel]
			}
		})
		for _, offset := range [...]int{h.width, 1, h.width + 1, h.width - 1} { // Down, right, and the two diagonals.
			h.step(offset, 1)
			h.step(-offset, 1)
			h.step(-offset, -1)
			h.step(offset, -1)
		}
		eachRow(result, func(y int, row []float32) {
			for x, v := range h.from[(y+1)*h.width+1 : (y+2)*h.width-1] {
				row[x*n+channel] = v
			}
		})
	}
	return result, nil
}

// hull has the samples of one channel for [Despeckle].
type hull struct {
	width, height int // The width includes the border.
	from, to      []float32
}

// step makes the dark spots brighter or the bright spots darker. It compares each sample with its neighbors on one line.
//
// Parameters:
//   - offset: the distance in the list between a sample and its neighbor.
//   - sign: 1 for brighter samples, or -1 for darker samples.
func (h *hull) step(offset int, sign float64) {
	const step, limit = 257, 2 * 257 // One and two steps of a sample with 8 bits.
	each := func(calculate func(first, last int)) {
		parallel.Rows(h.height, func(y, end int) {
			for ; y < end; y++ {
				calculate((y+1)*h.width+1, (y+2)*h.width-1)
			}
		})
	}
	each(func(first, last int) {
		next, out := h.from[first+offset:last+offset], h.to[first:last]
		for i, sample := range h.from[first:last] {
			v := float64(sample)
			if sign*float64(next[i]) >= sign*v+limit {
				v += sign * step
			}
			out[i] = float32(v)
		}
	})
	each(func(first, last int) {
		before, next, out := h.to[first-offset:last-offset], h.to[first+offset:last+offset], h.from[first:last]
		for i, sample := range h.to[first:last] {
			v := float64(sample)
			if sign*float64(before[i]) >= sign*v+limit && sign*float64(next[i]) > sign*v {
				v += sign * step
			}
			out[i] = float32(v)
		}
	})
}

// noiseLevels has the usual quantity of noise in each level of the wavelets.
var noiseLevels = [...]float32{0.8002, 0.2735, 0.1202, 0.0585, 0.0291}

// WaveletDenoise removes noise. It divides the image into levels with details of different sizes, and makes the small details weaker.
// It changes only the colors and not the alpha channel.
//
// Parameters:
//   - m: the image. It does not change.
//   - limit: details that are not larger than this are noise. The value is between 0 and [raster.Max].
//   - softness: the part of the noise that stays, from 0 to 1.
func WaveletDenoise(m *raster.Image, limit, softness float64) (*raster.Image, error) {
	m, err := m.Direct(false, false)
	if err != nil {
		return nil, err
	}
	result, n := m.Clone(), len(m.Channels())
	levels := len(noiseLevels)
	for levels > 0 && 1<<(levels-1) >= min(m.Width(), m.Height()) {
		levels--
	}
	if levels == 0 {
		return result, nil
	}
	w := newWavelets(m.Width(), m.Height())
	for _, c := range [...]raster.Channel{raster.Red, raster.Green, raster.Blue} {
		channel := m.Offset(c)
		if channel < 0 {
			continue
		}
		eachRow(m, func(y int, row []float32) {
			line := w.samples[y*w.width:]
			for x := range w.width {
				line[x] = row[x*n+channel]
			}
		})
		high, low := 0, 0
		for level := range levels {
			low = w.count * (level&1 + 1)
			w.smooth(high, low, 1<<level)
			w.weaken(high, low, limit*float64(noiseLevels[level]), softness)
			high = low
		}
		eachRow(result, func(y int, row []float32) {
			details, rest := w.samples[y*w.width:], w.samples[low+y*w.width:]
			for x := range w.width {
				row[x*n+channel] = raster.Sample(float64(details[x]) + float64(rest[x]))
			}
		})
	}
	return result, nil
}

// wavelets has the levels of one channel for [WaveletDenoise].
type wavelets struct {
	width, height, count int
	samples              []float32 // The sum of the details, and two levels. The C program can read values after them.
	line                 []float32 // The memory for one level.
}

// newWavelets gets the memory for an image.
func newWavelets(width, height int) *wavelets {
	count := width * height
	return &wavelets{width: width, height: height, count: count, samples: make([]float32, 4*count), line: make([]float32, count)}
}

// neighbors returns the two positions that have an effect on a position. At the ends, they are positions in a mirror.
//
// Parameters:
//   - i: the position.
//   - size: the number of positions. The second result can be larger than this if the image is small.
//   - scale: the distance between the positions.
func neighbors(i, size, scale int) (before, after int) {
	switch last := max(scale, size-scale); {
	case i < scale:
		return scale - i, scale + i
	case i < last:
		return i - scale, i + scale
	default:
		return i - scale, size - 2 - (i - last)
	}
}

// smooth calculates a level without the details.
//
// Parameters:
//   - from, to: the positions of the old level and of the new level.
//   - scale: the size of the details in pixels.
func (w *wavelets) smooth(from, to, scale int) {
	average := func(out, center, a, b []float32) {
		for i := range out {
			out[i] = 0.25 * (center[i] + center[i] + a[i] + b[i])
		}
	}
	rows := func(y, end int) {
		for ; y < end; y++ {
			in, out := w.samples[from+y*w.width:], w.samples[to+y*w.width:]
			middle := func(x, end int) {
				for ; x < end; x++ {
					a, b := neighbors(x, w.width, scale)
					out[x] = 0.25 * (in[x] + in[x] + in[a] + in[b])
				}
			}
			first, last := min(scale, w.width), max(scale, w.width-scale)
			middle(0, first)
			if last > first {
				average(out[first:last], in[first:], in[first-scale:], in[first+scale:])
			}
			middle(last, w.width)
		}
	}
	if 2*scale > min(w.width, w.height) { // The second neighbor can be in a different row. Thus the sequence of the rows is important.
		rows(0, w.height)
	} else {
		parallel.Rows(w.height, rows)
	}
	parallel.Rows(w.height, func(y, end int) {
		for ; y < end; y++ {
			a, b := neighbors(y, w.height, scale)
			line := func(y int) []float32 { return w.samples[to+y*w.width : to+(y+1)*w.width] }
			average(w.line[y*w.width:(y+1)*w.width], line(y), line(a), line(b))
		}
	})
	copy(w.samples[to:to+w.count], w.line)
}

// weaken removes a level from the level before it. The rest is the details. The function makes them weaker and adds them to the result.
//
// Parameters:
//   - high, low: the positions of the two levels.
//   - limit: the largest detail that is noise.
//   - softness: refer to [WaveletDenoise].
func (w *wavelets) weaken(high, low int, limit, softness float64) {
	removed, rest := float32(limit-float64(softness*limit)), float32(softness)
	parallel.Rows(w.height, func(y, end int) {
		first, last := y*w.width, end*w.width
		details, smooth, sum := w.samples[high+first:high+last], w.samples[low+first:], w.samples[first:]
		for i, v := range details {
			v -= smooth[i]
			switch {
			case float64(v) < -limit:
				v += removed
			case float64(v) > limit:
				v -= removed
			default:
				v *= rest
			}
			details[i] = v
			if high != 0 {
				sum[i] += v
			}
		}
	})
}

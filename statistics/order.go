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

// Changed: ported to Go from the functions for pixel lists in MagickCore/statistic.c in ImageMagick 7.1.2-39.

package statistics

import "slices"

// These are the sizes of the groups of an [order].
const (
	smallBits = 6  // A small group has 64 values.
	largeBits = 12 // A large group has 64 small groups.
)

// order counts equal integers, and finds an integer by its position in the order of the values. The counts of groups make the
// search fast. All functions are fast also for many integers.
type order struct {
	counts  [bins]int32
	small   [bins >> smallBits]int32
	large   [bins >> largeBits]int32
	most    uint16 // The most frequent integer. If several are equal, it is the lowest.
	stale   bool   // The field most is not correct, because one of these integers is no longer there.
	counted bool   // The function mode uses the order, thus add and remove must update the field most.
}

// add adds one integer.
func (o *order) add(v uint16) {
	o.counts[v]++
	o.small[v>>smallBits]++
	o.large[v>>largeBits]++
	if o.counted {
		if n, most := o.counts[v], o.counts[o.most]; n > most || n == most && v < o.most {
			o.most = v
		}
	}
}

// remove removes one integer.
func (o *order) remove(v uint16) {
	o.counts[v]--
	o.small[v>>smallBits]--
	o.large[v>>largeBits]--
	o.stale = o.stale || v == o.most
}

// at returns the integer at a position.
//
// Parameters:
//   - position: the position in the order of the values. The first one is 0.
func (o *order) at(position int) uint16 {
	left, large := int32(position), 0
	for ; left >= o.large[large]; large++ {
		left -= o.large[large]
	}
	small := large << (largeBits - smallBits)
	for ; left >= o.small[small]; small++ {
		left -= o.small[small]
	}
	v := small << smallBits
	for ; left >= o.counts[v]; v++ {
		left -= o.counts[v]
	}
	return uint16(v)
}

// median returns the integer in the middle.
//
// Parameters:
//   - count: the number of integers.
func (o *order) median(count int) uint16 { return o.at(count / 2) }

// nonPeak returns the median. If it is the lowest or the highest value, the result is the adjacent value.
//
// Parameters:
//   - count: the number of integers.
func (o *order) nonPeak(count int) uint16 {
	v := o.median(count)
	low, high := o.at(0), o.at(count-1)
	switch {
	case v == low && v != high:
		// Skip the integers that are equal to the lowest one.
		return o.at(int(o.counts[v]))
	case v == high && v != low:
		return o.at(count - 1 - int(o.counts[v]))
	}
	return v
}

// mode returns the most frequent integer.
//
// Parameters:
//   - count: the number of integers. The function does not use it.
func (o *order) mode(int) uint16 {
	if o.stale || !o.counted {
		o.stale, o.counted, o.most = false, true, 0
		best := int32(0)
		for group, n := range o.small {
			if n <= best { // No integer of the group can be more frequent.
				continue
			}
			first := group << smallBits
			counts := o.counts[first : first+1<<smallBits]
			if highest := slices.Max(counts); highest > best {
				best, o.most = highest, uint16(first+slices.Index(counts, highest))
			}
		}
	}
	return o.most
}

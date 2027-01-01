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
	"math"
	"math/bits"
	"slices"

	"github.com/avsuite-go/picturemagic/internal/parallel"
)

const (
	maxSamples  = 1 << 18 // The largest number of samples of a plane for its tree.
	leastSplit  = 16      // A node with fewer samples does not get children.
	candidates  = 15      // The largest number of limits to try for each property. With 1 more, it must be a power of 2.
	nodeCost    = 60      // The number of bits that a node must save.
	usualWait   = 12      // The number of pixels before the two children of a node get their own chances.
	maxLearning = 64      // The largest height of a tree.
)

// tally has the number of samples for each class. Class 0 is for the number 0. Each other class is for the numbers with the same sign and the
// same number of bits. The lower bits do not depend much on the neighborhood, thus the classes do not include them.
type tally [1 + 2*exponents]int32

// lesson has samples of a plane, to find a tree for it. A tree divides the pixels into groups with a similar distribution of the differences.
type lesson struct {
	size    int     // The number of properties.
	every   int     // The number of pixels for each sample.
	random  uint32  // The state of the generator that selects the samples.
	at      []int32 // The properties of all samples.
	classes []uint8 // The classes of all samples.
	entropy []float32
}

// newLesson returns a lesson without samples.
//
// Parameters:
//   - size: the number of properties.
//   - pixels: the number of pixels in all frames.
func newLesson(size, pixels int) *lesson {
	return &lesson{size: size, every: pixels/maxSamples + 1, random: 1}
}

// add adds a sample. It uses only some of the pixels of a large picture.
//
// Parameters:
//   - at: the properties of the pixel.
//   - v: the difference between the sample and its prediction.
func (l *lesson) add(at *properties, v int32) {
	if l.every > 1 {
		l.random = l.random*1664525 + 1013904223
		if int(uint64(l.random)*uint64(l.every)>>32) != 0 {
			return
		}
	}
	l.at = append(l.at, at[:l.size]...)
	class := 2 * bits.Len32(uint32(max(v, -v)))
	if v < 0 {
		class--
	}
	l.classes = append(l.classes, uint8(class))
}

// cost returns the number of bits that the samples of a tally need, without the lower bits of the numbers.
//
// Parameters:
//   - t: the tally.
func (l *lesson) cost(t *tally) float32 {
	all, side := int32(0), [2]int32{}
	for i, n := range t {
		all += n
		if i > 0 {
			side[i&1] += n
		}
	}
	sum := l.entropy[all] - l.entropy[t[0]] - l.entropy[side[0]] - l.entropy[side[1]]
	// The bits before the highest bit tell one after the other if the number is larger.
	for i, n := range t[1:] {
		rest := &side[(i+1)&1]
		sum += l.entropy[*rest] - l.entropy[n] - l.entropy[*rest-n]
		*rest -= n
	}
	return sum
}

// split is a way to divide samples.
type split struct {
	property int
	limit    int32
	gain     float32
}

// tree returns a tree for the samples.
func (l *lesson) tree() []node {
	l.entropy = make([]float32, len(l.classes)+1)
	for n := range l.entropy {
		l.entropy[n] = float32(float64(n) * math.Log2(float64(max(n, 1))))
	}
	samples := make([]int32, len(l.classes))
	for i := range samples {
		samples[i] = int32(i)
	}
	return l.grow(newTree(), 0, samples, 0)
}

// grow finds the best way to divide the samples of a node, and does the same for the new nodes. It returns the changed tree.
//
// Parameters:
//   - nodes: the tree.
//   - i: the number of the node.
//   - samples: the numbers of the samples. The function changes their order.
//   - height: the number of nodes above the node.
func (l *lesson) grow(nodes []node, i int32, samples []int32, height int) []node {
	if len(samples) < leastSplit || height > maxLearning {
		return nodes
	}
	best := split{property: leaf, gain: nodeCost / float32(l.every)}
	for p := range l.size {
		if s := l.divide(p, samples); s.gain > best.gain {
			best = s
		}
	}
	if best.property == leaf {
		return nodes
	}
	middle := 0 // The samples before this one are larger than the limit.
	for j, s := range samples {
		if l.at[int(s)*l.size+best.property] > best.limit {
			samples[j], samples[middle] = samples[middle], s
			middle++
		}
	}
	child := int32(len(nodes))
	nodes[i] = node{property: int16(best.property), wait: usualWait, limit: best.limit, child: child}
	nodes = append(nodes, node{property: leaf}, node{property: leaf})
	nodes = l.grow(nodes, child, samples[:middle], height+1)
	return l.grow(nodes, child+1, samples[middle:], height+1)
}

// divide finds the best limit for a property.
//
// Parameters:
//   - p: the number of the property.
//   - samples: the numbers of the samples.
func (l *lesson) divide(p int, samples []int32) split {
	limits := make([]int32, 0, 4*candidates)
	for i := range cap(limits) {
		limits = append(limits, l.at[int(samples[i*len(samples)/cap(limits)])*l.size+p])
	}
	slices.Sort(limits)
	limits = slices.Compact(limits)
	limits = limits[:len(limits)-1] // No sample is larger than the last value.
	if n := len(limits); n > candidates {
		for i := range candidates {
			limits[i] = limits[i*n/candidates]
		}
		limits = limits[:candidates]
	}
	if len(limits) == 0 {
		return split{}
	}
	steps := [candidates]int32{} // The limits, with large values after them, for a binary search.
	for i := copy(steps[:], limits); i < len(steps); i++ {
		steps[i] = math.MaxInt32
	}
	var groups [candidates + 1]tally // The samples between two limits.
	for _, s := range samples {
		v, group := l.at[int(s)*l.size+p], 0
		for step := (candidates + 1) / 2; step > 0; step /= 2 {
			if v > steps[group+step-1] {
				group += step
			}
		}
		groups[group][l.classes[s]]++
	}
	var below, above tally
	for _, g := range groups[:len(limits)+1] {
		for i, n := range g {
			above[i] += n
		}
	}
	whole, best := l.cost(&above), split{property: p}
	for i, limit := range limits {
		for j, n := range groups[i] {
			below[j] += n
			above[j] -= n
		}
		if gain := whole - l.cost(&below) - l.cost(&above); gain > best.gain {
			best.gain, best.limit = gain, limit
		}
	}
	return best
}

// learn finds the trees for all planes.
//
// Parameters:
//   - c: the coder.
//   - trees: receives the trees.
//   - visit: visits the pixels.
func (w *walker) learn(c *coder, trees [][]node, visit func() error) error {
	w.setModels(c, nil)
	for p := range trees {
		w.models[p].lesson = newLesson(len(propertyRanges(w, p, w.interlaced)), w.Width*w.Height*len(w.Frames))
	}
	if err := visit(); err != nil {
		return err
	}
	parallel.Tasks(len(trees), func(p int) { trees[p] = w.models[p].lesson.tree() })
	return nil
}

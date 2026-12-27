// Copyright 2015-2022 Esri
//
// Licensed under the Apache License, Version 2.0 (the "License"); you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	https://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software distributed under the License is distributed on an
// "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied. See the License for the specific
// language governing permissions and limitations under the License.
//
// A local copy of the license is in the file LICENSE of this directory. The Esri notice is in the file NOTICE of the repository.

// Changed in 2026 by the PictureMagic authors: ported to Go from Huffman.h and Huffman.cpp in LERC 4.0.0.

package lerc

import (
	"cmp"
	"math/bits"
	"slices"
)

// lookupBits is the maximum length of a code that the lookup table can have.
const lookupBits = 12

// maxCode is the maximum length of a code.
const maxCode = 32

// huffmanVersion is the version of the code table in the file. Other values are not necessary for the reader.
const huffmanVersion = 4

// code is a Huffman code.
type code struct {
	bits   uint32
	length int // 0 tells that the value has no code.
}

// codeTable has the codes for all values of a sample.
type codeTable []code

// size returns the range of values that is in the file, and the maximum length of a code. The range can go past the last value and
// continue at the first one. The end is exclusive.
func (t codeTable) size() (start, end, longest int) {
	used := func(c code) bool { return c.length > 0 }
	if start = slices.IndexFunc(t, used); start < 0 {
		return 0, 0, 0
	}
	end = len(t)
	for !used(t[end-1]) {
		end--
	}
	// Find the longest group of values without codes.
	gap, gapEnd := 0, 0
	for i := 0; i < len(t); i++ {
		first := i
		for i < len(t) && !used(t[i]) {
			i++
		}
		if i-first > gap {
			gap, gapEnd = i-first, i
		}
	}
	if len(t)-gap < end-start {
		start, end = gapEnd, gapEnd-gap+len(t)
	}
	for _, c := range t {
		longest = max(longest, c.length)
	}
	return start, end, longest
}

// node is a node of the tree that gives the lengths of the codes.
type node struct {
	count int
	value int      // The value of a leaf.
	next  [2]*node // The two parts. A leaf has none.
}

// nodeHeap is a heap with the lowest count at the start. The order of nodes with equal counts is the same as in the GNU library
// for C++, so that the files are identical to those of the C++ program.
type nodeHeap []*node

// push adds a node.
func (h *nodeHeap) push(n *node) {
	*h = append(*h, n)
	h.up(len(*h)-1, n)
}

// up puts a node into an empty position, or into one that is nearer to the start.
//
// Parameters:
//   - i: the empty position.
//   - n: the node.
func (h nodeHeap) up(i int, n *node) {
	for i > 0 && n.count < h[(i-1)/2].count {
		h[i] = h[(i-1)/2]
		i = (i - 1) / 2
	}
	h[i] = n
}

// pop removes the node with the lowest count.
func (h *nodeHeap) pop() *node {
	list := *h
	first, end := list[0], len(list)-1
	last := list[end]
	list = list[:end]
	*h = list
	if end == 0 {
		return first
	}
	i := 0
	for 2*i+1 < end {
		child := min(2*i+2, end-1)
		if list[2*i+1].count < list[child].count {
			child = 2*i + 1
		}
		list[i] = list[child]
		i = child
	}
	list.up(i, last)
	return first
}

// newCodes calculates the codes for a histogram. It returns nil if there are less than two different values, or if a code would be
// too long.
//
// Parameters:
//   - histogram: the number of samples for each value.
func newCodes(histogram []int) codeTable {
	var h nodeHeap
	for v, n := range histogram {
		if n > 0 {
			h.push(&node{count: n, value: v})
		}
	}
	if len(h) < 2 {
		return nil
	}
	for len(h) > 1 {
		a, b := h.pop(), h.pop()
		h.push(&node{count: a.count + b.count, next: [2]*node{a, b}})
	}
	t := make(codeTable, len(histogram))
	if !t.setLengths(h[0], 0) {
		return nil
	}
	t.setCodes()
	return t
}

// setLengths puts the lengths of the codes into the table. It returns false if a code is too long.
//
// Parameters:
//   - n: the start of the tree or of a part of it.
//   - depth: the number of nodes before it.
func (t codeTable) setLengths(n *node, depth int) bool {
	if n.next[0] == nil {
		t[n.value].length = depth
		return true
	}
	return depth < maxCode && t.setLengths(n.next[0], depth+1) && t.setLengths(n.next[1], depth+1)
}

// setCodes calculates the bits of the codes from their lengths. The longest codes start with zeros.
func (t codeTable) setCodes() {
	var order []int
	for v, c := range t {
		if c.length > 0 {
			order = append(order, v)
		}
	}
	slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(t[b].length, t[a].length) })
	next, length := uint32(0), t[order[0]].length
	for _, v := range order {
		next >>= length - t[v].length
		length = t[v].length
		t[v].bits = next
		next++
	}
}

// append adds the table to the data.
//
// Parameters:
//   - dst: the data.
func (t codeTable) append(dst []byte) []byte {
	start, end, _ := t.size()
	dst = appendValue(dst, []int32{huffmanVersion, int32(len(t)), int32(start), int32(end)})
	lengths := make([]uint32, end-start)
	for i := range lengths {
		lengths[i] = uint32(t[(start+i)%len(t)].length)
	}
	w := wordWriter{out: appendArray(dst, lengths)}
	for i := range lengths {
		c := t[(start+i)%len(t)]
		w.put(c.bits, c.length)
	}
	w.flush()
	return w.out
}

// readCodes reads the table with the codes.
//
// Parameters:
//   - r: the data. The function moves its position.
//   - version: the version of the format.
func readCodes(r *reader, version int) (codeTable, error) {
	var start [4]int32
	if err := r.value(&start); err != nil {
		return nil, err
	}
	const values = 256
	first, count := int(start[2]), int(start[3])-int(start[2])
	if start[0] < 2 || start[1] != values || first < 0 || first >= values || count <= 0 || count > values {
		return nil, ErrCorrupt
	}
	lengths, err := readArray(r, make([]uint32, count), version)
	if err != nil {
		return nil, err
	}
	if len(lengths) != count {
		return nil, ErrCorrupt
	}
	t := make(codeTable, values)
	w := wordReader{src: r.data}
	for i, n := range lengths {
		if n == 0 {
			continue
		}
		if n > maxCode {
			return nil, ErrCorrupt
		}
		t[(first+i)%values] = code{w.peek(int(n)), int(n)}
		if err := w.skip(int(n)); err != nil {
			return nil, err
		}
	}
	_, err = r.take((w.used + 31) / 32 * 4)
	return t, err
}

// entry is a value in the lookup table, with the length of its code.
type entry struct{ value, length uint8 }

// decoder finds the values for Huffman codes.
type decoder struct {
	wordReader
	index int // The number of bits for the lookup table.
	short []entry
	long  map[code]uint8 // The codes that are too long for the lookup table.
	// longest is the maximum length of a code.
	longest int
}

// newDecoder returns a decoder.
//
// Parameters:
//   - t: the codes.
//   - src: the data after the table.
func newDecoder(t codeTable, src []byte) (*decoder, error) {
	_, _, longest := t.size()
	if longest == 0 {
		return nil, ErrCorrupt
	}
	d := &decoder{wordReader: wordReader{src: src}, index: min(longest, lookupBits), longest: longest, long: map[code]uint8{}}
	d.short = make([]entry, 1<<d.index)
	for v, c := range t {
		switch {
		case c.length == 0:
		case bits.Len32(c.bits) > c.length:
			return nil, ErrCorrupt
		case c.length > d.index:
			d.long[c] = uint8(v)
		default:
			free := d.index - c.length
			part := d.short[c.bits<<free:][:1<<free]
			for i := range part {
				part[i] = entry{uint8(v), uint8(c.length)}
			}
		}
	}
	return d, nil
}

// next returns the next value.
func (d *decoder) next() (uint8, error) {
	if e := d.short[d.peek(d.index)]; e.length > 0 {
		return e.value, d.skip(int(e.length))
	}
	for n := d.index + 1; n <= d.longest; n++ {
		if v, found := d.long[code{d.peek(n), n}]; found {
			return v, d.skip(n)
		}
	}
	return 0, ErrCorrupt
}

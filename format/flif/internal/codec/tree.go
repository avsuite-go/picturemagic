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

// Changed: ported to Go from maniac/compound.hpp and common.cpp in FLIF 0.3.

package codec

import (
	"fmt"

	"github.com/avsuite-go/picturemagic/format"
)

// properties describes the neighborhood of a pixel. A tree uses it to select the chances for the pixel.
type properties [12]int32

const (
	leaf      = -1
	maxCount  = 512     // The largest number of pixels before a node gets its own chances.
	maxNodes  = 1 << 20 // A larger tree is only in damaged files.
	maxHeight = 1 << 12
)

// node is a part of a tree. The first child is for the values that are larger than the limit.
type node struct {
	property int16 // The number of the property, or leaf.
	wait     int16 // The number of pixels until the node divides its chances. It is negative after that.
	limit    int32
	child    int32 // The number of the first child. The second child is next to it.
	chances  int32 // The number of the chances, while the node has no divided chances.
}

// tree codes the structure of a tree.
type tree struct {
	nodes                 []node
	ranges                []span // The ranges of the properties in the current node.
	property, wait, limit *numbers
}

// newTree returns a tree that has only one node.
func newTree() []node { return []node{{property: leaf}} }

// codeTree codes a tree, and returns it.
//
// Parameters:
//   - c: the coder.
//   - ranges: the ranges of the properties.
//   - nodes: the tree to write.
func codeTree(c *coder, ranges []span, nodes []node) ([]node, error) {
	if !c.writes {
		nodes = newTree()
	}
	t := &tree{nodes: nodes, ranges: ranges, property: c.numbers(), wait: c.numbers(), limit: c.numbers()}
	err := t.code(0, 0)
	return t.nodes, err
}

// code codes a node and the nodes below it.
//
// Parameters:
//   - i: the number of the node.
//   - height: the number of nodes above it.
func (t *tree) code(i int32, height int) error {
	n := t.nodes[i]
	n.property = int16(t.property.code(0, int32(len(t.ranges)), int32(n.property)+1)) - 1
	if n.property == leaf {
		t.nodes[i] = n
		return nil
	}
	whole := t.ranges[n.property]
	if whole.low >= whole.high || t.property.short() {
		return invalid("tree")
	}
	n.wait = int16(t.wait.code(1, maxCount, int32(n.wait)))
	n.limit = t.limit.code(whole.low, whole.high-1, n.limit)
	if !t.property.writes {
		n.child = int32(len(t.nodes))
		if height > maxHeight || len(t.nodes) > maxNodes {
			return fmt.Errorf("tree: %w", format.ErrLimit)
		}
		t.nodes = append(t.nodes, node{property: leaf}, node{property: leaf})
	}
	t.nodes[i] = n
	for side, part := range [2]span{{n.limit + 1, whole.high}, {whole.low, n.limit}} {
		t.ranges[n.property] = part
		if err := t.code(n.child+int32(side), height+1); err != nil {
			return err
		}
	}
	t.ranges[n.property] = whole
	return nil
}

// model codes the samples of a plane with the chances from a tree.
type model struct {
	*coder
	adaptation *adaptation
	nodes      []node
	chances    []chances
	lesson     *lesson // If this is not nil, the model does not write, but keeps the samples to make a tree.
}

// newModel returns a model.
//
// Parameters:
//   - c: the coder.
//   - a: the table for the changes of the chances.
//   - nodes: the tree. The model changes it.
func newModel(c *coder, a *adaptation, nodes []node) *model {
	return &model{coder: c, adaptation: a, nodes: nodes, chances: []chances{firstChances}}
}

// find returns the chances for a pixel. It also divides the chances of a node when the node has sufficient pixels.
//
// Parameters:
//   - at: the properties of the pixel.
func (m *model) find(at *properties) *chances {
	n := &m.nodes[0]
	for n.property != leaf {
		if n.wait > 0 {
			n.wait--
			break
		}
		next := n.child
		if at[n.property] <= n.limit {
			next++
		}
		if n.wait == 0 {
			n.wait--
			m.nodes[n.child].chances, m.nodes[n.child+1].chances = n.chances, int32(len(m.chances))
			m.chances = append(m.chances, m.chances[n.chances])
			return &m.chances[m.nodes[next].chances]
		}
		n = &m.nodes[next]
	}
	return &m.chances[n.chances]
}

// code codes the difference between a sample and its prediction.
//
// Parameters:
//   - at: the properties of the pixel.
//   - low, high: the range of the difference.
//   - v: the value to write.
func (m *model) code(at *properties, low, high, v int32) int32 {
	switch {
	case low >= high:
		return low
	case m.lesson != nil:
		m.lesson.add(at, v)
		return v
	}
	return m.near(m.find(at), m.adaptation, low, high, v)
}

// propertyRanges returns the ranges of the properties of a plane.
//
// Parameters:
//   - c: the ranges of the planes.
//   - p: the number of the plane.
//   - interlaced: the pixels are in the order of the zoom levels.
func propertyRanges(c colors, p int, interlaced bool) []span {
	var list []span
	own := c.all(p)
	difference := span{own.low - own.high, own.high - own.low}
	if p < alpha {
		for before := range p {
			list = append(list, c.all(before))
		}
		if c.planes() > alpha {
			list = append(list, c.all(alpha))
		}
	}
	predictors := span{0, 2}
	if !interlaced {
		return append(list, own, predictors, difference, difference, difference, difference, difference)
	}
	list = append(list, predictors)
	if p == 1 || p == 2 {
		first := c.all(luma)
		list = append(list, span{first.low - first.high, first.high - first.low})
	}
	list = append(list, difference, difference, difference, difference, own)
	if p != 2 {
		list = append(list, difference, difference)
	}
	return list
}

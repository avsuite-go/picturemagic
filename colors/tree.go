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

// Changed: ported to Go from MagickCore/quantize.c in ImageMagick 7.1.2-39.

package colors

import (
	"math"
	"slices"

	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/raster"
)

const (
	maxDepth = 8      // The number of levels in a complete color tree, one for each bit.
	maxNodes = 266817 // The tree loses a level if it has more nodes.
)

// node is a part of the color cube. The part of a child has half the size in each direction.
type node struct {
	parent   *node
	children [16]*node

	count float64 // The number of pixels with a color in this part, but not in a child.
	total shade   // The sum of these colors, from 0 to 1 for each pixel.
	loss  float64 // The sum of the differences if all colors in this part become one color.

	first, last int // The palette colors of this part and its children start at first, and end before last.
	id, level   int
}

// tree has the colors of an image. It is an octree, or a tree with 16 children for each node if there is an alpha channel.
type tree struct {
	options   *ReduceOptions
	root      *node
	unused    []node // Memory for the next nodes.
	nodes     int
	colors    int // The number of nodes that have colors.
	limit     int // The largest number of colors.
	depth     int // The number of levels after the tree becomes smaller.
	associate bool

	threshold, nextThreshold float64
	shades                   []shade // The palette for the calculations.
}

// newTree returns a tree without colors.
//
// Parameters:
//   - o: the settings.
//   - depth: the number of levels.
//   - limit: the largest number of colors.
//   - alpha: tells if an image has an alpha channel.
func newTree(o *ReduceOptions, depth, limit int, alpha bool) *tree {
	t := &tree{options: o, depth: min(max(depth, 2), maxDepth), limit: limit}
	t.associate = alpha && !(o.Colors == 2 && o.Space != nil && o.Space.IsGray())
	t.root = t.newNode(nil, 0)
	t.root.parent = t.root
	return t
}

// newNode adds a node.
//
// Parameters:
//   - parent: the parent, or nil for the root.
//   - id: the position in the list of the parent.
func (t *tree) newNode(parent *node, id int) *node {
	if len(t.unused) == 0 {
		t.unused = make([]node, 1024)
	}
	n := &t.unused[0]
	t.unused = t.unused[1:]
	t.nodes++
	n.parent, n.id = parent, id
	if parent != nil {
		n.level = parent.level + 1
		parent.children[id] = n
	}
	return n
}

// each calls a function for all children of a node.
func (t *tree) each(n *node, f func(*node)) {
	children := n.children[:8]
	if t.associate {
		children = n.children[:]
	}
	for _, c := range children {
		if c != nil {
			f(c)
		}
	}
}

// path returns the numbers of the children for a color, with four bits for each level. The first level has the highest bits.
func (t *tree) path(s *shade) uint32 {
	r, g, b, a := s.integers()
	path := spread[r] | spread[g]<<1 | spread[b]<<2
	if t.associate {
		path |= spread[a] << 3
	}
	return path
}

// spread has the bits of each byte with three bits between them.
var spread = func() (table [256]uint32) {
	for v := range table {
		for bit := range 8 {
			table[v] |= uint32(v>>bit&1) << (4 * bit)
		}
	}
	return table
}()

// classify adds the colors of an image. It returns the image in the color space of the settings.
func (t *tree) classify(m *raster.Image) (*raster.Image, error) {
	space := m.Space
	if want := t.options.Space; want != nil && *want != raster.CMYK {
		space = *want
	} else if (want == nil || *want != space) && !space.IsSRGBCompatible() {
		space = raster.SRGB
	}
	if space != m.Space {
		converted, err := Convert(m, space, t.options.Convert)
		if err != nil {
			return nil, err
		}
		m = converted
	}
	reader := newPixels(m, t.associate)
	complete := true // The tree has all levels until there are too many colors.
	for y := range m.Height() {
		if t.nodes > maxNodes {
			t.pruneLevel(t.root)
			t.depth--
		}
		depth := maxDepth
		if !complete {
			depth = t.depth
		}
		for row := m.Row(y); len(row) > 0; {
			count := reader.run(row)
			t.add(reader.at(row), float64(count), depth)
			row = row[count*reader.size:]
		}
		if complete && t.colors > t.limit {
			t.pruneToDepth(t.root)
			complete = false
		}
	}
	return m, nil
}

// add puts a color in the tree.
//
// Parameters:
//   - s: the color.
//   - count: the number of pixels with the color.
//   - depth: the level of the node that gets the color.
func (t *tree) add(s shade, count float64, depth int) {
	const middle = raster.Max / 2.0
	path := t.path(&s)
	size, center := (raster.Max+1.0)/2, shade{middle, middle, middle, middle}
	n := t.root
	for level := 1; level <= depth; level++ {
		size *= 0.5
		id := int(path >> (4 * (maxDepth - level)) & 15)
		center.red += side(id&1, size)
		center.green += side(id&2, size)
		center.blue += side(id&4, size)
		center.alpha += side(id&8, size)
		child := n.children[id]
		if child == nil {
			child = t.newNode(n, id)
			if level == depth {
				t.colors++
			}
		}
		n = child
		r, g, b := scale*(s.red-center.red), scale*(s.green-center.green), scale*(s.blue-center.blue)
		distance := float64(r*r) + float64(g*g) + float64(b*b)
		if t.associate {
			a := scale * (s.alpha - center.alpha)
			distance += float64(a * a)
		}
		if !math.IsNaN(distance) {
			n.loss += float64(count * math.Sqrt(distance))
		}
		t.root.loss += n.loss
	}
	n.count += count
	if !t.associate {
		s.alpha = raster.Max
	}
	s = s.limited()
	n.total.add(count*scale, &s)
}

// side returns the size with the sign for one half of a node.
//
// Parameters:
//   - bit: the value 0 selects the first half.
//   - size: the distance between the centers of the node and its child.
func side(bit int, size float64) float64 {
	if bit != 0 {
		return size
	}
	return -size
}

// prune moves the colors of a node and its children to the parent.
func (t *tree) prune(n *node) {
	t.each(n, t.prune)
	if t.nodes > t.limit {
		n.parent.count += n.count
		n.parent.total.add(1, &n.total)
		n.parent.children[n.id] = nil
		t.nodes--
	}
}

// pruneLevel removes the last level.
func (t *tree) pruneLevel(n *node) {
	t.each(n, t.pruneLevel)
	if n.level == t.depth {
		t.prune(n)
	}
}

// pruneToDepth removes the levels that are too deep.
func (t *tree) pruneToDepth(n *node) {
	t.each(n, t.pruneToDepth)
	if n.level > t.depth {
		t.prune(n)
	}
}

// reduce removes the nodes with the smallest loss, until the number of colors is not larger than the limit.
func (t *tree) reduce() {
	if t.colors <= t.limit {
		return
	}
	losses := make([]float64, 0, t.nodes)
	t.losses(t.root, &losses)
	slices.Sort(losses)
	t.nextThreshold = 0
	if keep := 110 * (t.limit + 1) / 100; len(losses) > keep {
		t.nextThreshold = losses[len(losses)-keep]
	}
	for t.colors > t.limit {
		t.threshold = t.nextThreshold
		t.nextThreshold = t.root.loss - 1
		t.colors = 0
		t.pruneThreshold(t.root)
	}
}

// losses adds the losses of a node and its children to a list.
func (t *tree) losses(n *node, list *[]float64) {
	*list = append(*list, n.loss)
	t.each(n, func(c *node) { t.losses(c, list) })
}

// pruneThreshold removes the nodes with a loss that is not larger than the threshold. It counts the colors that stay.
func (t *tree) pruneThreshold(n *node) {
	t.each(n, t.pruneThreshold)
	if n.loss <= t.threshold {
		t.prune(n)
		return
	}
	if n.count > 0 {
		t.colors++
	}
	t.nextThreshold = min(t.nextThreshold, n.loss)
}

// palette returns the mean color of each node, and prepares the search for the nearest color.
func (t *tree) palette() []raster.Color {
	var colors []raster.Color
	var visit func(n *node)
	visit = func(n *node) {
		n.first = len(colors)
		t.each(n, visit)
		if n.count != 0 {
			colors = append(colors, t.mean(n))
		}
		n.last = len(colors)
	}
	visit(t.root)
	reader := pixels{associate: t.associate}
	t.shades = make([]shade, len(colors))
	for i, c := range colors {
		t.shades[i] = reader.weighted(shade{float64(c.Red), float64(c.Green), float64(c.Blue), float64(c.Alpha)})
	}
	return colors
}

// mean returns the mean color of the pixels in a node.
func (t *tree) mean(n *node) raster.Color {
	part := number.Reciprocal(n.count)
	c := raster.Color{Alpha: raster.Max}
	if t.associate {
		c.Alpha = float32(part * raster.Max * n.total.alpha)
	}
	if c.Alpha != raster.Max {
		part *= number.Reciprocal(scale * float64(c.Alpha))
	}
	part *= raster.Max
	c.Red, c.Green, c.Blue = float32(part*n.total.red), float32(part*n.total.green), float32(part*n.total.blue)
	return c
}

// nearest returns the number of the palette color that is nearest to a color. The components must be in the usual range.
func (t *tree) nearest(s *shade) int {
	path, n := t.path(s), t.root
	for level := 1; level < maxDepth; level++ {
		child := n.children[path>>(4*(maxDepth-level))&15]
		if child == nil {
			break
		}
		n = child
	}
	// The C program multiplies the color with alpha a second time here.
	r, g, b := s.red, s.green, s.blue
	if t.associate {
		f := scale * s.alpha
		r, g, b = f*r, f*g, f*b
	}
	best, closest := 0, math.Inf(1)
	first := n.parent.first
	for i := range t.shades[first:n.parent.last] {
		c := &t.shades[first+i]
		dr, dg, db := c.red-r, c.green-g, c.blue-b
		distance := float64(dr*dr) + float64(dg*dg) + float64(db*db)
		if t.associate {
			da := c.alpha - s.alpha
			distance += float64(da * da)
		}
		if distance <= closest {
			best, closest = first+i, distance
		}
	}
	return best
}

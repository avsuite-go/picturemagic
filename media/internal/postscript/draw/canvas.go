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

package draw

import "slices"

// clip is an area that limits the painted area. The areas before it limit it more.
type clip struct {
	before  *clip
	path    *path
	evenOdd bool
	depth   int
}

// level is the state of the PDF file after an operator "q".
type level struct {
	area         *clip
	fill, stroke string // The operators for the current colors.
	pen          string // The operators for the current properties of a line.
}

// canvas collects the commands for a page or for a pattern.
type canvas struct {
	commands []byte
	levels   []level
	marked   bool // The program painted something.
}

// newCanvas makes an empty canvas.
func newCanvas() *canvas { return &canvas{levels: []level{{}}} }

// top returns the current state of the file.
func (c *canvas) top() *level { return &c.levels[len(c.levels)-1] }

// limit makes an area the current area of the file.
//
// Parameters:
//   - area: the area, or nil for the full page.
func (c *canvas) limit(area *clip) {
	depth := func(a *clip) int {
		if a == nil {
			return 0
		}
		return a.depth
	}
	// Find the last area that the file and the new list have in common.
	var missing []*clip
	common := area
	for depth(common) >= len(c.levels) {
		missing = append(missing, common)
		common = common.before
	}
	for common != nil && c.levels[common.depth].area != common {
		missing = append(missing, common)
		common = common.before
	}
	for len(c.levels) > depth(common)+1 {
		c.commands = append(c.commands, "Q\n"...)
		c.levels = c.levels[:len(c.levels)-1]
	}
	for _, a := range slices.Backward(missing) {
		next := *c.top()
		next.area = a
		c.levels = append(c.levels, next)
		c.commands = append(c.commands, "q\n"...)
		c.trace(a.path)
		if len(a.path.segments) == 0 {
			c.commands = append(c.commands, "0 0 m "...) // An empty path hides everything.
		}
		if a.evenOdd {
			c.commands = append(c.commands, "W* n\n"...)
		} else {
			c.commands = append(c.commands, "W n\n"...)
		}
	}
}

// set writes operators if they are not the same as the last ones.
//
// Parameters:
//   - last: the last operators.
//   - operators: the new ones.
func (c *canvas) set(last *string, operators string) {
	if *last != operators {
		*last = operators
		c.commands = append(append(c.commands, operators...), '\n')
	}
}

// trace writes a path.
func (c *canvas) trace(p *path) {
	for i := range p.segments {
		s := &p.segments[i]
		for _, q := range s.ends() {
			c.commands = append(appendNumber(c.commands, q.x, 4), ' ')
			c.commands = append(appendNumber(c.commands, q.y, 4), ' ')
		}
		c.commands = append(c.commands, s.kind, '\n')
	}
}

// finish ends all states of the file, and returns the commands.
func (c *canvas) finish() []byte {
	c.limit(nil)
	return c.commands
}

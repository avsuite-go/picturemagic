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

package pdffile

import (
	"slices"

	"github.com/avsuite-go/picturemagic/media/internal/shape"
)

// Clip is an area that limits the painted area. The areas before it limit it more.
type Clip struct {
	Before  *Clip
	Path    *shape.Path
	EvenOdd bool
	Depth   int
}

// Within returns an area that limits the painted area more.
//
// Parameters:
//   - path: the area.
//   - evenOdd: an area with an even number of lines around it is not a part of the path.
func (c *Clip) Within(path shape.Path, evenOdd bool) *Clip {
	depth := 1
	if c != nil {
		depth += c.Depth
	}
	path.Segments = slices.Clip(path.Segments)
	return &Clip{Before: c, Path: &path, EvenOdd: evenOdd, Depth: depth}
}

// Level is the state of the PDF file after an operator "q".
type Level struct {
	area         *Clip
	Fill, Stroke string // The operators for the current colors.
	Pen          string // The operators for the current properties of a line.
}

// Canvas collects the commands for a page or for a pattern.
type Canvas struct {
	Commands []byte
	levels   []Level
	Marked   bool // The program painted something.
}

// NewCanvas makes an empty canvas.
func NewCanvas() *Canvas { return &Canvas{levels: []Level{{}}} }

// Top returns the current state of the file.
func (c *Canvas) Top() *Level { return &c.levels[len(c.levels)-1] }

// Limit makes an area the current area of the file.
//
// Parameters:
//   - area: the area, or nil for the full page.
func (c *Canvas) Limit(area *Clip) {
	depth := func(a *Clip) int {
		if a == nil {
			return 0
		}
		return a.Depth
	}
	// Find the last area that the file and the new list have in common.
	var missing []*Clip
	common := area
	for depth(common) >= len(c.levels) {
		missing = append(missing, common)
		common = common.Before
	}
	for common != nil && c.levels[common.Depth].area != common {
		missing = append(missing, common)
		common = common.Before
	}
	for len(c.levels) > depth(common)+1 {
		c.Commands = append(c.Commands, "Q\n"...)
		c.levels = c.levels[:len(c.levels)-1]
	}
	for _, a := range slices.Backward(missing) {
		next := *c.Top()
		next.area = a
		c.levels = append(c.levels, next)
		c.Commands = append(c.Commands, "q\n"...)
		c.Trace(a.Path)
		if len(a.Path.Segments) == 0 {
			c.Commands = append(c.Commands, "0 0 m "...) // An empty path hides everything.
		}
		if a.EvenOdd {
			c.Commands = append(c.Commands, "W* n\n"...)
		} else {
			c.Commands = append(c.Commands, "W n\n"...)
		}
	}
}

// Set writes operators if they are not the same as the last ones.
//
// Parameters:
//   - last: the last operators.
//   - operators: the new ones.
func (c *Canvas) Set(last *string, operators string) {
	if *last != operators {
		*last = operators
		c.Commands = append(append(c.Commands, operators...), '\n')
	}
}

// Trace writes a path.
func (c *Canvas) Trace(p *shape.Path) { c.Commands = AppendPath(c.Commands, p) }

// Fill paints an area with the current color of the file.
//
// Parameters:
//   - area: the area.
//   - evenOdd: an area with an even number of lines around it is not a part of the path.
func (c *Canvas) Fill(area *shape.Path, evenOdd bool) {
	c.Trace(area)
	if evenOdd {
		c.Commands = append(c.Commands, "f*\n"...)
	} else {
		c.Commands = append(c.Commands, "f\n"...)
	}
}

// Finish ends all states of the file, and returns the commands.
func (c *Canvas) Finish() []byte {
	c.Limit(nil)
	return c.Commands
}

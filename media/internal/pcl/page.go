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

package pcl

import (
	"maps"
	"math"

	"github.com/avsuite-go/picturemagic/media/internal/shape"
)

// paper is a size of paper in points.
type paper struct{ width, height float64 }

const millimeter = points / 25.4

// letterPaper is the usual paper.
const letterPaper = 2

// papers has the sizes of paper for the command "Page Size".
var papers = map[int]paper{
	1: {7.25 * points, 10.5 * points}, letterPaper: {8.5 * points, 11 * points}, 3: {8.5 * points, 14 * points},
	5: {5.5 * points, 8.5 * points}, 6: {11 * points, 17 * points}, 24: {105 * millimeter, 148 * millimeter},
	25: {148 * millimeter, 210 * millimeter}, 26: {210 * millimeter, 297 * millimeter}, 27: {297 * millimeter, 420 * millimeter},
	44: {128 * millimeter, 182 * millimeter}, 45: {182 * millimeter, 257 * millimeter}, 46: {257 * millimeter, 364 * millimeter},
	71: {100 * millimeter, 148 * millimeter}, 72: {148 * millimeter, 200 * millimeter}, 80: {3.875 * points, 7.5 * points},
	81: {4.125 * points, 9.5 * points}, 90: {110 * millimeter, 220 * millimeter}, 91: {162 * millimeter, 229 * millimeter},
	100: {176 * millimeter, 250 * millimeter},
}

// layout has the settings for the page and the cursor. All lengths are in points. The vertical positions increase from the top to the
// bottom.
type layout struct {
	paper       int
	orientation int // The number of turns by 90 degrees of the page to the left.
	direction   int // The number of turns by 90 degrees of the text on the page to the left.

	left, right, top, bottom float64 // The margins.
	column                   float64 // The distance between columns, or 0 if the font gives it.
	row                      float64 // The distance between rows.
	unit                     float64 // The unit of the commands for the cursor.
	lineEnd                  int     // Tells which other control characters a control character includes.
	wrap                     bool    // A line that is too long continues in the next line.
	perforation              bool    // A page ends at the bottom margin.
}

// newLayout returns the settings at the start of a document. The function [printer.startPage] sets the margins.
func newLayout() layout {
	return layout{paper: letterPaper, row: 12, unit: points / 300.0, perforation: true}
}

// logicalPage returns the size of the area for the cursor before the text turns, and the matrix that changes its positions to those of
// the PDF page.
func (p *printer) logicalPage() (width, height float64, m shape.Matrix) {
	// A small part of the paper at the sides does not belong to the area.
	side, landscape := 75.0, 60.0
	if p.paper >= 24 && p.paper <= 27 {
		side, landscape = 71, 59
	}
	if p.orientation%2 != 0 {
		side = landscape
	}
	side *= points / 300.0
	switch p.orientation {
	case 1:
		return p.height - 2*side, p.width, shape.Matrix{0, 1, 1, 0, 0, side}
	case 2:
		return p.width - 2*side, p.height, shape.Matrix{-1, 0, 0, 1, p.width - side, 0}
	case 3:
		return p.height - 2*side, p.width, shape.Matrix{0, -1, -1, 0, p.width, p.height - side}
	}
	return p.width - 2*side, p.height, shape.Matrix{1, 0, 0, -1, side, p.height}
}

// turned returns the matrix from the positions of the turned text to those of the logical page.
//
// Parameters:
//   - direction: the number of turns by 90 degrees.
//   - width, height: the size of the logical page.
func turned(direction int, width, height float64) shape.Matrix {
	return [4]shape.Matrix{shape.Identity, {0, -1, 1, 0, 0, height}, {-1, 0, 0, -1, width, height}, {0, 1, -1, 0, width, 0}}[direction]
}

// frame returns the size of the area for the cursor, and the matrix that changes its positions to those of the PDF page.
func (p *printer) frame() (width, height float64, m shape.Matrix) {
	width, height, m = p.logicalPage()
	m = turned(p.direction, width, height).Then(m)
	if p.direction%2 != 0 {
		width, height = height, width
	}
	return width, height, m
}

// startPage sets the usual margins for the paper and the orientation.
func (p *printer) startPage() {
	p.direction, p.left, p.top = 0, 0, points/2
	width, height, _ := p.frame()
	p.right = width
	p.bottom = height - points/2
}

// home moves the cursor to the start of the first line.
func (p *printer) home() {
	p.at, p.moved = shape.Pt(p.left, p.top+0.75*p.row), false
}

// follow moves the cursor to the start of the first line, if the document did not move it on this page.
func (p *printer) follow() {
	if !p.moved && !p.Marked {
		p.home()
	}
}

// moveX moves the cursor in the line.
//
// Parameters:
//   - c: the command. A value with a sign is a distance.
//   - unit: the unit of the value.
func (p *printer) moveX(c command, unit float64) error {
	x := c.value * unit
	if c.signed {
		x += p.at.X
	}
	width, _, _ := p.frame()
	p.at.X, p.moved = min(max(x, 0), width), true
	return nil
}

// moveY moves the cursor to a different line.
//
// Parameters:
//   - c: the command. A value with a sign is a distance.
//   - unit: the unit of the value.
//   - offset: the position of the value 0 below the top margin.
func (p *printer) moveY(c command, unit, offset float64) error {
	y := c.value * unit
	if c.signed {
		y += p.at.Y
	} else {
		y += p.top + offset
	}
	return p.toY(y)
}

// toY moves the cursor to a vertical position.
func (p *printer) toY(y float64) error {
	_, height, _ := p.frame()
	y = min(max(y, 0), height)
	if y != p.at.Y {
		if err := p.endUnderline(); err != nil {
			return err
		}
	}
	p.at.Y, p.moved = y, true
	return nil
}

// feed moves the cursor down. At the end of the page, a new page starts.
//
// Parameters:
//   - distance: the distance.
func (p *printer) feed(distance float64) error {
	if p.perforation && p.at.Y+distance > p.bottom+1e-6 {
		if err := p.finishPage(); err != nil {
			return err
		}
		p.at.Y = p.top + 0.75*p.row
		return nil
	}
	return p.toY(p.at.Y + distance)
}

// control executes a control character.
func (p *printer) control(b byte) error {
	const carriageReturn, lineFeeds = 1, 2 // The bits of the setting lineEnd.
	switch b {
	case '\b':
		p.at.X, p.moved = max(p.at.X-p.last, p.left), true
	case '\t':
		const columns = 8
		step := columns * p.columnWidth()
		p.at.X, p.moved = min(p.left+(math.Floor((p.at.X-p.left)/step+1e-6)+1)*step, max(p.right, p.at.X)), true
	case '\n':
		if p.lineEnd&lineFeeds != 0 {
			p.at.X = p.left
		}
		return p.feed(p.row)
	case '\f':
		if p.lineEnd&lineFeeds != 0 {
			p.at.X = p.left
		}
		if err := p.finishPage(); err != nil {
			return err
		}
		p.at.Y = p.top + 0.75*p.row
	case '\r':
		p.at.X, p.moved = p.left, true
		if p.lineEnd&carriageReturn != 0 {
			return p.feed(p.row)
		}
	case 0x0e, 0x0f:
		p.shift = int(0x0f - b)
		p.column = 0
	}
	return nil
}

// newPaper changes the paper or the orientation. A page that has contents ends.
func (p *printer) newPaper(size, orientation int) error {
	if err := p.ejectMarked(); err != nil {
		return err
	}
	p.paper, p.orientation = size, orientation
	p.width, p.height = papers[size].width, papers[size].height
	p.startPage()
	p.home()
	p.plotter.newFrame()
	return nil
}

// turn changes the direction of the text. The cursor and the margins stay at their places on the paper.
//
// Parameters:
//   - direction: the number of turns by 90 degrees.
func (p *printer) turn(direction int) error {
	if err := p.endUnderline(); err != nil {
		return err
	}
	_, _, before := p.frame()
	p.direction = direction
	_, _, after := p.frame()
	inverse, _ := after.Invert()
	m := before.Then(inverse)
	p.at = m.Apply(p.at)
	a, b := m.Apply(shape.Pt(p.left, p.top)), m.Apply(shape.Pt(p.right, p.bottom))
	p.left, p.right, p.top, p.bottom = min(a.X, b.X), max(a.X, b.X), min(a.Y, b.Y), max(a.Y, b.Y)
	return nil
}

// printerCommands has the commands of PCL 5 that do not change pictures.
var printerCommands = map[string]func(p *printer, c command) error{}

func init() {
	for _, list := range []map[string]func(*printer, command) error{layoutCommands, textCommands, fontCommands(), drawingCommands} {
		maps.Copy(printerCommands, list)
	}
}

// frameCommand returns a command that changes the frame for drawings.
//
// Parameters:
//   - change: changes the frame. The value is not negative.
func frameCommand(change func(g *plotter, value float64)) func(p *printer, c command) error {
	return func(p *printer, c command) error {
		g := p.plotter
		change(g, math.Abs(c.value))
		g.low, g.high = shape.Point{}, g.limits()
		g.window = nil
		return nil
	}
}

// decipoint is the unit of the commands for exact positions.
const decipoint = points / 720.0

// layoutCommands has the commands for the page and the cursor.
var layoutCommands = map[string]func(p *printer, c command) error{
	"9": func(p *printer, _ command) error {
		p.left = 0
		p.right, _, _ = p.frame()
		return nil
	},
	"=": func(p *printer, _ command) error { return p.feed(p.row / 2) },
	"&lA": func(p *printer, c command) error {
		if _, found := papers[c.integer()]; !found {
			return nil
		}
		return p.newPaper(c.integer(), p.orientation)
	},
	"&lO": func(p *printer, c command) error {
		if c.integer() > 3 {
			return nil
		}
		return p.newPaper(p.paper, c.integer())
	},
	"&lP": func(p *printer, c command) error { // An old command: the length of the paper in lines.
		height := c.value * p.row
		for _, size := range []int{letterPaper, 1, 3, 6, 26} {
			if math.Abs(papers[size].height-height) <= p.row/2 {
				return p.newPaper(size, p.orientation)
			}
		}
		return nil
	},
	"&lH": func(p *printer, _ command) error {
		marked := p.Marked
		if err := p.ejectMarked(); err != nil || !marked {
			return err
		}
		p.home()
		return nil
	},
	"&aG": func(p *printer, _ command) error {
		marked := p.Marked
		if err := p.ejectMarked(); err != nil || !marked {
			return err
		}
		p.home()
		return nil
	},
	"&lE": func(p *printer, c command) error {
		_, height, _ := p.frame()
		if top := math.Abs(c.value) * p.row; top < height {
			p.top, p.bottom = top, max(height-points/2, top)
			p.follow()
		}
		return nil
	},
	"&lF": func(p *printer, c command) error {
		_, height, _ := p.frame()
		if bottom := p.top + math.Abs(c.value)*p.row; bottom <= height+1e-6 && c.value != 0 {
			p.bottom = bottom
		}
		return nil
	},
	"&lL": func(p *printer, c command) error { p.perforation = c.value != 0; return nil },
	"&lC": func(p *printer, c command) error {
		p.row = math.Abs(c.value) * points / 48
		p.follow()
		return nil
	},
	"&lD": func(p *printer, c command) error {
		if c.value != 0 {
			p.row = points / math.Abs(c.value)
			p.follow()
		}
		return nil
	},
	"&aP": func(p *printer, c command) error {
		if angle := c.integer(); angle%90 == 0 && angle < 360 {
			return p.turn(angle / 90)
		}
		return nil
	},
	"&aL": func(p *printer, c command) error {
		if left := math.Abs(c.value) * p.columnWidth(); left < p.right {
			p.left = left
			p.at.X = max(p.at.X, left)
		}
		return nil
	},
	"&aM": func(p *printer, c command) error {
		width, _, _ := p.frame()
		if right := min((math.Abs(c.value)+1)*p.columnWidth(), width); right > p.left {
			p.right = right
			p.at.X = min(p.at.X, right)
		}
		return nil
	},
	"&aC": func(p *printer, c command) error { return p.moveX(c, p.columnWidth()) },
	"&aH": func(p *printer, c command) error { return p.moveX(c, decipoint) },
	"*pX": func(p *printer, c command) error { return p.moveX(c, p.unit) },
	"&aR": func(p *printer, c command) error { return p.moveY(c, p.row, 0.75*p.row) },
	"&aV": func(p *printer, c command) error { return p.moveY(c, decipoint, 0) },
	"*pY": func(p *printer, c command) error { return p.moveY(c, p.unit, 0) },
	"&uD": func(p *printer, c command) error {
		if c.value > 0 {
			p.unit = points / c.value
		}
		return nil
	},
	"&kH": func(p *printer, c command) error { p.column = math.Abs(c.value) * points / 120; return nil },
	"&kG": func(p *printer, c command) error { p.lineEnd = c.integer(); return nil },
	"&sC": func(p *printer, c command) error { p.wrap = c.value == 0; return nil },
	"*cX": frameCommand(func(g *plotter, v float64) { g.frameSize.X = v * decipoint }),
	"*cY": frameCommand(func(g *plotter, v float64) { g.frameSize.Y = v * decipoint }),
	"*cK": frameCommand(func(g *plotter, v float64) { g.plotSize.X = v * points }),
	"*cL": frameCommand(func(g *plotter, v float64) { g.plotSize.Y = v * points }),
	"*cT": frameCommand(func(g *plotter, _ float64) {
		_, _, m := g.frame()
		_, _, page := g.logicalPage()
		inverse, _ := page.Invert()
		g.anchor, g.anchored = inverse.Apply(m.Apply(g.at)), true
	}),
	"&fY": func(p *printer, c command) error { p.macro = c.integer(); return nil },
	"&fS": func(p *printer, c command) error {
		const most = 20
		n := len(p.saved)
		switch {
		case c.value == 0 && n < most:
			_, _, m := p.frame()
			p.saved = append(p.saved, m.Apply(p.at))
		case c.value == 1 && n > 0:
			_, _, m := p.frame()
			inverse, _ := m.Invert()
			to := inverse.Apply(p.saved[n-1])
			p.saved = p.saved[:n-1]
			p.at.X = to.X
			return p.toY(to.Y)
		}
		return nil
	},
}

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

// Package draw changes the pages of a PostScript program to a PDF document. A library for PDF files can then draw them.
package draw

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"

	"github.com/avsuite-go/picturemagic/media/internal/postscript"
)

// maxPages is the largest number of pages.
const maxPages = 1 << 16

// Limits is the usual value of [Options.Limits].
var Limits = postscript.Limits{Steps: 1 << 30, Memory: 1 << 30}

// Options controls [Document].
type Options struct {
	Box    [4]float64 // The left, lower, right and upper position of the area that each page shows.
	Pixel  float64    // The size of a pixel in points. Lines that are less wide have a lighter color, as in Ghostscript.
	Limits postscript.Limits
}

// Document executes a PostScript program, and returns a PDF document with its pages. If the program finishes no page, the document has the
// one that it started.
//
// Parameters:
//   - program: the text of the program.
//   - o: the options.
func Document(program io.Reader, o Options) ([]byte, error) {
	in := postscript.New(o.Limits)
	p := &painter{in: in, document: newDocument(o.Box), canvas: newCanvas(), faces: map[*postscript.Dict]*face{},
		patterns: map[*postscript.Dict]*pattern{}, maps: map[*postscript.Dict]*characterMap{},
		numbered: map[*postscript.Dict]*numbered{}, box: o.Box, pixel: o.Pixel}
	if err := p.reset(); err != nil {
		return nil, err
	}
	in.Saved, in.Restored = p.saveAll, p.restoreAll
	in.Filters = map[postscript.Name]func(*postscript.File, *postscript.Dict) (io.Reader, error){"DCTDecode": lateFilter(decodeJPEG),
		"CCITTFaxDecode": lateFilter(decodeFax)}
	for _, operators := range []map[postscript.Name]func(*painter) error{stateOperators, pathOperators, colorOperators, paintOperators,
		textOperators, pageOperators} {
		for name, run := range operators {
			in.Define(name, func(*postscript.Interpreter) error { return run(p) })
		}
	}
	p.addFonts()
	if err := in.Run(program); err != nil {
		if errors.Is(err, postscript.ErrWork) {
			return nil, err
		}
		return nil, fmt.Errorf("PostScript error: %w", err)
	}
	if len(p.pages) == 0 {
		p.document.page(p.canvas.finish())
	}
	return p.document.file(), nil
}

// state is the graphics state. The operator "gsave" keeps a copy of it.
type state struct {
	matrix    matrix
	path      path
	clip      *clip
	paint     paint
	width     float64
	cap, join int
	miter     float64
	dash      []float64
	dashStart float64
	font      *postscript.Dict
	other     map[postscript.Name]postscript.Object // The values of settings without an effect. No code changes the map itself.
	fixed     bool                                  // The program cannot change the color, because it draws the shape of a letter or a pattern.
	clips     []*clip                               // The areas from "clipsave".
	null      bool                                  // Nothing is visible.
}

// saved is an entry of the stack for the operator "gsave".
type saved struct {
	state
	all bool // The operator "save" made the entry. The operator "grestore" does not remove it.
}

// painter executes the graphics operators of a program.
type painter struct {
	*document
	*canvas
	state
	in       *postscript.Interpreter
	stack    []saved
	box      [4]float64
	pixel    float64
	hidden   int // The number of operators that currently measure text, and thus paint nothing.
	depth    int // The number of letters and patterns that contain the current operator.
	letter   *letter
	faces    map[*postscript.Dict]*face
	patterns map[*postscript.Dict]*pattern
	maps     map[*postscript.Dict]*characterMap
	numbered map[*postscript.Dict]*numbered // The key is the first dictionary in the entry "FDArray" of a font.
}

// maxDepth is the largest number of letters and patterns that contain each other.
const maxDepth = 8

// maxStack is the largest number of saved states.
const maxStack = 10000

// reset gives the settings the values that they have at the start of a page.
func (p *painter) reset() error {
	font, other := p.font, p.other
	p.state = state{matrix: identity, width: 1, miter: 10, font: font, other: other}
	return p.setDevice(0)
}

// save is the operator "gsave".
func (p *painter) save(all bool) error {
	if len(p.stack) >= maxStack {
		return postscript.ErrLimitCheck
	}
	p.path.segments = slices.Clip(p.path.segments) // The two paths must not share new parts.
	p.stack = append(p.stack, saved{p.state, all})
	return nil
}

// restore is the operator "grestore".
func (p *painter) restore() {
	n := len(p.stack) - 1
	if n < 0 {
		return
	}
	p.state = p.stack[n].state
	if !p.stack[n].all {
		p.stack = p.stack[:n]
	}
}

// saveAll keeps the state for the operator "save". It returns the size of the stack.
func (p *painter) saveAll() any {
	n := len(p.stack)
	p.stack = append(p.stack, saved{p.state, true})
	return n
}

// restoreAll is the part of the operator "restore" for the graphics state.
//
// Parameters:
//   - state: the result of [painter.saveAll].
func (p *painter) restoreAll(state any) {
	if n := state.(int); n < len(p.stack) {
		p.state = p.stack[n].state
		p.stack = p.stack[:n]
	}
}

// visible returns true if the painter paints now. The function selects the current area.
func (p *painter) visible() bool {
	if s, ok := p.paint.space.(*tint); p.hidden > 0 || p.null || ok && s.none && p.paint.pattern == nil {
		return false
	}
	if s, ok := p.paint.space.(patternSpace); ok && p.paint.pattern == nil && s.space == nil {
		return false
	}
	p.canvas.limit(p.clip)
	return true
}

// painted counts the memory that a painting operator used.
//
// Parameters:
//   - before: the size of the text before the operator.
func (p *painter) painted(before int) error {
	p.marked = true
	return p.in.Use(max(len(p.commands)-before, 0))
}

// fill paints the area in a path.
//
// Parameters:
//   - area: the path.
//   - evenOdd: an area with an even number of lines around it is not a part of the path.
func (p *painter) fill(area *path, evenOdd bool) error {
	before := len(p.commands)
	if len(area.segments) == 0 || !p.visible() {
		return nil
	}
	p.set(&p.top().fill, p.paint.command(p.document, false))
	p.canvas.trace(area)
	if evenOdd {
		p.commands = append(p.commands, "f*\n"...)
	} else {
		p.commands = append(p.commands, "f\n"...)
	}
	return p.painted(before)
}

// stroke paints a path with the current pen.
//
// Parameters:
//   - line: the path.
//   - m: the matrix for the shape of the pen.
func (p *painter) stroke(line *path, m matrix) error {
	before := len(p.commands)
	scale := math.Sqrt(math.Abs(m.determinant()))
	if len(line.segments) == 0 || scale == 0 || math.IsNaN(scale) || math.IsInf(scale, 0) || !p.visible() {
		return nil
	}
	// The library draws thin lines with the width of a pixel, and it always has a round pen. Ghostscript paints each quarter of a pixel
	// that a line touches, thus the lines are a little wider.
	const more = 0.25
	if width := p.width * scale; width < p.pixel || !m.uniform() {
		s := p.state
		s.width = max(width, min(width+more*p.pixel, p.pixel)) / scale
		if err := p.in.Use(len(line.segments) * 1000); err != nil {
			return err
		}
		return p.fill(line.outline(m, &s), false)
	}
	p.set(&p.top().stroke, p.paint.command(p.document, true))
	pen := fmt.Appendf(nil, "%s w %d J %d j %s M [", number(p.width*scale), p.cap, p.join, number(max(p.miter, 1)))
	total := 0.0
	for _, v := range p.dash {
		total += v * scale
	}
	if total > 1e-3 { // The lines have no visible spaces if the pattern is too small.
		for _, v := range p.dash {
			pen = append(appendNumber(pen, v*scale, 5), ' ')
		}
	}
	pen = append(append(pen, "] "...), number(p.dashStart*scale)...)
	p.set(&p.top().pen, string(append(pen, " d"...)))
	p.canvas.trace(line)
	p.commands = append(p.commands, "S\n"...)
	return p.painted(before)
}

// limitTo makes an area a new limit of the painted area.
//
// Parameters:
//   - area: the area.
//   - evenOdd: refer to [painter.fill].
func (p *painter) limitTo(area path, evenOdd bool) {
	depth := 1
	if p.clip != nil {
		depth += p.clip.depth
	}
	area.segments = slices.Clip(area.segments)
	p.clip = &clip{before: p.clip, path: &area, evenOdd: evenOdd, depth: depth}
}

// maxClips is the largest number of areas that limit each other. More of them than that are not necessary for a picture.
const maxClips = 4000

// within executes a part of a program with its own canvas, and returns the commands.
//
// Parameters:
//   - m: the matrix at the start.
//   - fixed: the part cannot select colors.
//   - run: executes the part.
func (p *painter) within(m matrix, fixed bool, run func() error) ([]byte, error) {
	if p.depth >= maxDepth {
		return nil, postscript.ErrLimitCheck
	}
	page, hidden, stack, before := p.canvas, p.hidden, p.stack, p.state
	p.depth++
	p.canvas, p.hidden, p.stack = newCanvas(), 0, slices.Clip(stack)
	defer func() {
		p.depth--
		p.canvas, p.hidden, p.stack, p.state = page, hidden, stack, before
	}()
	if err := p.reset(); err != nil {
		return nil, err
	}
	p.matrix, p.fixed = m, fixed
	if err := run(); err != nil {
		return nil, err
	}
	return p.canvas.finish(), nil
}

// showPage ends the current page.
//
// Parameters:
//   - keep: the next page starts with the contents of this one.
func (p *painter) showPage(keep bool) error {
	if p.depth > 0 {
		return postscript.ErrUndefined
	}
	if len(p.pages) >= maxPages {
		return postscript.ErrLimitCheck
	}
	text := p.canvas.finish()
	p.document.page(text)
	marked := p.marked
	p.canvas = newCanvas()
	if keep {
		p.commands, p.marked = bytes.Clone(text), marked
		if err := p.in.Use(len(text)); err != nil {
			return err
		}
		p.commands = append([]byte("q\n"), append(p.commands, "Q\n"...)...)
		return nil
	}
	return p.reset()
}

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

// Package xps changes XPS and OpenXPS documents to PDF documents that exist only in the memory.
package xps

import (
	"fmt"
	"math"
	"strings"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/media/internal/pdffile"
	"github.com/avsuite-go/picturemagic/media/internal/shape"
	"github.com/avsuite-go/picturemagic/media/internal/typeface"
)

// These are the limits for the drawing of the pages.
const (
	maxLevels = 50      // The largest number of brushes in brushes.
	maxOutput = 1 << 29 // The largest number of bytes of the drawing commands.
	maxPages  = 1 << 16
)

// units changes the units of XPS (1/96 inch) to points.
const units = 0.75

// Options has the settings for a document.
type Options struct {
	Pixel    float64          // The size of a pixel in points.
	Selected func(i int) bool // Tells if the user selected a page. The first page has the number 0.
	Pictures *format.DecodeOptions
}

// drawing makes the PDF file.
type drawing struct {
	*pdffile.Document
	*archive
	options  Options
	base     string             // The name of the current part.
	scopes   []map[string]*node // The resources of the current element and of the elements around it.
	faces    map[string]*typeface.Face
	pictures map[string]*picture
	width    float64 // The size of the current page in points.
	height   float64
	out      []byte // The commands of the current page or group.
	size     int    // The number of bytes of the finished commands.
	levels   int    // The number of brushes around the current element.
	err      error  // The first error that stops the work.
}

// Document changes the file. The result is a PDF file with the same number of pages. The pages that the user did not select are empty.
//
// Parameters:
//   - data: the XPS file.
//   - o: the settings.
func Document(data []byte, o Options) ([]byte, error) {
	a, err := openArchive(data)
	if err != nil {
		return nil, err
	}
	list, err := a.pages()
	if err != nil {
		return nil, err
	}
	if len(list) > maxPages {
		return nil, ErrSize
	}
	d := &drawing{Document: pdffile.New(), archive: a, options: o, faces: map[string]*typeface.Face{}, pictures: map[string]*picture{}}
	for i, name := range list {
		if !o.Selected(i) {
			d.Page(nil, [4]float64{0, 0, 1, 1})
			continue
		}
		page, err := a.markup(name)
		if err != nil {
			return nil, err
		}
		width, height := page.number("Width", 816)*units, page.number("Height", 1056)*units
		if width <= 0 || height <= 0 {
			return nil, fmt.Errorf("XPS: the page %d has no size", i+1)
		}
		d.base, d.out, d.width, d.height = name, nil, width, height
		d.contents(page, shape.Matrix{units, 0, 0, -units, 0, height})
		if d.err != nil {
			return nil, d.err
		}
		d.Page(d.out, [4]float64{0, 0, width, height})
	}
	return d.File(), nil
}

// property returns a property of an element: a text, or an element for a value with parts. The two results can be empty.
//
// Parameters:
//   - n: the element.
//   - name: the name of the property.
func (d *drawing) property(n *node, name string) (string, *node) {
	text, found := n.values[name]
	if !found {
		if e := n.child(n.name + "." + name); e != nil && len(e.children) > 0 {
			return "", e.children[0]
		}
		return "", nil
	}
	key, ok := strings.CutPrefix(text, "{StaticResource ")
	if !ok {
		return text, nil
	}
	key = strings.TrimSpace(strings.TrimSuffix(key, "}"))
	for i := len(d.scopes) - 1; i >= 0; i-- {
		if e := d.scopes[i][key]; e != nil {
			return "", e
		}
	}
	return "", nil
}

// matrix returns a property that is a matrix.
//
// Parameters:
//   - n: the element.
//   - name: the name of the property, such as "RenderTransform".
func (d *drawing) matrix(n *node, name string) shape.Matrix {
	text, e := d.property(n, name)
	if e != nil {
		text = e.values["Matrix"]
	}
	if list := numbers(text); len(list) == 6 {
		return shape.Matrix(list)
	}
	return shape.Identity
}

// enter adds the resources of an element. It returns the function that removes them.
func (d *drawing) enter(n *node) (leave func()) {
	count, base := len(d.scopes), d.base
	if e := n.child(n.name + ".Resources"); e != nil {
		if e = e.child("ResourceDictionary"); e != nil {
			if source := e.values["Source"]; source != "" {
				if other, err := d.markup(partName(d.base, source)); err == nil {
					e = other
				}
			}
			scope := make(map[string]*node, len(e.children))
			for _, c := range e.children {
				scope[c.values["Key"]] = c
			}
			d.scopes = append(d.scopes, scope)
		}
	}
	return func() { d.scopes, d.base = d.scopes[:count], base }
}

// add adds commands to the page.
func (d *drawing) add(text string, values ...any) { d.out = fmt.Appendf(d.out, text, values...) }

// contents draws the elements in a page, a canvas or a brush.
//
// Parameters:
//   - n: the element that contains them.
//   - m: changes its coordinates to those of the PDF page.
func (d *drawing) contents(n *node, m shape.Matrix) {
	defer d.enter(n)()
	for _, c := range n.children {
		if d.err != nil {
			return
		}
		if len(d.out)+d.size > maxOutput {
			d.err = ErrSize
			return
		}
		switch c.name {
		case "Canvas", "Path", "Glyphs":
			d.element(c, m)
		}
	}
}

// element draws an element with its clipping area, its opacity and its matrix.
//
// Parameters:
//   - n: the element.
//   - m: the matrix of the elements around it.
func (d *drawing) element(n *node, m shape.Matrix) {
	m = d.matrix(n, "RenderTransform").Then(m)
	if m.Determinant() == 0 {
		return
	}
	opacity := min(max(n.number("Opacity", 1), 0), 1)
	if opacity == 0 {
		return
	}
	clip := d.geometry(n, "Clip")
	_, mask := d.property(n, "OpacityMask")
	if clip != nil || mask != nil {
		d.out = append(d.out, "q\n"...)
		defer func() { d.out = append(d.out, "Q\n"...) }()
	}
	if clip != nil {
		var area shape.Path
		area.Add(&clip.fill, m)
		d.clip(&area, clip.nonZero)
	}
	if mask != nil {
		d.opacityMask(mask, m)
	}
	// draw adds the commands for the element, without its opacity mask.
	draw := func(opacity float64) {
		switch n.name {
		case "Canvas":
			d.contents(n, m)
		case "Path":
			d.path(n, m, opacity)
		case "Glyphs":
			d.glyphs(n, m, opacity)
		}
	}
	if mask == nil && (n.name != "Canvas" || opacity == 1) {
		draw(opacity)
		return
	}
	// The element is one picture. Thus parts of it that are above other parts hide them.
	name := d.group(func() { draw(1) }, true)
	d.add("q %s gs %s Do Q\n", d.opacity(opacity), name)
}

// clip makes an area the clipping area.
//
// Parameters:
//   - area: the area on the PDF page.
//   - nonZero: the rule for its inner part.
func (d *drawing) clip(area *shape.Path, nonZero bool) {
	if len(area.Segments) == 0 {
		d.out = append(d.out, "0 0 m "...) // An empty path hides everything.
	}
	d.out = pdffile.AppendPath(d.out, area)
	if nonZero {
		d.out = append(d.out, "W n\n"...)
	} else {
		d.out = append(d.out, "W* n\n"...)
	}
}

// opacity returns the name of a graphics state with an opacity.
func (d *drawing) opacity(v float64) string {
	return d.Resource("ExtGState", fmt.Appendf(nil, "<</ca %s>>", pdffile.Number(v)))
}

// group makes a form from drawing commands, and returns its name.
//
// Parameters:
//   - draw: adds the commands.
//   - blended: the form is one picture for the opacity and not a list of independent elements.
func (d *drawing) group(draw func(), blended bool) string {
	before := d.out
	d.out = nil
	d.size += len(before)
	draw()
	d.size -= len(before)
	commands := d.out
	d.out = before
	d.size += len(commands)
	dictionary := "/Type/XObject/Subtype/Form/BBox[-1000000 -1000000 1000000 1000000]" + fmt.Sprintf("/Resources %d 0 R", pdffile.ResourcesObject)
	if blended {
		dictionary += "/Group<</S/Transparency/CS/DeviceRGB/I true>>"
	}
	return d.Resource("XObject", pdffile.StreamObject(dictionary, commands))
}

// path draws an element "Path".
//
// Parameters:
//   - n: the element.
//   - m: its matrix.
//   - opacity: its opacity.
func (d *drawing) path(n *node, m shape.Matrix, opacity float64) {
	g := d.geometry(n, "Data")
	if g == nil {
		return
	}
	if fill := d.brush(n, "Fill"); fill != nil {
		var area shape.Path
		area.Add(&g.fill, m)
		d.paint(&area, g.nonZero, fill, m, opacity)
	}
	stroke := d.brush(n, "Stroke")
	if stroke == nil {
		return
	}
	scale := math.Sqrt(math.Abs(m.Determinant()))
	pen := readPen(n).Visible(scale, d.options.Pixel)
	var line shape.Path
	line.Add(&g.stroke, m)
	d.paint(line.Outline(m, &pen), true, stroke, m, opacity)
}

// readPen reads the properties of the lines of a path.
func readPen(n *node) shape.Pen {
	caps := map[string]int{"Round": 1, "Square": 2, "Triangle": 1}
	joins := map[string]int{"Round": 1, "Bevel": 2}
	pen := shape.Pen{Width: math.Abs(n.number("StrokeThickness", 1)), Miter: max(n.number("StrokeMiterLimit", 10), 1),
		Join: joins[n.values["StrokeLineJoin"]], Cap: caps[n.values["StrokeStartLineCap"]]}
	if pen.Cap == 0 {
		pen.Cap = caps[n.values["StrokeEndLineCap"]]
	}
	dash := numbers(n.values["StrokeDashArray"])
	total := 0.0
	for i, v := range dash {
		dash[i] = max(v, 0) * pen.Width
		total += dash[i]
	}
	if total > 0 {
		pen.Dash, pen.DashStart = dash, n.number("StrokeDashOffset", 0)*pen.Width
		pen.Cap = caps[n.values["StrokeDashCap"]]
	}
	return pen
}

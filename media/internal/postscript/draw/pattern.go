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

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"

	"github.com/avsuite-go/picturemagic/media/internal/pdffile"
	"github.com/avsuite-go/picturemagic/media/internal/postscript"
	"github.com/avsuite-go/picturemagic/media/internal/shape"
)

// pattern is the result of the operator "makepattern".
type pattern struct {
	name    string // The name in the PDF file.
	colored bool
}

// makePattern is the operator "makepattern".
func makePattern(p *painter) error {
	m, err := p.popMatrix()
	if err != nil {
		return err
	}
	source, err := postscript.Pop[*postscript.Dict](p.in)
	if err != nil {
		return err
	}
	d := copyDict(source)
	made := &pattern{colored: true}
	m = m.Then(p.matrix)
	if d.Integer("PatternType", 1) == 2 {
		o, _ := d.Get("Shading")
		shading, err := p.shading(o)
		if err != nil {
			return err
		}
		made.name = p.Resource("Pattern", fmt.Appendf(nil, "<</PatternType 2/Matrix[%s]/Shading %s>>", pdffile.Numbers(m[:]...), shading))
	} else if err := p.tile(made, d, m); err != nil {
		return err
	}
	p.patterns[d] = made
	return p.in.Push(d)
}

// tile makes a pattern that repeats a small picture.
//
// Parameters:
//   - made: receives the result.
//   - d: the dictionary of the pattern.
//   - m: the matrix for its coordinates.
func (p *painter) tile(made *pattern, d *postscript.Dict, m shape.Matrix) error {
	box, err := numbersOf(d, "BBox", 4)
	if err != nil {
		return err
	}
	steps := [2]float64{}
	for i, name := range []postscript.Name{"XStep", "YStep"} {
		o, _ := d.Get(name)
		if steps[i], _ = o.Number(); steps[i] == 0 {
			return postscript.ErrRangeCheck
		}
	}
	made.colored = d.Integer("PaintType", 1) == 1
	procedure, _ := d.Get("PaintProc")
	contents, err := p.within(shape.Identity, !made.colored, func() error {
		if err := p.in.Push(d); err != nil {
			return err
		}
		return p.in.Call(procedure)
	})
	if err != nil {
		return err
	}
	kind := 2
	if made.colored {
		kind = 1
	}
	made.name = p.Resource("Pattern", pdffile.StreamObject(fmt.Sprintf(
		"/PatternType 1/PaintType %d/TilingType %d/BBox[%s]/XStep %s/YStep %s/Matrix[%s]/Resources %d 0 R", kind,
		min(max(d.Integer("TilingType", 1), 1), 3), pdffile.Numbers(box...), pdffile.Number(steps[0]), pdffile.Number(steps[1]), pdffile.Numbers(m[:]...),
		pdffile.ResourcesObject), contents))
	return p.in.Use(len(contents))
}

// setPattern selects a pattern as the color.
//
// Parameters:
//   - d: the pattern from "makepattern".
//   - inks: the components of its color, if the pattern has none.
func (p *painter) setPattern(d *postscript.Dict, inks []float64) error {
	made := p.patterns[d]
	if made == nil {
		return postscript.ErrTypeCheck
	}
	if p.fixed {
		return nil
	}
	c := color{0}
	if base, ok := p.paint.space.(patternSpace); ok && !made.colored {
		if len(inks) == 0 || base.space == nil {
			return postscript.ErrRangeCheck
		}
		var err error
		if c, err = base.color(p, inks); err != nil {
			return err
		}
	}
	p.paint.inks, p.paint.color, p.paint.pattern, p.paint.source = inks, c, made, d
	return nil
}

// copyDict makes a dictionary with the same entries.
func copyDict(d *postscript.Dict) *postscript.Dict {
	out := postscript.NewDict(d.Len() + 1)
	for key, value := range d.All() {
		if name, ok := key.Value.(postscript.Name); ok {
			out.Put(name, value)
		}
	}
	return out
}

// numbersOf returns the numbers of an array in a dictionary.
//
// Parameters:
//   - d: the dictionary.
//   - name: the key.
//   - n: the necessary number of values.
func numbersOf(d *postscript.Dict, name postscript.Name, n int) ([]float64, error) {
	o, found := d.Get(name)
	if !found {
		return nil, postscript.ErrUndefined
	}
	list, err := floats(o)
	if err == nil && len(list) != n {
		err = postscript.ErrRangeCheck
	}
	return list, err
}

// fillShading is the operator "shfill".
func fillShading(p *painter) error {
	o, err := p.in.PopObject()
	if err != nil {
		return err
	}
	shading, err := p.shading(o)
	if err != nil || p.fixed || p.hidden > 0 || p.null {
		return err
	}
	before := len(p.Commands)
	p.Canvas.Limit(p.clip)
	p.Commands = fmt.Appendf(p.Commands, "q %s cm %s sh Q\n", pdffile.Numbers(p.matrix[:]...), p.Resource("Shading", fmt.Appendf(nil, "%s", shading)))
	return p.painted(before)
}

// shading adds a color gradient to the PDF file, and returns a reference to it.
//
// Parameters:
//   - o: the dictionary with its description.
func (p *painter) shading(o postscript.Object) (string, error) {
	d, ok := o.Value.(*postscript.Dict)
	if !ok {
		return "", postscript.ErrTypeCheck
	}
	object, _ := d.Get("ColorSpace")
	s, err := p.parseSpace(object, 0)
	if err != nil {
		return "", err
	}
	space, err := p.spaceText(s)
	if err != nil {
		return "", err
	}
	var b bytes.Buffer
	kind := d.Integer("ShadingType", 0)
	fmt.Fprintf(&b, "/ShadingType %d/ColorSpace %s", kind, space)
	for _, name := range []postscript.Name{"Background", "BBox", "Coords", "Domain", "Matrix", "Extend", "AntiAlias", "BitsPerCoordinate",
		"BitsPerComponent", "BitsPerFlag", "Decode", "VerticesPerRow"} {
		value, found := d.Get(name)
		if !found {
			continue
		}
		text, err := plainText(value)
		if err != nil {
			return "", err
		}
		b.WriteString("/" + string(name) + " " + text)
	}
	if o, found := d.Get("Function"); found {
		text, err := p.function(o, 0)
		if err != nil {
			return "", err
		}
		b.WriteString("/Function " + text)
	}
	if kind < 4 {
		return fmt.Sprintf("%d 0 R", p.Add(fmt.Appendf(nil, "<<%s>>", b.Bytes()))), nil
	}
	source, _ := d.Get("DataSource")
	if list, ok := source.Value.(postscript.Array); ok {
		_, withFunction := d.Get("Function")
		inks := s.inks()
		if withFunction {
			inks = 1
		}
		values, err := floats(postscript.Literal(list))
		if err != nil {
			return "", err
		}
		data, ranges := packMesh(values, kind, inks)
		return fmt.Sprintf("%d 0 R", p.Stream(b.String()+fmt.Sprintf(
			"/BitsPerCoordinate 32/BitsPerComponent 16/BitsPerFlag 8/Decode[%s]", pdffile.Numbers(ranges...)), data)), nil
	}
	data, err := p.readAll(source)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%d 0 R", p.Stream(b.String(), data)), nil
}

// packMesh changes the numbers of a mesh to bytes. It returns also the ranges of the numbers.
//
// Parameters:
//   - values: a flag, some coordinates and some colors for each part of the mesh.
//   - kind: the type of the mesh.
//   - inks: the number of components of a color.
func packMesh(values []float64, kind, inks int) (data []byte, ranges []float64) {
	// These numbers of coordinates and colors come after a flag.
	layout := func(flag int) (coordinates, colors int) {
		switch {
		case kind < 6:
			return 2, 1
		case kind == 6 && flag == 0:
			return 24, 4
		case kind == 6:
			return 16, 2
		case flag == 0:
			return 32, 4
		}
		return 24, 2
	}
	visit := func(coordinate, ink func(i int, v float64), flagged func(byte)) {
		for i := 0; i < len(values); {
			flag := 0
			if kind != 5 {
				flag = int(values[i])
				flagged(byte(flag))
				i++
			}
			coordinates, colors := layout(flag)
			for j := 0; j < coordinates && i < len(values); j++ {
				coordinate(j%2, values[i])
				i++
			}
			for j := 0; j < colors*inks && i < len(values); j++ {
				ink(j%inks, values[i])
				i++
			}
		}
	}
	ranges = make([]float64, 4+2*inks)
	for i := range 2 + inks {
		ranges[2*i], ranges[2*i+1] = math.Inf(1), math.Inf(-1)
	}
	extend := func(i int, v float64) { ranges[2*i], ranges[2*i+1] = min(ranges[2*i], v), max(ranges[2*i+1], v) }
	visit(extend, func(i int, v float64) { extend(2+i, v) }, func(byte) {})
	for i := range 2 + inks {
		if !(ranges[2*i] < ranges[2*i+1]) {
			if math.IsInf(ranges[2*i], 0) {
				ranges[2*i] = 0
			}
			ranges[2*i+1] = ranges[2*i] + 1
		}
	}
	part := func(i int, v float64) float64 { return (v - ranges[2*i]) / (ranges[2*i+1] - ranges[2*i]) }
	visit(func(i int, v float64) { data = binary.BigEndian.AppendUint32(data, uint32(part(i, v)*math.MaxUint32)) },
		func(i int, v float64) {
			data = binary.BigEndian.AppendUint16(data, uint16(part(2+i, v)*math.MaxUint16))
		},
		func(flag byte) { data = append(data, flag) })
	return data, ranges
}

// spaceText returns a color space for the PDF file. A color space that depends on procedures becomes a table with some of its colors.
func (p *painter) spaceText(s space) (string, error) {
	if d, ok := s.(device); ok {
		return deviceNames[int(d)], nil
	}
	if _, ok := s.(patternSpace); ok {
		return "", postscript.ErrRangeCheck
	}
	if s, ok := s.(*indexed); ok {
		var table []byte
		for i := range s.last + 1 {
			c, err := s.color(p, []float64{float64(i)})
			if err != nil {
				return "", err
			}
			table = appendBytes(table, c.rgb())
		}
		return fmt.Sprintf("[/Indexed/DeviceRGB %d %s]", s.last, pdffile.HexText(table)), nil
	}
	n := s.inks()
	size := map[int]int{1: 256, 2: 17, 3: 9, 4: 5}[n]
	if size == 0 {
		return "", postscript.ErrLimitCheck
	}
	ranges := s.decode(8)
	count := 1
	for range n {
		count *= size
	}
	var table []byte
	inks := make([]float64, n)
	for i := range count {
		for j, rest := 0, i; j < n; j++ {
			inks[j] = ranges[2*j] + float64(rest%size)/float64(size-1)*(ranges[2*j+1]-ranges[2*j])
			rest /= size
		}
		c, err := s.color(p, inks)
		if err != nil {
			return "", err
		}
		table = appendBytes(table, c.rgb())
	}
	var names, sizes bytes.Buffer
	for i := range n {
		fmt.Fprintf(&names, "/Ink%d", i)
		fmt.Fprintf(&sizes, "%d ", size)
	}
	function := p.Stream(fmt.Sprintf("/FunctionType 0/Domain[%s]/Range[0 1 0 1 0 1]/Size[%s]/BitsPerSample 8", pdffile.Numbers(ranges...),
		sizes.String()), table)
	return fmt.Sprintf("[/DeviceN[%s]/DeviceRGB %d 0 R]", names.String(), function), nil
}

// appendBytes adds a color to a table with bytes.
func appendBytes(table []byte, c color) []byte {
	for _, v := range c {
		table = append(table, byte(min(max(v, 0), 1)*math.MaxUint8+0.5))
	}
	return table
}

// plainText returns the text of an object that contains no dictionary, in the notation of a PDF file.
func plainText(o postscript.Object) (string, error) {
	switch v := o.Value.(type) {
	case bool:
		return fmt.Sprint(v), nil
	case postscript.Name:
		return pdffile.NameText(string(v)), nil
	case postscript.String:
		return pdffile.HexText(v), nil
	case postscript.Array:
		b := []byte{'['}
		for _, part := range v {
			if _, ok := part.Value.(postscript.Array); ok {
				return "", postscript.ErrTypeCheck
			}
			text, err := plainText(part)
			if err != nil {
				return "", err
			}
			b = append(append(b, text...), ' ')
		}
		return string(append(b, ']')), nil
	}
	if v, ok := o.Number(); ok {
		return pdffile.Number(v), nil
	}
	return "", postscript.ErrTypeCheck
}

// function adds a function to the PDF file, and returns a reference to it.
//
// Parameters:
//   - o: the dictionary of the function, or an array with functions.
//   - depth: the number of functions that contain it.
func (p *painter) function(o postscript.Object, depth int) (string, error) {
	if depth > maxDepth {
		return "", postscript.ErrLimitCheck
	}
	if err := p.in.Use(200); err != nil {
		return "", err
	}
	if list, ok := o.Value.(postscript.Array); ok {
		b := []byte{'['}
		for _, part := range list {
			text, err := p.function(part, depth+1)
			if err != nil {
				return "", err
			}
			b = append(append(b, text...), ' ')
		}
		return string(append(b, ']')), nil
	}
	d, ok := o.Value.(*postscript.Dict)
	if !ok {
		return "", postscript.ErrTypeCheck
	}
	var b bytes.Buffer
	for key, value := range d.All() {
		name, ok := key.Value.(postscript.Name)
		if !ok || name == "DataSource" {
			continue
		}
		var text string
		var err error
		if name == "Functions" {
			text, err = p.function(value, depth+1)
		} else {
			text, err = plainText(value)
		}
		if err != nil {
			return "", err
		}
		b.WriteString(pdffile.NameText(string(name)) + " " + text)
	}
	source, found := d.Get("DataSource")
	if !found {
		return fmt.Sprintf("%d 0 R", p.Add(fmt.Appendf(nil, "<<%s>>", b.Bytes()))), nil
	}
	data, err := p.readAll(source)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%d 0 R", p.Stream(b.String(), data)), nil
}
